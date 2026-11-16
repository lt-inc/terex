package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/shared/constant"

	"terex/proto/llmctl"
)

const (
	ProviderOpenRouter = llmctl.ProviderOpenRouter
	ProviderAnthropic  = llmctl.ProviderAnthropic

	DefaultAnthropicModel = "claude-opus-5-5"
	// Thinking counts towards max_tokens; the answers themselves are a few thousand tokens at most.
	anthropicMaxTokens = 16000
)

// NewAnthropic returns a client that sends the same prompts to the Anthropic Messages API.
func NewAnthropic(key, model string) *Client {
	c := New(key, model)
	c.Provider, c.URL = ProviderAnthropic, "" // empty URL = the SDK's default endpoint
	return c
}

// keyEnv names the variable that must hold the key of the configured provider.
func (c *Client) keyEnv() string {
	if c.Provider == ProviderAnthropic {
		return "ANTHROPIC_API_KEY"
	}
	return "OPENROUTER_API_KEY"
}

// onceAnthropic performs one Messages API request. Retries stay in complete(), so the SDK's own are off.
func (c *Client) onceAnthropic(ctx context.Context, operation, prompt string) (content string, transient bool, err error) {
	opts := []option.RequestOption{option.WithAPIKey(c.Key), option.WithHTTPClient(c.HTTP), option.WithMaxRetries(0)}
	if c.URL != "" {
		opts = append(opts, option.WithBaseURL(c.URL))
	}
	client := anthropic.NewClient(opts...)
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(c.Model),
		MaxTokens: anthropicMaxTokens,
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt))},
	}
	if llmctl.AnthropicFallbacks(c.Model) {
		// A policy decline is re-served by the server-defined fallback model inside the same call.
		params.Fallbacks = anthropic.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()}
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	if c.Effort != "" {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(c.Effort)
	}
	start := time.Now()
	msg, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		c.record(ctx, operation, "", 0, 0, nil, false)
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			slog.InfoContext(ctx, "anthropic request", "service", "gpu-be", "operation", operation, "model", c.Model,
				"status", apiErr.StatusCode, "took", time.Since(start).Round(time.Millisecond))
			s := apiErr.StatusCode
			return "", s == http.StatusRequestTimeout || s == http.StatusTooManyRequests || s >= 500,
				fmt.Errorf("anthropic HTTP %d: %s", s, snippet([]byte(apiErr.RawJSON())))
		}
		slog.WarnContext(ctx, "anthropic request", "service", "gpu-be", "operation", operation,
			"model", c.Model, "status", "transport_error", "took", time.Since(start).Round(time.Millisecond), "err", err)
		return "", ctx.Err() == nil, err
	}
	slog.InfoContext(ctx, "anthropic request", "service", "gpu-be", "operation", operation, "model", msg.Model,
		"status", http.StatusOK, "stop_reason", msg.StopReason, "took", time.Since(start).Round(time.Millisecond),
		"prompt_tokens", msg.Usage.InputTokens, "completion_tokens", msg.Usage.OutputTokens)
	inTok, outTok := msg.Usage.InputTokens+msg.Usage.CacheCreationInputTokens+msg.Usage.CacheReadInputTokens, msg.Usage.OutputTokens
	var cost *float64
	if v, ok := llmctl.AnthropicCost(string(msg.Model), inTok, outTok); ok {
		cost = &v
	}
	defer func() { c.record(ctx, operation, string(msg.Model), inTok, outTok, cost, err == nil) }()
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", false, fmt.Errorf("anthropic declined the request (%s)", msg.StopDetails.Category)
	}
	var text strings.Builder
	for _, b := range msg.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	out := jsonObject(text.String())
	if out == "" {
		return "", msg.StopReason != anthropic.BetaStopReasonMaxTokens, fmt.Errorf("anthropic returned no completion (stop_reason %s)", msg.StopReason)
	}
	return out, false, nil
}

// jsonObject cuts the outermost {...} out of the answer: without OpenRouter's json_object mode the model
// may still wrap the JSON in a fence or a sentence.
func jsonObject(s string) string {
	s = strings.TrimSpace(s)
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
