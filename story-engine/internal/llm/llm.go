// Package llm is a small OpenRouter (OpenAI-compatible) chat client with JSON answers,
// image input for vision checks, retries and cost accounting.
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
)

type Client struct {
	BaseURL string // https://openrouter.ai/api/v1
	APIKey  string
	HTTP    *http.Client
	// ReasoningEffort ("low", "medium", "high") caps how much a reasoning model thinks before it
	// answers. Without a cap such models can spend the whole token budget on thinking and return
	// an empty answer. Empty = leave the provider's default.
	ReasoningEffort string

	mu    sync.Mutex
	total Usage
}

type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost"`
	Calls            int     `json:"-"`
}

func New(baseURL, apiKey string) *Client {
	if baseURL == "" {
		baseURL = "https://openrouter.ai/api/v1"
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTP: &http.Client{Timeout: 5 * time.Minute}}
}

type Request struct {
	Model       string
	System      string
	User        string
	ImageURLs   []string // vision input, public URLs
	JSON        bool
	MaxTokens   int
	Temperature float64
	Reasoning   string // overrides Client.ReasoningEffort for this request
}

type Response struct {
	Text  string
	Usage Usage
}

type message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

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
	if r.Model == "" {
		return Response{}, fmt.Errorf("llm: model is empty")
	}
	payload, _ := json.Marshal(r.body(c.ReasoningEffort))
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
		if err == nil {
			c.mu.Lock()
			c.total.PromptTokens += resp.Usage.PromptTokens
			c.total.CompletionTokens += resp.Usage.CompletionTokens
			c.total.CostUSD += resp.Usage.CostUSD
			c.total.Calls++
			c.mu.Unlock()
			return resp, nil
		}
		last = err
		if !retry {
			break
		}
	}
	return Response{}, last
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
		return Response{}, true, fmt.Errorf("llm: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return Response{}, true, fmt.Errorf("llm: no choices in the answer")
	}
	if strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		// finish_reason "length" means the token budget went on reasoning: raise max_tokens or lower the effort.
		return Response{}, true, fmt.Errorf("llm: empty answer (finish_reason=%s, completion_tokens=%d)", out.Choices[0].FinishReason, out.Usage.CompletionTokens)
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
		spent.PromptTokens += resp.Usage.PromptTokens
		spent.CompletionTokens += resp.Usage.CompletionTokens
		spent.CostUSD += resp.Usage.CostUSD
		spent.Calls++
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
