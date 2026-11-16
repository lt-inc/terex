package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJSONRoutesChatToAnthropic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  string `json:"model"`
			System []struct {
				Text string `json:"text"`
			} `json:"system"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		// The flow's OpenRouter model id must not leak to Anthropic; the system prompt goes to "system".
		if req.Model != DefaultAnthropicModel || len(req.System) != 1 || req.System[0].Text != "sys" || len(req.Messages) != 1 || req.Messages[0].Role != "user" {
			t.Errorf("unexpected body: %+v", req)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"end_turn",
			"content":[{"type":"text","text":"{\"text\":\"post\"}"}],"usage":{"input_tokens":3,"output_tokens":2}}`))
	}))
	defer srv.Close()

	c := New("", "deepseek/x", "emb").WithAnthropic("key", DefaultAnthropicModel)
	c.AnthropicURL = srv.URL
	if c.Ready() {
		t.Fatal("embeddings still need OPENROUTER_API_KEY")
	}
	c.APIKey = "or-key"
	var out struct{ Text string }
	if err := c.JSON(context.Background(), "deepseek/x", []Message{{Role: "system", Content: "sys"}, {Role: "user", Content: "u"}}, &out); err != nil || out.Text != "post" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}
