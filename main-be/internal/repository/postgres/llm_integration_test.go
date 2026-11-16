package postgres

import (
	"context"
	"testing"
	"time"

	"terex/proto/llmctl"
)

func TestLLMSettingsAndUsage(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if v, err := s.LLMSettings(ctx, llmctl.ScopeClips); err != nil || v != nil {
		t.Fatalf("unset settings = %+v, %v", v, err)
	}
	for _, p := range []string{llmctl.ProviderOpenRouter, llmctl.ProviderAnthropic} {
		if err := s.SaveLLMSettings(ctx, llmctl.ScopeClips, llmctl.Settings{Provider: p, AnthropicModel: "claude-haiku-5-5", Effort: "low"}); err != nil {
			t.Fatal(err)
		}
	}
	if v, err := s.LLMSettings(ctx, llmctl.ScopeClips); err != nil || v == nil || v.Provider != llmctl.ProviderAnthropic || v.Model() != "claude-haiku-5-5" {
		t.Fatalf("settings = %+v, %v", v, err)
	}
	cost := 0.5
	now := time.Now().UTC()
	if err := s.InsertLLMUsage(ctx, []llmctl.Usage{
		{At: now, Service: "gpu-be", Operation: "highlights", Provider: "openrouter", Model: "m", InputTokens: 100, OutputTokens: 10, CostUSD: &cost, OK: true},
		{At: now, Service: "gpu-be", Operation: "highlights", Provider: "openrouter", Model: "m", OK: false},
		{At: now.AddDate(0, 0, -10), Service: "gpu-be", Operation: "highlights", Provider: "openrouter", Model: "m", InputTokens: 7, OK: true},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.LLMUsage(ctx, now.AddDate(0, 0, -1))
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if r := rows[0]; r.Requests != 2 || r.Failed != 1 || r.InputTokens != 100 || r.CostUSD != 0.5 || r.PricedRequests != 1 || r.Day != now.Format("2006-01-02") {
		t.Fatalf("row = %+v", r)
	}
}
