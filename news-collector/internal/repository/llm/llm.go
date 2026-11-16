// Package llm talks to OpenRouter: embeddings for dedup/clustering/relevance and chat
// completions for post generation. Chat completions can go to Anthropic instead (WithAnthropic),
// and the panel can switch the provider/model at runtime (SetSettings).
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"terex/news-collector/internal/metrics"
	"terex/proto/llmctl"
)

type Client struct {
	BaseURL        string // default https://openrouter.ai/api/v1
	APIKey         string
	Model          string // default chat model
	EmbeddingModel string
	HTTP           *http.Client
	Log            *slog.Logger
	// Provider of chat completions: ProviderOpenRouter (default) or ProviderAnthropic.
	Provider       string
	AnthropicKey   string
	AnthropicModel string // default chat model when Provider is anthropic
	AnthropicURL   string // empty = the SDK default
	// Record receives one usage record per request (optional).
	Record func(context.Context, llmctl.Usage)

	settings atomic.Pointer[llmctl.Settings] // the panel's choice; nil = the fields above
}

func New(apiKey, model, embeddingModel string) *Client {
	return &Client{BaseURL: "https://openrouter.ai/api/v1", APIKey: apiKey, Model: model, EmbeddingModel: embeddingModel, AnthropicModel: DefaultAnthropicModel, HTTP: &http.Client{Timeout: 4 * time.Minute}, Log: slog.Default().With("service", "news-collector"), Provider: ProviderOpenRouter}
}

// Defaults is the env configuration of chat completions.
func (c *Client) Defaults() llmctl.Settings {
	return llmctl.Settings{Provider: c.Provider, OpenRouterModel: c.Model, AnthropicModel: c.AnthropicModel}
}

// SetSettings applies the panel's choice (nil = back to env defaults).
func (c *Client) SetSettings(s *llmctl.Settings) { c.settings.Store(s) }

// Current is the chat configuration the next request uses.
func (c *Client) Current() llmctl.Settings {
	if p := c.settings.Load(); p != nil {
		return p.Merge(c.Defaults())
	}
	return c.Defaults()
}

// Keys reports which providers have a key.
func (c *Client) Keys() map[string]bool {
	return map[string]bool{ProviderOpenRouter: c.APIKey != "", ProviderAnthropic: c.AnthropicKey != ""}
}

// Ready reports whether both embeddings (always OpenRouter) and chat completions are configured.
func (c *Client) Ready() bool {
	return c != nil && c.APIKey != "" && (c.Current().Provider != ProviderAnthropic || c.AnthropicKey != "")
}

func (c *Client) record(ctx context.Context, kind, provider, model string, in, out int64, cost *float64, ok bool) {
	if c.Record != nil {
		c.Record(ctx, llmctl.Usage{At: time.Now().UTC(), Service: "news-collector", Operation: kind, Provider: provider, Model: model,
			InputTokens: in, OutputTokens: out, CostUSD: cost, OK: ok})
	}
}

func (c *Client) WithLogger(log *slog.Logger) *Client {
	if log != nil {
		c.Log = log
	}
	return c
}

var ErrNotConfigured = errors.New("LLM is not configured: OPENROUTER_API_KEY (embeddings) and ANTHROPIC_API_KEY when LLM_PROVIDER=anthropic")

type tokenUsage struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	TotalTokens      int      `json:"total_tokens"`
	Cost             *float64 `json:"cost"` // USD, OpenRouter usage accounting
}

