package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/shared/constant"

	"terex/proto/llmctl"
)

// anthropicMaxTokens is the budget when the request sets none; thinking counts towards it.
const anthropicMaxTokens = 16000

// anthropic sends one request to the Messages API. Images go as URL sources (Claude reads them
// itself); the JSON is cut out of the answer by ExtractJSON, there is no json_object mode.
func (c *Client) anthropic(ctx context.Context, r Request, effort string) (Response, error) {
	if c.AnthropicKey == "" {
		return Response{}, fmt.Errorf("llm: ANTHROPIC_API_KEY is not set")
	}
	if r.Reasoning != "" {
		effort = r.Reasoning
	}
	opts := []option.RequestOption{option.WithAPIKey(c.AnthropicKey), option.WithHTTPClient(c.HTTP), option.WithMaxRetries(3)}
	if c.AnthropicURL != "" {
		opts = append(opts, option.WithBaseURL(c.AnthropicURL))
	}
	maxTokens := int64(r.MaxTokens)
	if maxTokens <= 0 {
		maxTokens = anthropicMaxTokens
	}
	params := anthropic.BetaMessageNewParams{Model: anthropic.Model(r.Model), MaxTokens: maxTokens}
	if llmctl.AnthropicFallbacks(r.Model) {
		// A policy decline is re-served by the server-defined fallback model inside the same call.
		params.Fallbacks = anthropic.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()}
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	if effort != "" {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(effort)
	}
	if r.System != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: r.System}}
	}
	user := r.User
	if r.JSON {
		user += "\n\nОтветь одним JSON-объектом без пояснений."
	}
	blocks := []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(user)}
	for _, u := range r.ImageURLs {
		blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaURLImageSourceParam{URL: u}))
	}
	params.Messages = []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(blocks...)}

	client := anthropic.NewClient(opts...)
	msg, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		c.record(ctx, r.Operation, llmctl.ProviderAnthropic, r.Model, Usage{}, false, false)
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return Response{}, fmt.Errorf("anthropic: HTTP %d", apiErr.StatusCode)
		}
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, fmt.Errorf("anthropic unavailable: %w", err)
	}
	u := Usage{PromptTokens: int(msg.Usage.InputTokens + msg.Usage.CacheCreationInputTokens + msg.Usage.CacheReadInputTokens), CompletionTokens: int(msg.Usage.OutputTokens)}
	cost, priced := llmctl.AnthropicCost(string(msg.Model), int64(u.PromptTokens), int64(u.CompletionTokens))
	u.CostUSD = cost
	refused := msg.StopReason == anthropic.BetaStopReasonRefusal
	c.record(ctx, r.Operation, llmctl.ProviderAnthropic, string(msg.Model), u, !refused, priced)
	if refused {
		return Response{Usage: u}, fmt.Errorf("anthropic declined the request (%s)", msg.StopDetails.Category)
	}
	var text strings.Builder
	for _, b := range msg.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return Response{Usage: u}, fmt.Errorf("anthropic returned no text (stop_reason %s)", msg.StopReason)
	}
	return Response{Text: text.String(), Usage: u}, nil
}
