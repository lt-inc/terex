// Package pipeline holds the LLM stages of the story farm: write a script from a Wikipedia
// article, fact-check it, and pick a picture for every sentence.
package pipeline

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"terex/story-engine/internal/llm"
	"terex/story-engine/internal/wiki"
)

type Sentence struct {
	Text         string   `json:"text"`
	TTSText      string   `json:"tts_text"`
	Evidence     string   `json:"evidence"`
	ImageQueries []string `json:"image_queries"`
}

type Draft struct {
	Title       string     `json:"title"`
	Kicker      string     `json:"kicker"`
	Description string     `json:"description"`
	Hashtags    []string   `json:"hashtags"`
	Sentences   []Sentence `json:"sentences"`
}

// Style is what a flow asks of the writer.
type Style struct {
	Language string // "ru"
	Extra    string // free-form niche instructions
}

const maxArticleChars = 30000

func articleForPrompt(a wiki.Article) string {
	t := a.Extract
	if len([]rune(t)) > maxArticleChars {
		t = string([]rune(t)[:maxArticleChars])
	}
	return t
}

// Write asks the writer model for a script. rejected carries feedback from a previous attempt.
func Write(ctx context.Context, c *llm.Client, model string, a wiki.Article, st Style, feedback string) (Draft, llm.Usage, error) {
	user := fmt.Sprintf("Статья «%s» (%s):\n\n%s\n\n", a.Title, a.URL, articleForPrompt(a))
	if st.Extra != "" {
		user += "Дополнительные указания потока: " + st.Extra + "\n"
	}
	if feedback != "" {
		user += "\nПредыдущая версия отклонена: " + feedback + "\nИсправь и верни сценарий целиком.\n"
	}
	var d Draft
	u, err := c.JSON(ctx, llm.Request{Model: model, System: writerSystem, User: user, MaxTokens: 16000, Temperature: 0.4, Operation: "script"}, &d)
	if err != nil {
		return d, u, err
	}
	return d, u, d.validate()
}

func (d *Draft) validate() error {
	if strings.TrimSpace(d.Title) == "" {
		return fmt.Errorf("script has no title")
	}
	if len(d.Sentences) < 8 {
		return fmt.Errorf("script has only %d sentences", len(d.Sentences))
	}
	for i, s := range d.Sentences {
		if strings.TrimSpace(s.Text) == "" || strings.TrimSpace(s.TTSText) == "" {
			return fmt.Errorf("sentence %d: empty text or tts_text", i+1)
		}
		if strings.IndexFunc(s.TTSText, unicode.IsDigit) >= 0 {
			return fmt.Errorf("sentence %d: tts_text still has digits", i+1)
		}
	}
	return nil
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func norm(s string) string {
	s = strings.ToLower(strings.NewReplacer("ё", "е", " ", " ").Replace(s))
	return nonWord.ReplaceAllString(s, "")
}

// QuoteInArticle reports whether every part of the evidence (split by an ellipsis) appears in
// the article. It is a cheap, deterministic guard against invented support.
func QuoteInArticle(evidence, article string) bool {
	hay := norm(article)
	parts := strings.FieldsFunc(evidence, func(r rune) bool { return r == '…' })
	found := 0
	for _, p := range parts {
		p = strings.ReplaceAll(p, "...", "\x00")
		for _, q := range strings.Split(p, "\x00") {
			n := norm(q)
			if len([]rune(n)) < 12 {
				continue
			}
			if !strings.Contains(hay, n) {
				return false
			}
			found++
		}
	}
	return found > 0
}

type Verdict struct {
	I         int    `json:"i"`
	Supported bool   `json:"supported"`
	Issue     string `json:"issue"`
}

// CheckResult is the outcome of fact-checking a draft.
type CheckResult struct {
	Kept    []Sentence
	Dropped []string // human-readable reasons
}

// Check removes sentences whose evidence is not in the article or that the checker model rejects.
// useLLM=false keeps only the deterministic quote check; an empty model is the scope's current one.
func Check(ctx context.Context, c *llm.Client, model string, useLLM bool, a wiki.Article, d Draft) (CheckResult, llm.Usage, error) {
	var res CheckResult
	ok := make([]bool, len(d.Sentences))
	for i, s := range d.Sentences {
		ok[i] = QuoteInArticle(s.Evidence, a.Extract)
		if !ok[i] {
			res.Dropped = append(res.Dropped, fmt.Sprintf("%d: цитата-основание не найдена в статье", i+1))
		}
	}
	var spent llm.Usage
	if useLLM {
		var b strings.Builder
		fmt.Fprintf(&b, "Статья «%s»:\n\n%s\n\nПредложения ролика:\n", a.Title, articleForPrompt(a))
		for i, s := range d.Sentences {
			fmt.Fprintf(&b, "%d. %s\n   основание: %s\n", i+1, s.Text, s.Evidence)
		}
		var out struct {
			Verdicts []Verdict `json:"verdicts"`
		}
		u, err := c.JSON(ctx, llm.Request{Model: model, System: checkerSystem, User: b.String(), MaxTokens: 12000, Operation: "fact_check"}, &out)
		spent = u
		if err != nil {
			return res, spent, err
		}
		for _, v := range out.Verdicts {
			if v.I >= 1 && v.I <= len(ok) && !v.Supported && ok[v.I-1] {
				ok[v.I-1] = false
				res.Dropped = append(res.Dropped, fmt.Sprintf("%d: %s", v.I, v.Issue))
			}
		}
	}
	for i, s := range d.Sentences {
		if ok[i] {
			res.Kept = append(res.Kept, s)
		}
	}
	return res, spent, nil
}

// Acceptable decides whether enough of the script survived the check.
func (r CheckResult) Acceptable(total int) bool {
	return len(r.Kept) >= 8 && float64(len(r.Dropped)) <= 0.25*float64(total)
}
