// Package llm is the story farm's chat client: OpenRouter (OpenAI-compatible) or the Anthropic Messages
// API, chosen at runtime by the panel's AI tab (scope "stories"), with JSON answers, image input for
// vision checks, retries, cost accounting and one usage record per request.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"terex/proto/llmctl"
)

// Service is how story-engine signs its usage records in the AI tab.
const Service = "story-engine"

type Client struct {
	BaseURL string // https://openrouter.ai/api/v1
	APIKey  string
	HTTP    *http.Client
	// ReasoningEffort ("low", "medium", "high") caps how much a reasoning model thinks before it
	// answers. Without a cap such models can spend the whole token budget on thinking and return
	// an empty answer. Empty = leave the provider's default. The panel's effort wins when it is set.
	ReasoningEffort string

	// Defaults are the env provider/models; Settings returns the panel's choice (nil = Defaults).
	Defaults llmctl.Settings
	Settings func(context.Context) *llmctl.Settings
	// Record receives one usage record per provider request (optional).
	Record func(context.Context, llmctl.Usage)

	AnthropicKey string
	AnthropicURL string // empty = the SDK default

	mu    sync.Mutex
	total Usage
}

type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost"`
	Calls            int     `json:"-"`
}

func (u *Usage) Add(v Usage) {
	u.PromptTokens += v.PromptTokens
	u.CompletionTokens += v.CompletionTokens
	u.CostUSD += v.CostUSD
	u.Calls += v.Calls
}

func New(baseURL, apiKey string) *Client {
	if baseURL == "" {
		baseURL = "https://openrouter.ai/api/v1"
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTP: &http.Client{Timeout: 5 * time.Minute},
		Defaults: llmctl.Settings{Provider: llmctl.ProviderOpenRouter}}
}

type Request struct {
	// Model pins an OpenRouter model for this request (e.g. the vision model). Empty = the scope's
	// current provider and model.
	Model       string
	System      string
	User        string
	ImageURLs   []string // vision input, public URLs
	JSON        bool
	MaxTokens   int
	Temperature float64
	Reasoning   string // overrides the effort for this request
	Operation   string // usage label: script | fact_check | vision | topics
}

type Response struct {
	Text  string
	Usage Usage
}

// Current is the provider/model the next request without a pinned model uses.
func (c *Client) Current(ctx context.Context) llmctl.Settings {
	d := c.Defaults
	if d.Effort == "" {
		d.Effort = c.ReasoningEffort
	}
	s := d
	if c.Settings != nil {
		if p := c.Settings(ctx); p != nil {
			s = p.Merge(d)
		}
	}
	if s.Provider == "" {
		s.Provider = llmctl.ProviderOpenRouter
	}
	return s
}

// Keys reports which providers have a key (the AI tab only offers those).
func (c *Client) Keys() map[string]bool {
	return map[string]bool{llmctl.ProviderOpenRouter: c.APIKey != "", llmctl.ProviderAnthropic: c.AnthropicKey != ""}
}

// route resolves the provider, model and default effort of one request.
func (c *Client) route(ctx context.Context, r Request) (provider, model, effort string) {
	cur := c.Current(ctx)
	effort = cur.Effort
	if r.Model != "" {
		return llmctl.ProviderOpenRouter, r.Model, effort
	}
	return cur.Provider, cur.Model(), effort
}

type message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// body is the OpenRouter payload; the request's own Reasoning wins over defaultEffort.
func (r Request) body(defaultEffort string) map[string]any {
	msgs := []message{}
	if r.System != "" {
		msgs = append(msgs, message{"system", r.System})
	}
	var content any = r.User
	if len(r.ImageURLs) > 0 {
		parts := []map[string]any{{"type": "text", "text": r.User}}
		for _, u := range r.ImageURLs {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": u}})
		}
		content = parts
	}
	msgs = append(msgs, message{"user", content})
	b := map[string]any{"model": r.Model, "messages": msgs, "usage": map[string]bool{"include": true}}
	if r.JSON {
		b["response_format"] = map[string]string{"type": "json_object"}
	}
	if r.MaxTokens > 0 {
		b["max_tokens"] = r.MaxTokens
	}
	b["temperature"] = r.Temperature
	effort := r.Reasoning
	if effort == "" {
		effort = defaultEffort
	}
	if effort != "" {
		b["reasoning"] = map[string]string{"effort": effort}
	}
	return b
}

