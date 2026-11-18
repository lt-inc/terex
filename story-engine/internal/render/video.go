package render

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"terex/story-engine/internal/script"
)

// Job is everything the renderer needs: the script plus the resolved assets per sentence.
type Job struct {
	Script  *script.Script
	Audio   []PCM    // narration per sentence, same sample rate
	Images  []string // picture per sentence
	WorkDir string
	Out     string
	// FontsDir holds the TTF files libass must find; FontFamily is the family name inside them.
	FontsDir   string
	FontFamily string
	FFmpeg     string
	// Encoder is libx264 (CPU) or h264_nvenc (GPU).
	Encoder     string
	Concurrency int
}

var motions = []string{"in", "left", "out", "right"}

func motionExprs(motion string, frames int) (z, x, y string) {
	n := fmt.Sprint(frames)
	centreX := "iw/2-(iw/zoom/2)"
	centreY := "ih/2-(ih/zoom/2)"
	switch motion {
	case "out":
		return "1.10-0.10*on/" + n, centreX, centreY
	case "left":
		return "1.09", "(iw-iw/zoom)*(1-on/" + n + ")", centreY
	case "right":
		return "1.09", "(iw-iw/zoom)*on/" + n, centreY
	default:
		return "1+0.10*on/" + n, centreX, centreY
	}
}

// zoompan moves its window by whole input pixels. Fed a picture only slightly larger than the
// output, a slow move advances in visible 1 px steps and the video shakes. Feeding it a picture
// four times the output size makes each step a quarter of an output pixel, which the final
// downscale smooths away.
const (
	superW = 4 * 1080
	superH = 4 * 1920
)

func sceneFilter(motion string, frames int) string {
	z, x, y := motionExprs(motion, frames)
	return strings.Join([]string{
		"[0:v]split=2[a][b]",
		"[a]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,gblur=sigma=36,eq=brightness=-0.14:saturation=0.85[bg]",
		"[b]scale=1080:1920:force_original_aspect_ratio=decrease[fg]",
		fmt.Sprintf("[bg][fg]overlay=(W-w)/2:(H-h)/2,scale=%d:%d:flags=bicubic,zoompan=z='%s':x='%s':y='%s':d=%d:s=1080x1920:fps=%d,vignette=angle=PI/5,format=yuv420p[v]", superW, superH, z, x, y, frames, FrameRate),
	}, ";")
}

func (j *Job) run(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, j.FFmpeg, append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)...)
	cmd.Dir = j.WorkDir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (j *Job) encoderArgs(final bool) []string {
	if j.Encoder == "h264_nvenc" {
		if final {
			return []string{"-c:v", "h264_nvenc", "-preset", "p5", "-cq", "21", "-b:v", "0"}
		}
		return []string{"-c:v", "h264_nvenc", "-preset", "p3", "-cq", "16", "-b:v", "0"}
	}
	if final {
		return []string{"-c:v", "libx264", "-preset", "medium", "-crf", "19", "-threads", "2"}
	}
	return []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "14", "-threads", "2"}
}

