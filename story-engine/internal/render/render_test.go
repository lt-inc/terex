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
