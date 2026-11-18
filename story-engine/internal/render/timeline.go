package render

// Overlap is the cross-dissolve between scenes. It equals the pause between sentences, so the
// picture changes while the narrator is silent and each scene is fully visible for its sentence.
const (
	Overlap   = 0.30
	LeadIn    = 0.35
	TailOut   = 0.90
	FrameRate = 30
)

// Slot places one sentence on the timeline.
type Slot struct {
	Start    float64 // where the sentence audio starts
	Dur      float64 // audio duration
	SceneDur float64 // how long the scene lasts, excluding the overlap added for the next dissolve
}

// Plan lays sentences out on a timeline and returns the slots and the total length.
func Plan(durs []float64) ([]Slot, float64) {
	slots := make([]Slot, len(durs))
	t := LeadIn
	for i, d := range durs {
		slots[i] = Slot{Start: t, Dur: d}
		t += d
		if i < len(durs)-1 {
			t += Overlap
		}
	}
	total := t + TailOut
	for i := range slots {
		from := 0.0
		if i > 0 {
			from = slots[i].Start - Overlap
		}
		to := total
		if i < len(slots)-1 {
			to = slots[i+1].Start - Overlap
		}
		slots[i].SceneDur = to - from
	}
	return slots, total
}
