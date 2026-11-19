package engine

import (
	"context"
	"fmt"
	"strings"

	"terex/story-engine/internal/llm"
)

const topicsSystem = `Ты редактор образовательного канала коротких видео. По теме канала предложи статьи Википедии,
по каждой из которых получится самостоятельный ролик на минуту: конкретное событие, человек, место, изобретение.
Только точные названия существующих статей (как в заголовке статьи), без общих обзорных статей и списков.
Ответ — один JSON-объект: {"titles":["...", "..."]}.`

// themeTopic asks the LLM for articles on the flow's theme and returns the first one that exists in
// Wikipedia and has not been used by the flow yet.
func (e *Engine) themeTopic(ctx context.Context, f Flow, used map[string]bool) (string, error) {
	var avoid []string
	for t := range used {
		avoid = append(avoid, t)
	}
	if len(avoid) > 200 {
		avoid = avoid[len(avoid)-200:]
	}
	user := fmt.Sprintf("Язык Википедии: %s.\nТема канала: %s\n", f.Language, f.Theme)
	if f.Extra != "" {
		user += "Указания канала: " + f.Extra + "\n"
	}
	if len(avoid) > 0 {
		user += "Уже были (не повторяй): " + strings.Join(avoid, "; ") + "\n"
	}
	user += "Предложи 15 статей."
	var out struct {
		Titles []string `json:"titles"`
	}
	if _, err := e.LLM.JSON(ctx, llm.Request{Model: e.Models.Writer, System: topicsSystem, User: user, MaxTokens: 4000, Temperature: 0.9, Operation: "topics"}, &out); err != nil {
		return "", fmt.Errorf("theme topics: %w", err)
	}
	var fresh []string
	for _, t := range out.Titles {
		if t = strings.TrimSpace(t); t != "" && !used[strings.ToLower(t)] {
			fresh = append(fresh, t)
		}
	}
	found, err := e.Wiki(f.Language).Resolve(ctx, fresh)
	if err != nil {
		return "", err
	}
	for _, t := range found {
		if !used[strings.ToLower(t)] {
			return t, nil
		}
	}
	return "", fmt.Errorf("flow %q: the theme gave no new Wikipedia articles (%d proposed)", f.ID, len(out.Titles))
}
