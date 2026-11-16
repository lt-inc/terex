package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"terex/proto/llmctl"
)

// The panel's choice is applied per call: the model and key of the selected provider are used, and the
// usage record carries the provider-reported cost.
func TestRuntimeSettingsSwitchModelAndRecordUsage(t *testing.T) {
	var gotModel, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotModel, gotAuth = body.Model, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"model":"vendor/picked","choices":[{"message":{"content":"{\"words\":[{\"i\":0,\"ru\":\"привет\",\"en\":\"hello\"}]}"}}],"usage":{"prompt_tokens":120,"completion_tokens":30,"cost":0.0042}}`))
	}))
	defer srv.Close()

	c := New("env-key", "vendor/env-default")
	c.URL, c.Backoff = srv.URL, time.Millisecond
	c.Keys = map[string]string{ProviderOpenRouter: "or-key", ProviderAnthropic: "an-key"}
	c.Defaults = llmctl.Settings{Provider: ProviderOpenRouter, OpenRouterModel: "vendor/env-default", AnthropicModel: DefaultAnthropicModel}
	panel := &llmctl.Settings{Provider: ProviderOpenRouter, OpenRouterModel: "vendor/picked"}
	c.Settings = func(context.Context) *llmctl.Settings { return panel }
	var mu sync.Mutex
	var records []llmctl.Usage
	c.Record = func(_ context.Context, u llmctl.Usage) { mu.Lock(); records = append(records, u); mu.Unlock() }

	if _, err := c.TranslateWords(context.Background(), []string{"hello"}); err != nil {
		t.Fatal(err)
	}
	if gotModel != "vendor/picked" || gotAuth != "Bearer or-key" {
		t.Fatalf("request used model %q auth %q", gotModel, gotAuth)
	}
	if len(records) != 1 || records[0].Operation != "translation" || records[0].InputTokens != 120 || records[0].CostUSD == nil || *records[0].CostUSD != 0.0042 || !records[0].OK {
		t.Fatalf("usage records = %+v", records)
	}
	if c.Model != "vendor/env-default" {
		t.Fatalf("the shared client was modified: %q", c.Model)
	}

	// Switching to Anthropic takes its key and model and leaves the OpenRouter endpoint.
	panel = &llmctl.Settings{Provider: ProviderAnthropic}
	got := c.forCall(context.Background())
	if got.Provider != ProviderAnthropic || got.Key != "an-key" || got.Model != DefaultAnthropicModel || got.URL != "" {
		t.Fatalf("anthropic call config = %s %s %s %q", got.Provider, got.Key, got.Model, got.URL)
	}
}
