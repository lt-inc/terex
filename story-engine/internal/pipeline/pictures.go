package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/llm"
	"terex/story-engine/internal/wiki"
)

// Searcher is what the picture stage needs from Commons (an interface so tests can fake it).
type Searcher interface {
	Search(ctx context.Context, query string, minWidth int) ([]commons.Image, error)
	ByTitles(ctx context.Context, titles []string, minWidth int) ([]commons.Image, error)
}

type Picker struct {
	Commons Searcher
	LLM     *llm.Client
	// VisionModel checks candidates against the sentence. Empty = no vision: first usable wins.
	VisionModel string
	MinWidth    int
}

const maxCandidates = 8

// Pick returns one picture per sentence. Pictures never repeat inside a story; if a sentence
// finds nothing usable it reuses a neighbour's picture rather than failing the whole video.
func (p *Picker) Pick(ctx context.Context, a wiki.Article, sentences []Sentence) ([]commons.Image, llm.Usage, error) {
	if p.MinWidth == 0 {
		p.MinWidth = 900
	}
	var spent llm.Usage
	articlePool, err := p.Commons.ByTitles(ctx, a.Images, p.MinWidth)
	if err != nil {
		slog.WarnContext(ctx, "article images unavailable", "err", err)
	}
	used := map[string]bool{}
	out := make([]commons.Image, len(sentences))
	chosen := make([]bool, len(sentences))
	for i, s := range sentences {
		cands := p.candidates(ctx, s, articlePool, used)
		if len(cands) == 0 {
			slog.InfoContext(ctx, "no picture candidates", "sentence", i+1)
			continue
		}
		pick := 0
		if p.VisionModel != "" && len(cands) > 1 {
			idx, u, err := p.vision(ctx, s, cands)
			spent.PromptTokens += u.PromptTokens
			spent.CompletionTokens += u.CompletionTokens
			spent.CostUSD += u.CostUSD
			spent.Calls += u.Calls
			if err != nil {
				slog.WarnContext(ctx, "vision check failed, taking best match", "sentence", i+1, "err", err)
			} else if idx < 0 {
				slog.InfoContext(ctx, "vision rejected every candidate", "sentence", i+1)
				continue
			} else {
				pick = idx
			}
		}
		out[i] = cands[pick]
		chosen[i] = true
		used[cands[pick].Title] = true
	}
	// Fill gaps from the nearest sentence that has a picture.
	for i := range out {
		if chosen[i] {
			continue
		}
		src := -1
		for d := 1; d < len(out) && src < 0; d++ {
			if i-d >= 0 && chosen[i-d] {
				src = i - d
			} else if i+d < len(out) && chosen[i+d] {
				src = i + d
			}
		}
		if src < 0 {
			return nil, spent, fmt.Errorf("no pictures found for this story")
		}
		out[i] = out[src]
	}
	return out, spent, nil
}

func (p *Picker) candidates(ctx context.Context, s Sentence, article []commons.Image, used map[string]bool) []commons.Image {
	var out []commons.Image
	seen := map[string]bool{}
	add := func(imgs []commons.Image, limit int) {
		n := 0
		for _, img := range imgs {
			if used[img.Title] || seen[img.Title] || n >= limit || len(out) >= maxCandidates {
				continue
			}
			seen[img.Title] = true
			out = append(out, img)
			n++
		}
	}
	for _, q := range s.ImageQueries {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		imgs, err := p.Commons.Search(ctx, q, p.MinWidth)
		if err != nil {
			slog.WarnContext(ctx, "commons search failed", "query", q, "err", err)
			continue
		}
		add(imgs, 3)
	}
	add(article, 4)
	return out
}

func (p *Picker) vision(ctx context.Context, s Sentence, cands []commons.Image) (int, llm.Usage, error) {
	var urls []string
	var b strings.Builder
	fmt.Fprintf(&b, "Предложение: «%s»\nКадры:\n", s.Text)
	for i, c := range cands {
		urls = append(urls, c.SmallURL())
		fmt.Fprintf(&b, "%d. %s\n", i+1, strings.TrimPrefix(c.Title, "File:"))
	}
	var out struct {
		Choice int    `json:"choice"`
		Reason string `json:"reason"`
	}
	u, err := p.LLM.JSON(ctx, llm.Request{Model: p.VisionModel, System: pickerSystem, User: b.String(), ImageURLs: urls, MaxTokens: 2000, Operation: "vision"}, &out)
	if err != nil {
		return 0, u, err
	}
	if out.Choice < 0 || out.Choice > len(cands) {
		return 0, u, fmt.Errorf("choice %d out of range", out.Choice)
	}
	return out.Choice - 1, u, nil
}
