package render

import (
	"math"
	"strings"
	"testing"
)

func TestPlanCoversAudioExactly(t *testing.T) {
	slots, total := Plan([]float64{3, 4, 2.5, 5})
	var sum float64
	for _, s := range slots {
		sum += s.SceneDur
	}
	// After the dissolves eat Overlap each, scene durations add up to the audio length.
	if math.Abs(sum-total) > 1e-9 {
		t.Fatalf("scenes %.3f != total %.3f", sum, total)
	}
	last := slots[len(slots)-1]
	if math.Abs(last.Start+last.Dur+TailOut-total) > 1e-9 {
		t.Fatal("tail mismatch")
	}
}

func TestSplitWordsCoversInterval(t *testing.T) {
	w := SplitWords("В 1944 году, летом, началась операция.", 1, 6)
	if w[0].Start != 1 || math.Abs(w[len(w)-1].End-6) > 1e-9 {
		t.Fatalf("bad bounds %+v", w)
	}
	for i := 1; i < len(w); i++ {
		if math.Abs(w[i].Start-w[i-1].End) > 1e-9 {
			t.Fatal("gap between words")
		}
	}
	if w[1].End-w[1].Start < w[0].End-w[0].Start {
		t.Fatal("the number should take longer than a one-letter word")
	}
}

func TestChunkRespectsLimits(t *testing.T) {
	w := SplitWords("Операция началась двадцать третьего июня, в Беларуси. Удар был сокрушительным.", 0, 8)
	for _, c := range Chunk(w, 20, 3) {
		if len(c) > 3 {
			t.Fatalf("too many words: %+v", c)
		}
	}
	chunks := Chunk(w, 20, 3)
	last := chunks[len(chunks)-1]
	if !strings.HasSuffix(last[len(last)-1].Text, ".") {
		t.Fatal("sentence end must close a chunk")
	}
	// The sentence boundary must not be glued into one chunk.
	for _, c := range chunks {
		for i, x := range c[:len(c)-1] {
			if strings.HasSuffix(x.Text, ".") {
				t.Fatalf("chunk spans sentences at %d: %+v", i, c)
			}
		}
	}
}

func TestASS(t *testing.T) {
	out := ASS("Заголовок", "Метка", "Montserrat ExtraBold", Chunk(SplitWords("Привет мир.", 1, 2), 20, 3))
	for _, want := range []string{"PlayResY: 1920", "Style: Cap,Montserrat ExtraBold", `{\k`, "ЗАГОЛОВОК", "Dialogue: 0,0:00:01.00"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestWAVRoundTripAndBounds(t *testing.T) {
	p := PCM{Rate: 1000, Samples: make([]int16, 1000)}
	for i := 200; i < 700; i++ {
		p.Samples[i] = 8000
	}
	back, err := ParseWAV(p.WAV())
	if err != nil || len(back.Samples) != 1000 || back.Rate != 1000 {
		t.Fatalf("roundtrip: %v", err)
	}
	s, e := back.SpeechBounds()
	if math.Abs(s-0.2) > 1e-9 || math.Abs(e-0.7) > 1e-9 {
		t.Fatalf("bounds %.3f %.3f", s, e)
	}
}

func TestGroupedXfadeKeepsTheTimeline(t *testing.T) {
	// Merging a group of clips yields a clip as long as the sum of the scene durations (plus the
	// shared tail), so groups can be merged exactly like single scenes: the total never drifts.
	durs := []float64{5.7, 9.5, 5.5, 8.7, 6.3, 5.3, 6.9}
	flat, _ := xfadeGraph(durs)
	if len(flat) != len(durs)-1 {
		t.Fatalf("a chain of %d clips needs %d xfades, got %d", len(durs), len(durs)-1, len(flat))
	}
	var total float64
	for _, d := range durs {
		total += d
	}
	first := []float64{5.7, 9.5, 5.5, 8.7}
	second := []float64{6.3, 5.3, 6.9}
	var s1, s2 float64
	for _, d := range first {
		s1 += d
	}
	for _, d := range second {
		s2 += d
	}
	if math.Abs(s1+s2-total) > 1e-9 {
		t.Fatal("groups must add up to the whole")
	}
	g, last := xfadeGraph([]float64{s1, s2})
	if len(g) != 1 || last != "[x1]" || !strings.Contains(g[0], "offset=29.400") {
		t.Fatalf("top-level dissolve must start where the first group's scenes end: %v %s", g, last)
	}
}

func TestSceneFilterSupersamplesBeforeZoompan(t *testing.T) {
	f := sceneFilter("in", 150)
	i, j := strings.Index(f, "scale=4320:7680"), strings.Index(f, "zoompan")
	if i < 0 || j < 0 || i > j {
		t.Fatalf("the picture must be scaled up four times before zoompan, or slow moves shake:\n%s", f)
	}
}
