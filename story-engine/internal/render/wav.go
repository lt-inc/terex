package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

// PCM is mono 16-bit audio.
type PCM struct {
	Rate    int
	Samples []int16
}

func (p PCM) Seconds() float64 { return float64(len(p.Samples)) / float64(p.Rate) }

// ReadWAV parses mono 16-bit PCM WAV (what terex-tts produces).
func ReadWAV(path string) (PCM, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return PCM{}, err
	}
	return ParseWAV(b)
}

func ParseWAV(b []byte) (PCM, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return PCM{}, fmt.Errorf("not a WAV file")
	}
	var out PCM
	haveFmt := false
	for pos := 12; pos+8 <= len(b); {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		body := b[pos+8 : min(pos+8+size, len(b))]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return PCM{}, fmt.Errorf("short fmt chunk")
			}
			ch := int(binary.LittleEndian.Uint16(body[2:4]))
			bits := int(binary.LittleEndian.Uint16(body[14:16]))
			if ch != 1 || bits != 16 {
				return PCM{}, fmt.Errorf("need mono 16-bit, got %d ch %d bit", ch, bits)
			}
			out.Rate = int(binary.LittleEndian.Uint32(body[4:8]))
			haveFmt = true
		case "data":
			if !haveFmt {
				return PCM{}, fmt.Errorf("data before fmt")
			}
			out.Samples = make([]int16, len(body)/2)
			for i := range out.Samples {
				out.Samples[i] = int16(binary.LittleEndian.Uint16(body[2*i:]))
			}
			return out, nil
		}
		pos += 8 + size + size%2
	}
	return PCM{}, fmt.Errorf("no data chunk")
}

func (p PCM) WAV() []byte {
	var buf bytes.Buffer
	dataLen := len(p.Samples) * 2
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVEfmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint32(p.Rate))
	binary.Write(&buf, binary.LittleEndian, uint32(p.Rate*2))
	binary.Write(&buf, binary.LittleEndian, uint16(2))
	binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(dataLen))
	binary.Write(&buf, binary.LittleEndian, p.Samples)
	return buf.Bytes()
}

// SpeechBounds returns where speech starts and ends (seconds), ignoring leading and trailing
// near-silence, so caption timing follows the voice and not the model's padding.
func (p PCM) SpeechBounds() (start, end float64) {
	const threshold = 0.012
	limit := int16(math.Round(threshold * math.MaxInt16))
	first, last := -1, -1
	for i, s := range p.Samples {
		if s > limit || s < -limit {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return 0, p.Seconds()
	}
	return float64(first) / float64(p.Rate), float64(last+1) / float64(p.Rate)
}