// Chat sends one request, retrying transient failures (429, 5xx, empty answer).
func (c *Client) Chat(ctx context.Context, r Request) (Response, error) {
	provider, model, effort := c.route(ctx, r)
	if model == "" {
		return Response{}, fmt.Errorf("llm: no %s model configured (AI tab or STORY_MODEL_WRITER)", provider)
	}
	r.Model = model
	var (
		resp Response
		err  error
	)
	if provider == llmctl.ProviderAnthropic {
		resp, err = c.anthropic(ctx, r, effort)
	} else {
		resp, err = c.openRouter(ctx, r, effort)
	}
	if err != nil {
		return Response{}, err
	}
	resp.Usage.Calls = 1
	c.mu.Lock()
	c.total.Add(resp.Usage)
	c.mu.Unlock()
	return resp, nil
}

func (c *Client) openRouter(ctx context.Context, r Request, effort string) (Response, error) {
	if c.APIKey == "" {
		return Response{}, fmt.Errorf("llm: OPENROUTER_API_KEY is not set")
	}
	payload, _ := json.Marshal(r.body(effort))
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return Response{}, ctx.Err()
			case <-time.After(time.Duration(attempt) * 3 * time.Second):
			}
		}
		resp, retry, err := c.once(ctx, payload)
		c.record(ctx, r.Operation, llmctl.ProviderOpenRouter, r.Model, resp.Usage, err == nil, true)
		if err == nil {
			return resp, nil
		}
		last = err
		if !retry {
			break
		}
	}
	return Response{}, last
}

func (c *Client) record(ctx context.Context, op, provider, model string, u Usage, ok, priced bool) {
	if c.Record == nil {
		return
	}
	if op == "" {
		op = "chat"
	}
	rec := llmctl.Usage{At: time.Now().UTC(), Service: Service, Operation: op, Provider: provider, Model: model,
		InputTokens: int64(u.PromptTokens), OutputTokens: int64(u.CompletionTokens), OK: ok}
	if priced {
		cost := u.CostUSD
		rec.CostUSD = &cost
	}
	c.Record(ctx, rec)
}

func (c *Client) once(ctx context.Context, payload []byte) (Response, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return Response{}, false, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Response{}, true, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Response{}, true, err
	}
	if resp.StatusCode != http.StatusOK {
		transient := resp.StatusCode == 408 || resp.StatusCode == 429 || resp.StatusCode >= 500
		return Response{}, transient, fmt.Errorf("llm: %s: %s", resp.Status, truncate(string(body), 300))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Response{}, true, fmt.Errorf("llm: bad response: %w", err)
	}
	if out.Error != nil {
		return Response{Usage: out.Usage}, true, fmt.Errorf("llm: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return Response{Usage: out.Usage}, true, fmt.Errorf("llm: no choices in the answer")
	}
	if strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		// finish_reason "length" means the token budget went on reasoning: raise max_tokens or lower the effort.
		return Response{Usage: out.Usage}, true, fmt.Errorf("llm: empty answer (finish_reason=%s, completion_tokens=%d)", out.Choices[0].FinishReason, out.Usage.CompletionTokens)
	}
	return Response{Text: out.Choices[0].Message.Content, Usage: out.Usage}, false, nil
}

// JSON asks for a JSON object and decodes it into v. A malformed answer is retried once with
// the parse error, which fixes most one-off formatting slips.
func (c *Client) JSON(ctx context.Context, r Request, v any) (Usage, error) {
	r.JSON = true
	var spent Usage
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := c.Chat(ctx, r)
		if err != nil {
			return spent, err
		}
		spent.Add(resp.Usage)
		err = json.Unmarshal([]byte(ExtractJSON(resp.Text)), v)
		if err == nil {
			return spent, nil
		}
		r.User += "\n\nТвой предыдущий ответ не разобрался как JSON (" + err.Error() + "). Верни только корректный JSON-объект без пояснений и без markdown."
	}
	return spent, fmt.Errorf("llm: answer is not valid JSON")
}

// Total returns everything spent through this client.
func (c *Client) Total() Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total
}

// ExtractJSON strips markdown fences and surrounding prose around the first JSON object.
func ExtractJSON(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			return s[i : j+1]
		}
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
