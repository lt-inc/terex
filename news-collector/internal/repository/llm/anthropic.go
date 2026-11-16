package llm

import (
	"context"
	"errors"
	"fmt"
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
	// Thinking counts towards max_tokens; a long-form site article is a few thousand tokens.
	anthropicMaxTokens = 16000
)

// WithAnthropic sends chat completions to the Anthropic Messages API. Embeddings stay on OpenRouter:
// Anthropic has no embeddings endpoint.
func (c *Client) WithAnthropic(key, model string) *Client {
	c.Provider, c.AnthropicKey, c.AnthropicModel = ProviderAnthropic, key, model
	return c
}

// anthropicModel picks the model for a chat call: a flow's own model is used only when it is an
// Anthropic id; OpenRouter ids ("vendor/model") fall back to the service default.
func anthropicModel(model, def string) string {
	if model == "" || strings.Contains(model, "/") {
		return def
	}
	return model
}

func (c *Client) anthropicText(ctx context.Context, model, effort string, messages []Message) (content string, err error) {
	started := time.Now()
	defer func() { observe("chat", started, err) }()
	opts := []option.RequestOption{option.WithAPIKey(c.AnthropicKey), option.WithHTTPClient(c.HTTP), option.WithMaxRetries(2)}
	if c.AnthropicURL != "" {
		opts = append(opts, option.WithBaseURL(c.AnthropicURL))
	}
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: anthropicMaxTokens,
	}
	if llmctl.AnthropicFallbacks(model) {
		// A policy decline is re-served by the server-defined fallback model inside the same call.
		params.Fallbacks = anthropic.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()}
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	if effort != "" {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(effort)
	}
	for _, m := range messages {
		switch m.Role {
		case "system":
			params.System = append(params.System, anthropic.BetaTextBlockParam{Text: m.Content})
		case "assistant":
			params.Messages = append(params.Messages, anthropic.BetaMessageParam{Role: anthropic.BetaMessageParamRoleAssistant,
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(m.Content)}})
		default:
			params.Messages = append(params.Messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(m.Content)))
		}
	}
	client := anthropic.NewClient(opts...)
	msg, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		c.record(ctx, "chat", ProviderAnthropic, model, 0, 0, nil, false)
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			c.Log.InfoContext(ctx, "anthropic request", "operation", "chat", "model", model, "status", apiErr.StatusCode, "took", time.Since(started).Round(time.Millisecond))
			return "", fmt.Errorf("anthropic: HTTP %d", apiErr.StatusCode)
		}
		c.Log.WarnContext(ctx, "anthropic request", "operation", "chat", "model", model, "status", "transport_error", "took", time.Since(started).Round(time.Millisecond), "err", err)
		return "", fmt.Errorf("anthropic unavailable")
	}
	c.Log.InfoContext(ctx, "anthropic request", "operation", "chat", "model", msg.Model, "status", 200, "stop_reason", msg.StopReason,
		"took", time.Since(started).Round(time.Millisecond), "prompt_tokens", msg.Usage.InputTokens, "completion_tokens", msg.Usage.OutputTokens)
	inTok, outTok := msg.Usage.InputTokens+msg.Usage.CacheCreationInputTokens+msg.Usage.CacheReadInputTokens, msg.Usage.OutputTokens
	var cost *float64
	if v, ok := llmctl.AnthropicCost(string(msg.Model), inTok, outTok); ok {
		cost = &v
	}
	c.record(ctx, "chat", ProviderAnthropic, string(msg.Model), inTok, outTok, cost, msg.StopReason != anthropic.BetaStopReasonRefusal)
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", fmt.Errorf("anthropic declined the request (%s)", msg.StopDetails.Category)
	}
	var text strings.Builder
	for _, b := range msg.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	// Without OpenRouter's json_object mode the model may still wrap the JSON in a fence or a sentence.
	s := strings.TrimSpace(text.String())
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		s = s[i : j+1]
	}
	if s == "" {
		return "", fmt.Errorf("anthropic returned no completion (stop_reason %s)", msg.StopReason)
	}
	return s, nil
}
