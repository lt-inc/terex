// Package script defines the story script: what the narrator says and what is shown meanwhile.
// It is the hand-off format between the LLM stages (facts, script, storyboard) and the renderer.
package script

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type Script struct {
	Title       string     `json:"title"`
	Kicker      string     `json:"kicker,omitempty"` // small label above the title, e.g. "ИСТОРИЯ · 1944"
	Language    string     `json:"language"`
	Voice       string     `json:"voice"`
	Rate        string     `json:"rate,omitempty"`
	Description string     `json:"description,omitempty"`
	Hashtags    []string   `json:"hashtags,omitempty"`
	Sources     []string   `json:"sources,omitempty"`
	Sentences   []Sentence `json:"sentences"`
}

type Sentence struct {
	// Text is shown as captions (digits allowed); TTSText is what the voice reads (everything in
	// words, correct case). TTSText falls back to Text when empty.
	Text    string `json:"text"`
	TTSText string `json:"tts_text,omitempty"`
	Visual  Visual `json:"visual"`
}

type Visual struct {
	// Query is searched on Wikimedia Commons; File pins an exact file ("File:Name.jpg").
	Query string `json:"query,omitempty"`
	File  string `json:"file,omitempty"`
	// Skip lists search-result titles to avoid (wrong subject, watermark, anachronism).
	Skip []string `json:"skip,omitempty"`
	// Motion is one of in, out, left, right; empty alternates automatically.
	Motion string `json:"motion,omitempty"`
}

func (s Sentence) Spoken() string {
	if strings.TrimSpace(s.TTSText) != "" {
		return s.TTSText
	}
	return s.Text
}

func Load(path string) (*Script, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Script
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &s, s.Validate()
}

func (s *Script) Validate() error {
	if strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("title is empty")
	}
	if len(s.Sentences) < 3 {
		return fmt.Errorf("need at least 3 sentences, got %d", len(s.Sentences))
	}
	if s.Voice == "" {
		s.Voice = "xenia"
	}
	for i, x := range s.Sentences {
		if strings.TrimSpace(x.Text) == "" {
			return fmt.Errorf("sentence %d: empty text", i+1)
		}
		if x.Visual.Query == "" && x.Visual.File == "" {
			return fmt.Errorf("sentence %d: visual needs query or file", i+1)
		}
	}
	return nil
}
