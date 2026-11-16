package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"terex/proto/llmctl"
)

func TestLLMSettingsAndUsage(t *testing.T) {
	dsn := os.Getenv("NEWS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NEWS_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_ = s.Exec(ctx, `DROP SCHEMA IF EXISTS news_collector CASCADE`)
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveLLMSettings(ctx, llmctl.Settings{Provider: llmctl.ProviderAnthropic, AnthropicModel: "claude-sonnet-5-5"}); err != nil {
		t.Fatal(err)
	}
	if v, err := s.LLMSettings(ctx); err != nil || v == nil || v.Model() != "claude-sonnet-5-5" {
		t.Fatalf("settings = %+v, %v", v, err)
	}
	cost := 0.25
	now := time.Now().UTC()
	for _, u := range []llmctl.Usage{
		{At: now, Operation: "chat", Provider: "anthropic", Model: "claude-sonnet-5-5", InputTokens: 50, OutputTokens: 5, CostUSD: &cost, OK: true},
		{At: now, Operation: "chat", Provider: "anthropic", Model: "claude-sonnet-5-5", OK: false},
	} {
		if err = s.InsertLLMUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.LLMUsage(ctx, now.AddDate(0, 0, -1))
	if err != nil || len(rows) != 1 || rows[0].Requests != 2 || rows[0].Failed != 1 || rows[0].CostUSD != 0.25 || rows[0].Service != "news-collector" {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
}
