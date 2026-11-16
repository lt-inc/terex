package llmctl

import (
	"errors"
	"testing"
)

func TestNormalizeRejectsWhatWouldBreakRequests(t *testing.T) {
	ok, err := Settings{Provider: " Anthropic ", AnthropicModel: " claude-haiku-5-5 ", Effort: "LOW"}.Normalize()
	if err != nil || ok.Provider != ProviderAnthropic || ok.AnthropicModel != "claude-haiku-5-5" || ok.Effort != "low" {
		t.Fatalf("normalize = %+v, %v", ok, err)
	}
	for _, bad := range []Settings{
		{Provider: "openai"},
		{Provider: ProviderAnthropic, AnthropicModel: "anthropic/claude-opus-5.5"},
		{Provider: ProviderOpenRouter, OpenRouterModel: "two words"},
		{Provider: ProviderOpenRouter, Effort: "extreme"},
	} {
		if _, err := bad.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v accepted", bad)
		}
	}
	if got := (Settings{Provider: ProviderAnthropic}).Merge(Settings{Provider: ProviderOpenRouter, AnthropicModel: "claude-opus-5-5", Effort: "medium"}); got.Model() != "claude-opus-5-5" || got.Effort != "medium" {
		t.Fatalf("merge = %+v", got)
	}
	if c, ok := AnthropicCost("claude-opus-5-5", 1_000_000, 100_000); !ok || c != 6 {
		t.Fatalf("cost = %v %v", c, ok)
	}
}