// Run renders the video and returns its duration in seconds.
func (j *Job) Run(ctx context.Context) (float64, error) {
	n := len(j.Script.Sentences)
	if len(j.Audio) != n || len(j.Images) != n {
		return 0, fmt.Errorf("need audio and image for each of %d sentences", n)
	}
	if err := os.MkdirAll(j.WorkDir, 0o755); err != nil {
		return 0, err
	}
	if j.FFmpeg == "" {
		j.FFmpeg = "ffmpeg"
	}
	if j.Concurrency < 1 {
		j.Concurrency = 2
	}

	durs := make([]float64, n)
	for i, a := range j.Audio {
		durs[i] = a.Seconds()
	}
	slots, total := Plan(durs)

	// Narration track: lead-in, sentences separated by the dissolve-length pause, tail.
	rate := j.Audio[0].Rate
	var track []int16
	pad := func(sec float64) { track = append(track, make([]int16, int(math.Round(sec*float64(rate))))...) }
	pad(LeadIn)
	for i, a := range j.Audio {
		if a.Rate != rate {
			return 0, fmt.Errorf("sentence %d: sample rate %d differs from %d", i+1, a.Rate, rate)
		}
		track = append(track, a.Samples...)
		if i < n-1 {
			pad(Overlap)
		}
	}
	pad(TailOut)
	narration := PCM{Rate: rate, Samples: track}
	if err := os.WriteFile(filepath.Join(j.WorkDir, "narration.wav"), narration.WAV(), 0o644); err != nil {
		return 0, err
	}

	// Captions follow the voice, not the padding the model adds around a sentence.
	var chunks [][]Word
	for i, s := range j.Script.Sentences {
		from, to := j.Audio[i].SpeechBounds()
		words := SplitWords(s.Text, slots[i].Start+from, slots[i].Start+to)
		chunks = append(chunks, Chunk(words, 20, 3)...)
	}
	if err := os.WriteFile(filepath.Join(j.WorkDir, "captions.ass"), []byte(ASS(j.Script.Title, j.Script.Kicker, j.FontFamily, chunks)), 0o644); err != nil {
		return 0, err
	}
	fontsLocal := filepath.Join(j.WorkDir, "fonts")
	if err := copyDir(j.FontsDir, fontsLocal); err != nil {
		return 0, fmt.Errorf("fonts: %w", err)
	}

	// One clip per scene: blurred backdrop + the photo + slow camera move.
	var (
		wg   sync.WaitGroup
		sem  = make(chan struct{}, j.Concurrency)
		mu   sync.Mutex
		errs []error
	)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i := 0; i < n; i++ {
		dur := slots[i].SceneDur
		if i < n-1 {
			dur += Overlap
		}
		frames := int(math.Round(dur * FrameRate))
		motion := j.Script.Sentences[i].Visual.Motion
		if motion == "" {
			motion = motions[i%len(motions)]
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			out := fmt.Sprintf("scene-%02d.mp4", i)
			slog.InfoContext(ctx, "scene", "n", i+1, "of", n, "seconds", fmt.Sprintf("%.1f", dur), "motion", motion)
			img, _ := filepath.Abs(j.Images[i])
			args := []string{"-i", img, "-filter_complex", sceneFilter(motion, frames), "-map", "[v]", "-frames:v", fmt.Sprint(frames), "-r", fmt.Sprint(FrameRate)}
			args = append(args, j.encoderArgs(false)...)
			args = append(args, "-pix_fmt", "yuv420p", out)
			if err := j.run(ctx, args...); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("scene %d: %w", i+1, err))
				mu.Unlock()
				cancel()
			}
		}(i)
	}
	wg.Wait()
	if len(errs) > 0 {
		return 0, errs[0]
	}

	// Dissolves, merged in small groups: one ffmpeg process decoding every scene at once needed more
	// memory than the node can spare (OOM-killed at 15 scenes). A group of scenes merged by xfade is
	// again "a scene" of the summed duration, so groups can be merged the same way.
	clips := make([]clip, n)
	for i := range clips {
		clips[i] = clip{file: fmt.Sprintf("scene-%02d.mp4", i), dur: slots[i].SceneDur}
	}
	for level := 0; len(clips) > mergeBatch; level++ {
		var next []clip
		for k := 0; k < len(clips); k += mergeBatch {
			group := clips[k:min(k+mergeBatch, len(clips))]
			merged, err := j.mergeGroup(ctx, group, fmt.Sprintf("merge-%d-%02d.mp4", level, k/mergeBatch))
			if err != nil {
				return 0, err
			}
			next = append(next, merged)
		}
		clips = next
	}

	// Final pass: last dissolves, burned-in captions, normalised narration.
	args := []string{}
	clipDurs := make([]float64, len(clips))
	for i, c := range clips {
		args = append(args, "-i", c.file)
		clipDurs[i] = c.dur
	}
	args = append(args, "-i", "narration.wav")
	graph, prev := xfadeGraph(clipDurs)
	graph = append(graph, fmt.Sprintf("%sass=captions.ass:fontsdir=fonts[v]", prev))
	out, _ := filepath.Abs(j.Out)
	args = append(args, "-filter_complex", strings.Join(graph, ";"), "-map", "[v]", "-map", fmt.Sprintf("%d:a", len(clips)),
		"-af", "loudnorm=I=-14:TP=-1.5:LRA=11", "-ar", "48000")
	args = append(args, j.encoderArgs(true)...)
	args = append(args, "-pix_fmt", "yuv420p", "-r", fmt.Sprint(FrameRate), "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", "-shortest", out)
	slog.InfoContext(ctx, "final render", "scenes", n, "merged_clips", len(clips), "seconds", fmt.Sprintf("%.1f", total))
	if err := j.run(ctx, args...); err != nil {
		return 0, err
	}
	return total, nil
}

// mergeBatch is how many clips one ffmpeg process dissolves together.
const mergeBatch = 4

// clip is a rendered video file; dur is its length without the overlap that dissolves into the
// next clip (the last clip of the video has no such tail).
type clip struct {
	file string
	dur  float64
}

// xfadeGraph chains xfade filters over inputs [0:v]..[n-1:v] and returns the graph and its last label.
func xfadeGraph(durs []float64) (graph []string, last string) {
	prev := "[0:v]"
	var offset float64
	for i := 1; i < len(durs); i++ {
		offset += durs[i-1]
		label := fmt.Sprintf("[x%d]", i)
		graph = append(graph, fmt.Sprintf("%s[%d:v]xfade=transition=fade:duration=%.3f:offset=%.3f%s", prev, i, Overlap, offset, label))
		prev = label
	}
	return graph, prev
}

// mergeGroup dissolves a few clips into one intermediate file and removes the inputs.
func (j *Job) mergeGroup(ctx context.Context, group []clip, name string) (clip, error) {
	if len(group) == 1 {
		return group[0], nil
	}
	args := []string{}
	durs := make([]float64, len(group))
	var sum float64
	for i, c := range group {
		args = append(args, "-i", c.file)
		durs[i] = c.dur
		sum += c.dur
	}
	graph, last := xfadeGraph(durs)
	args = append(args, "-filter_complex", strings.Join(graph, ";"), "-map", last)
	args = append(args, j.encoderArgs(false)...)
	args = append(args, "-pix_fmt", "yuv420p", "-r", fmt.Sprint(FrameRate), name)
	slog.InfoContext(ctx, "merge scenes", "clips", len(group), "out", name)
	if err := j.run(ctx, args...); err != nil {
		return clip{}, fmt.Errorf("merge %s: %w", name, err)
	}
	for _, c := range group {
		_ = os.Remove(filepath.Join(j.WorkDir, c.file))
	}
	return clip{file: name, dur: sum}, nil
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