type apiError struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) post(ctx context.Context, path, model string, in, out any) (err error) {
	if !c.Ready() {
		return ErrNotConfigured
	}
	kind := "chat"
	if path == "/embeddings" {
		kind = "embedding"
	}
	started := time.Now()
	defer func() { observe(kind, started, err) }()
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*3) * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Content-Type", "application/json")
		startedAttempt := time.Now()
		res, err := c.HTTP.Do(req)
		if err != nil {
			c.Log.WarnContext(ctx, "openrouter request", "operation", kind, "model", model, "attempt", attempt+1, "status", "transport_error", "took", time.Since(startedAttempt).Round(time.Millisecond), "err", err)
			c.record(ctx, kind, ProviderOpenRouter, model, 0, 0, nil, false)
			last = fmt.Errorf("openrouter unavailable")
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		var meta struct {
			Model string     `json:"model"`
			Usage tokenUsage `json:"usage"`
		}
		_ = json.Unmarshal(bytes.TrimSpace(data), &meta)
		if meta.Model == "" {
			meta.Model = model
		}
		c.record(ctx, kind, ProviderOpenRouter, meta.Model, int64(meta.Usage.PromptTokens), int64(meta.Usage.CompletionTokens), meta.Usage.Cost, res.StatusCode == http.StatusOK)
		args := []any{"operation", kind, "model", model, "attempt", attempt + 1, "status", res.StatusCode,
			"took", time.Since(startedAttempt).Round(time.Millisecond), "body_bytes", len(data)}
		if meta.Usage.PromptTokens > 0 || meta.Usage.CompletionTokens > 0 || meta.Usage.TotalTokens > 0 {
			args = append(args, "prompt_tokens", meta.Usage.PromptTokens, "completion_tokens", meta.Usage.CompletionTokens, "total_tokens", meta.Usage.TotalTokens)
		}
		c.Log.InfoContext(ctx, "openrouter request", args...)
		if res.StatusCode == 408 || res.StatusCode == 429 || res.StatusCode >= 500 {
			last = fmt.Errorf("openrouter HTTP %d", res.StatusCode)
			continue
		}
		if res.StatusCode != http.StatusOK {
			var e apiError
			_ = json.Unmarshal(data, &e)
			if e.Error.Message == "" {
				e.Error.Message = fmt.Sprintf("HTTP %d", res.StatusCode)
			}
			return fmt.Errorf("openrouter: %s", e.Error.Message)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			last = fmt.Errorf("openrouter returned an empty response")
			continue
		}
		if err = json.Unmarshal(data, out); err != nil {
			last = fmt.Errorf("openrouter returned invalid JSON")
			continue
		}
		return nil
	}
	return last
}

func observe(kind string, started time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	metrics.LLMRequests.WithLabelValues(kind, result).Inc()
	metrics.LLMDuration.WithLabelValues(kind).Observe(time.Since(started).Seconds())
}

// Embed returns one vector per input text, in order.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := c.post(ctx, "/embeddings", c.EmbeddingModel, map[string]any{"model": c.EmbeddingModel, "input": texts}, &out); err != nil {
		return nil, err
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("openrouter returned %d embeddings for %d texts", len(out.Data), len(texts))
	}
	vectors := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(texts) || len(d.Embedding) == 0 {
			return nil, fmt.Errorf("openrouter returned an invalid embedding")
		}
		vectors[d.Index] = d.Embedding
	}
	for _, v := range vectors {
		if v == nil {
			return nil, fmt.Errorf("openrouter skipped an embedding")
		}
	}
	return vectors, nil
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// JSON runs a chat completion in JSON mode and decodes the answer into out.
func (c *Client) JSON(ctx context.Context, model string, messages []Message, out any) error {
	if !c.Ready() {
		return ErrNotConfigured
	}
	var (
		content string
		err     error
	)
	if s := c.Current(); s.Provider == ProviderAnthropic {
		content, err = c.anthropicText(ctx, anthropicModel(model, s.AnthropicModel), s.Effort, messages)
	} else {
		content, err = c.openRouterText(ctx, openRouterModel(model, s.OpenRouterModel), s.Effort, messages)
	}
	if err != nil {
		return err
	}
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	if err := json.Unmarshal([]byte(strings.TrimSpace(content)), out); err != nil {
		return fmt.Errorf("model answer is not valid JSON")
	}
	return nil
}

// openRouterModel: a flow's own model is used only when it is an OpenRouter id ("vendor/model").
func openRouterModel(model, def string) string {
	if !strings.Contains(model, "/") {
		return def
	}
	return model
}

func (c *Client) openRouterText(ctx context.Context, model, effort string, messages []Message) (string, error) {
	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	req := map[string]any{
		"model":           model,
		"messages":        messages,
		"temperature":     0.4,
		"response_format": map[string]string{"type": "json_object"},
		"usage":           map[string]bool{"include": true},
	}
	if effort != "" {
		req["reasoning"] = map[string]string{"effort": effort}
	}
	if err := c.post(ctx, "/chat/completions", model, req, &res); err != nil {
		return "", err
	}
	if len(res.Choices) == 0 {
		return "", fmt.Errorf("openrouter returned no choices")
	}
	return strings.TrimSpace(res.Choices[0].Message.Content), nil
}
