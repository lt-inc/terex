package render

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Word is one caption word with its time on the video timeline.
type Word struct {
	Text       string
	Start, End float64
}

// SplitWords spreads a sentence over its speech interval. Time is proportional to word length
// with extra weight for digits (they are spoken as long words) and a short beat after commas.
// Forced alignment with Whisper is the planned upgrade; this is accurate enough to read along.
func SplitWords(text string, from, to float64) []Word {
	fields := strings.Fields(text)
	if len(fields) == 0 || to <= from {
		return nil
	}
	weights := make([]float64, len(fields))
	var sum float64
	for i, f := range fields {
		core := strings.TrimFunc(f, func(r rune) bool { return unicode.IsPunct(r) })
		n := float64(max(utf8.RuneCountInString(core), 1))
		if strings.IndexFunc(core, unicode.IsDigit) >= 0 {
			n = max(n*2.5, 7)
		}
		switch {
		case strings.HasSuffix(f, ","), strings.HasSuffix(f, ";"), strings.HasSuffix(f, ":"), strings.HasSuffix(f, "—"):
			n += 2.5
		case strings.HasSuffix(f, "."), strings.HasSuffix(f, "!"), strings.HasSuffix(f, "?"), strings.HasSuffix(f, "»."):
			n += 1
		}
		weights[i] = n
		sum += n
	}
	out := make([]Word, len(fields))
	t := from
	for i, f := range fields {
		d := (to - from) * weights[i] / sum
		out[i] = Word{Text: f, Start: t, End: t + d}
		t += d
	}
	return out
}

// Chunk groups words into short on-screen lines.
func Chunk(words []Word, maxChars, maxWords int) [][]Word {
	var chunks [][]Word
	var cur []Word
	curLen := 0
	flush := func() {
		if len(cur) > 0 {
			chunks = append(chunks, cur)
			cur, curLen = nil, 0
		}
	}
	for _, w := range words {
		l := utf8.RuneCountInString(w.Text)
		if len(cur) > 0 && (curLen+1+l > maxChars || len(cur) >= maxWords) {
			flush()
		}
		if len(cur) > 0 {
			curLen++
		}
		cur = append(cur, w)
		curLen += l
		last := w.Text[len(w.Text)-1:]
		if strings.ContainsAny(last, ".!?") || (len(cur) >= 2 && strings.ContainsAny(last, ",;:")) {
			flush()
		}
	}
	flush()
	return chunks
}

func assTime(s float64) string {
	if s < 0 {
		s = 0
	}
	cs := int(s*100 + 0.5)
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

func assEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "{", "(", "}", ")", "\n", `\N`).Replace(s)
}

// ASS builds karaoke captions plus the title card shown at the start.
func ASS(title, kicker, font string, chunks [][]Word) string {
	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: 1080\nPlayResY: 1920\nWrapStyle: 0\nScaledBorderAndShadow: yes\n\n")
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	// Colours are &HAABBGGRR. Karaoke: Primary is the word being spoken, Secondary the rest.
	fmt.Fprintf(&b, "Style: Cap,%s,80,&H0000D7FF,&H00FFFFFF,&H00000000,&H96000000,0,0,0,0,100,100,0,0,1,8,3,2,70,70,560,1\n", font)
	fmt.Fprintf(&b, "Style: Title,%s,104,&H00FFFFFF,&H00FFFFFF,&H00000000,&H96000000,0,0,0,0,100,100,2,0,1,7,4,8,70,70,300,1\n", font)
	fmt.Fprintf(&b, "Style: Kicker,%s,42,&H0000D7FF,&H0000D7FF,&H00000000,&H96000000,0,0,0,0,100,100,8,0,1,4,2,8,70,70,215,1\n\n", font)
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	if kicker != "" {
		fmt.Fprintf(&b, "Dialogue: 1,%s,%s,Kicker,,0,0,0,,{\\fad(350,500)}%s\n", assTime(0.2), assTime(3.8), assEscape(strings.ToUpper(kicker)))
	}
	if title != "" {
		fmt.Fprintf(&b, "Dialogue: 1,%s,%s,Title,,0,0,0,,{\\fad(350,500)}%s\n", assTime(0.2), assTime(3.8), assEscape(strings.ToUpper(title)))
	}
	for i, ch := range chunks {
		start := ch[0].Start
		end := ch[len(ch)-1].End + 0.30
		if i+1 < len(chunks) && chunks[i+1][0].Start < end {
			end = chunks[i+1][0].Start
		}
		var t strings.Builder
		t.WriteString(`{\fad(50,0)\fscx90\fscy90\t(0,130,\fscx100\fscy100)}`)
		for j, w := range ch {
			dur := w.End - w.Start
			if j+1 < len(ch) {
				dur = ch[j+1].Start - w.Start
			}
			fmt.Fprintf(&t, `{\k%d}%s`, int(dur*100+0.5), assEscape(w.Text))
			if j+1 < len(ch) {
				t.WriteByte(' ')
			}
		}
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Cap,,0,0,0,,%s\n", assTime(start), assTime(end), t.String())
	}
	return b.String()
}
