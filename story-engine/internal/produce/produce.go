// Package produce turns a script into a finished mp4: pictures, narration, render, credits.
package produce

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"terex/story-engine/internal/cache"
	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/render"
	"terex/story-engine/internal/script"
	"terex/story-engine/internal/tts"
)

type Config struct {
	Work       string // cache and scratch directory
	TTSURL     string
	Fonts      string
	FontFamily string
	Encoder    string // libx264 | h264_nvenc
	FFmpeg     string
	Seed       int
	// Concurrency is how many scenes ffmpeg renders at once; keep it at 1 on a small node.
	Concurrency int
	Commons     *commons.Client
	// Resolved pictures, one per sentence. Empty = resolve from the script's visuals.
	Resolved []commons.Image
}

type Asset struct {
	Sentence int           `json:"sentence"`
	Image    commons.Image `json:"image"`
}

type Result struct {
	Video   string
	Seconds float64
	Credits string
	Assets  []Asset
}

// Run renders sc into out (an mp4 path) and writes <out without ext>.credits.txt next to it.
func Run(ctx context.Context, cfg Config, sc *script.Script, out string, stage string) (Result, error) {
	if cfg.Commons == nil {
		cfg.Commons = commons.New(filepath.Join(cfg.Work, "images"))
	}
	var res Result
	assets, err := resolve(ctx, cfg, sc)
	if err != nil {
		return res, err
	}
	res.Assets = assets
	res.Credits = Credits(sc, assets)
	creditsPath := strings.TrimSuffix(out, filepath.Ext(out)) + ".credits.txt"
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return res, err
	}
	if err := os.WriteFile(creditsPath, []byte(res.Credits), 0o644); err != nil {
		return res, err
	}
	if stage == "resolve" {
		return res, nil
	}

	client := tts.New(cfg.TTSURL, filepath.Join(cfg.Work, "audio"))
	seed := cfg.Seed
	audio := make([]render.PCM, len(sc.Sentences))
	for i, s := range sc.Sentences {
		path, err := client.Synthesize(ctx, tts.Request{Text: s.Spoken(), Voice: sc.Voice, Rate: sc.Rate, Seed: &seed})
		if err != nil {
			return res, fmt.Errorf("sentence %d: %w", i+1, err)
		}
		if audio[i], err = render.ReadWAV(path); err != nil {
			return res, fmt.Errorf("sentence %d: %w", i+1, err)
		}
	}
	images := make([]string, len(assets))
	for i, a := range assets {
		images[i] = a.Image.Path
	}
	job := render.Job{
		Script: sc, Audio: audio, Images: images, WorkDir: filepath.Join(cfg.Work, "render"), Out: out,
		FontsDir: cfg.Fonts, FontFamily: cfg.FontFamily, FFmpeg: cfg.FFmpeg, Encoder: cfg.Encoder, Concurrency: cfg.Concurrency,
	}
	if res.Seconds, err = job.Run(ctx); err != nil {
		return res, err
	}
	res.Video = out
	slog.InfoContext(ctx, "video rendered", "out", out, "seconds", fmt.Sprintf("%.1f", res.Seconds))
	return res, nil
}

func resolve(ctx context.Context, cfg Config, sc *script.Script) ([]Asset, error) {
	used := map[string]bool{}
	out := make([]Asset, len(sc.Sentences))
	for i, s := range sc.Sentences {
		var img commons.Image
		var err error
		switch {
		case len(cfg.Resolved) == len(sc.Sentences):
			img = cfg.Resolved[i]
		case s.Visual.File != "":
			img, err = cfg.Commons.ByTitle(ctx, s.Visual.File)
		default:
			img, err = pick(ctx, cfg.Commons, s.Visual, used)
		}
		if err != nil {
			return nil, fmt.Errorf("sentence %d: %w", i+1, err)
		}
		if img, err = cfg.Commons.Download(ctx, img); err != nil {
			return nil, fmt.Errorf("sentence %d: %w", i+1, err)
		}
		used[img.Title] = true
		out[i] = Asset{Sentence: i + 1, Image: img}
		slog.InfoContext(ctx, "picture", "n", i+1, "file", img.Title, "license", img.License)
	}
	return out, nil
}

func pick(ctx context.Context, c *commons.Client, v script.Visual, used map[string]bool) (commons.Image, error) {
	cands, err := c.Search(ctx, v.Query, 900)
	if err != nil {
		return commons.Image{}, err
	}
	for _, img := range cands {
		if used[img.Title] || skipped(img.Title, v.Skip) {
			continue
		}
		return img, nil
	}
	return commons.Image{}, fmt.Errorf("no usable picture for %q (%d candidates rejected)", v.Query, len(cands))
}

func skipped(title string, skip []string) bool {
	for _, s := range skip {
		if s != "" && strings.Contains(strings.ToLower(title), strings.ToLower(s)) {
			return true
		}
	}
	return false
}

// Credits is the text for the video description: sources, picture authors and licenses, AI notice.
func Credits(sc *script.Script, assets []Asset) string {
	imgs := make([]commons.Image, len(assets))
	for i, a := range assets {
		imgs[i] = a.Image
	}
	s := sc.Title + "\n\n" + Description(sc, imgs)
	if len(sc.Hashtags) > 0 {
		s += "\n" + strings.Join(sc.Hashtags, " ") + "\n"
	}
	return s
}

// Description is the publication description: the summary, sources, picture authors and licenses
// (CC BY / BY-SA require them next to the video) and the AI notice. No title, no hashtags: the
// publication carries those in their own fields.
func Description(sc *script.Script, imgs []commons.Image) string {
	var b strings.Builder
	if sc.Description != "" {
		b.WriteString(sc.Description + "\n\n")
	}
	if len(sc.Sources) > 0 {
		b.WriteString("Источники:\n")
		for _, s := range sc.Sources {
			b.WriteString("• " + s + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("Изображения (Wikimedia Commons):\n")
	seen := map[string]bool{}
	for _, img := range imgs {
		if line := img.Attribution(); !seen[line] {
			seen[line] = true
			b.WriteString("• " + line + "\n")
		}
	}
	b.WriteString("\nОзвучка синтезирована (Silero TTS). Ролик создан с помощью ИИ.\n")
	return b.String()
}

// Renderer adapts Run to the engine: pictures are already chosen, so they are not searched again.
type Renderer struct {
	Cfg Config
	// CacheMaxBytes bounds the picture and narration caches; <= 0 = unbounded (local runs).
	CacheMaxBytes int64
}

func (r Renderer) Render(ctx context.Context, sc *script.Script, pics []commons.Image, out string) (Result, error) {
	cfg := r.Cfg
	cfg.Resolved = pics
	defer r.Cleanup(ctx)
	return Run(ctx, cfg, sc, out, "all")
}

// Cleanup drops the scratch of the last render (scenes, merges, narration track: hundreds of MB)
// and trims the caches to the limit, least recently used first.
func (r Renderer) Cleanup(ctx context.Context) {
	if err := os.RemoveAll(filepath.Join(r.Cfg.Work, "render")); err != nil {
		slog.WarnContext(ctx, "render scratch not removed", "err", err)
	}
	if r.CacheMaxBytes <= 0 {
		return
	}
	kept, freed, err := cache.Prune(r.CacheMaxBytes, filepath.Join(r.Cfg.Work, "images"), filepath.Join(r.Cfg.Work, "audio"))
	if err != nil {
		slog.WarnContext(ctx, "cache prune failed", "err", err)
		return
	}
	if freed > 0 {
		slog.InfoContext(ctx, "cache pruned", "freed_mb", freed>>20, "kept_mb", kept>>20)
	}
}
