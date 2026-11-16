package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"terex/gpu-be/internal/domain"
)

func TestAnthropicFindSendsEffortAndRetriesOverload(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("X-Api-Key") != "key" {
			t.Errorf("unexpected request %s key=%q", r.URL.Path, r.Header.Get("X-Api-Key"))
		}
		var req struct {
			Model        string `json:"model"`
			OutputConfig struct {
				Effort string `json:"effort"`
			} `json:"output_config"`
			Fallbacks any `json:"fallbacks"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "claude-opus-5-5" || req.OutputConfig.Effort != "low" || req.Fallbacks != "default" {
			t.Errorf("unexpected body: %+v", req)
		}
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			w.WriteHeader(529)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"end_turn",
			"content":[{"type":"thinking","thinking":"","signature":"s"},{"type":"text","text":"Here:\n` + "```json" + `\n{\"highlights\":[{\"from\":1,\"to\":4,\"title\":\"T\",\"hashtags\":[\"a\"]}]}\n` + "```" + `"}],
			"usage":{"input_tokens":10,"output_tokens":5}}`))
	}))
	defer srv.Close()
	c := NewAnthropic("key", DefaultAnthropicModel)
	c.URL, c.Backoff, c.Effort = srv.URL, time.Millisecond, "low"

	picks, err := c.Find(context.Background(), []domain.Sentence{{ID: 1, Start: 0, End: 30, Text: "x"}}, domain.ClipLimits{MinSec: 15, MaxSec: 90, MaxClips: 3})
	if err != nil || len(picks) != 1 || picks[0].From != 1 || picks[0].To != 4 {
		t.Fatalf("picks=%+v err=%v", picks, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("want 1 retry after 529, got %d calls", calls.Load())
	}
}
