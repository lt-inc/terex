package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"terex/proto/llmctl"
)

func TestPanelChoiceRoutesToAnthropicAndRecordsUsage(t *testing.T) {
	var body map[string]any
	anth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/messages") || r.Header.Get("X-Api-Key") != "ak" {
			t.Errorf("%s %s key=%q", r.Method, r.URL.Path, r.Header.Get("X-Api-Key"))
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"claude-sonnet-5-5","stop_reason":"end_turn",
			"content":[{"type":"text","text":"Вот: {\"a\": 3}"}],"usage":{"input_tokens":1000,"output_tokens":100}}`))
	}))
	defer anth.Close()
	or, _ := server(t, `{"a": 1}`)

	c := New(or.URL, "k")
	c.AnthropicKey, c.AnthropicURL = "ak", anth.URL
	c.Defaults = llmctl.Settings{Provider: llmctl.ProviderOpenRouter, OpenRouterModel: "or/model", AnthropicModel: "claude-opus-5-5"}
	panel := &llmctl.Settings{Provider: llmctl.ProviderAnthropic, AnthropicModel: "claude-sonnet-5-5", Effort: "low"}
	c.Settings = func(context.Context) *llmctl.Settings { return panel }
	var recs []llmctl.Usage
	c.Record = func(_ context.Context, u llmctl.Usage) { recs = append(recs, u) }

	var v struct{ A int }
	u, err := c.JSON(context.Background(), Request{System: "s", User: "u", ImageURLs: []string{"https://x/1.jpg"}, Operation: "vision"}, &v)
	if err != nil || v.A != 3 {
		t.Fatalf("%v %+v", err, v)
	}
	if body["model"] != "claude-sonnet-5-5" || body["output_config"].(map[string]any)["effort"] != "low" {
		t.Fatalf("request %+v", body)
	}
	content := body["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if len(content) != 2 || content[1].(map[string]any)["source"].(map[string]any)["url"] != "https://x/1.jpg" {
		t.Fatalf("image block %+v", content)
	}
	// claude-sonnet-5-5 is $2/$10 per million tokens.
	if len(recs) != 1 || recs[0].Service != Service || recs[0].Operation != "vision" || recs[0].Provider != "anthropic" || *recs[0].CostUSD != 0.003 || u.CostUSD != 0.003 {
		t.Fatalf("usage %+v %+v", recs, u)
	}

	// A pinned model (vision on OpenRouter) ignores the panel's provider.
	recs = nil
	if _, err := c.JSON(context.Background(), Request{Model: "or/vision", User: "u", Operation: "vision"}, &v); err != nil || v.A != 1 {
		t.Fatalf("%v %+v", err, v)
	}
	if len(recs) != 1 || recs[0].Provider != "openrouter" || recs[0].Model != "or/vision" {
		t.Fatalf("%+v", recs)
	}

	// Without a panel choice the env defaults apply.
	panel = nil
	if cur := c.Current(context.Background()); cur.Provider != "openrouter" || cur.Model() != "or/model" {
		t.Fatalf("%+v", cur)
	}
}
