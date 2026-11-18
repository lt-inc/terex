package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func server(t *testing.T, answers ...string) (*httptest.Server, *int32) {
	var n int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "no", 401)
			return
		}
		i := int(atomic.AddInt32(&n, 1)) - 1
		a := answers[min(i, len(answers)-1)]
		if a == "500" {
			http.Error(w, "boom", 500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": a}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "cost": 0.001},
		})
	}))
	t.Cleanup(s.Close)
	return s, &n
}

func TestJSONFencedAndCost(t *testing.T) {
	s, _ := server(t, "Вот ответ:\n```json\n{\"a\": 1}\n```")
	c := New(s.URL, "k")
	var v struct{ A int }
	u, err := c.JSON(context.Background(), Request{Model: "m", User: "x"}, &v)
	if err != nil || v.A != 1 {
		t.Fatalf("%v %+v", err, v)
	}
	if u.CostUSD != 0.001 || c.Total().Calls != 1 {
		t.Fatalf("usage %+v total %+v", u, c.Total())
	}
}

func TestJSONRepairsOnce(t *testing.T) {
	s, n := server(t, "{broken", `{"a": 2}`)
	var v struct{ A int }
	if _, err := New(s.URL, "k").JSON(context.Background(), Request{Model: "m", User: "x"}, &v); err != nil || v.A != 2 {
		t.Fatalf("%v %+v", err, v)
	}
	if *n != 2 {
		t.Fatalf("calls %d", *n)
	}
}

func TestRetriesTransient(t *testing.T) {
	s, n := server(t, "500", "ok")
	c := New(s.URL, "k")
	r, err := c.Chat(context.Background(), Request{Model: "m", User: "x"})
	if err != nil || r.Text != "ok" || *n != 2 {
		t.Fatalf("%v %q %d", err, r.Text, *n)
	}
}

func TestPermanentErrorNotRetried(t *testing.T) {
	s, n := server(t, "ok")
	if _, err := New(s.URL, "bad").Chat(context.Background(), Request{Model: "m", User: "x"}); err == nil {
		t.Fatal("want 401")
	}
	if *n != 0 {
		t.Fatal("handler must reject before counting")
	}
}

func TestVisionBody(t *testing.T) {
	b := Request{Model: "m", User: "q", ImageURLs: []string{"http://x/1.jpg"}}.body("")
	msgs := b["messages"].([]message)
	parts := msgs[len(msgs)-1].Content.([]map[string]any)
	if len(parts) != 2 || parts[1]["type"] != "image_url" {
		t.Fatalf("%+v", parts)
	}
}

func TestReasoningEffortDefaultAndOverride(t *testing.T) {
	if _, ok := (Request{Model: "m"}).body("")["reasoning"]; ok {
		t.Fatal("no effort configured, none must be sent")
	}
	if got := (Request{Model: "m"}).body("low")["reasoning"].(map[string]string)["effort"]; got != "low" {
		t.Fatalf("client default not used: %q", got)
	}
	if got := (Request{Model: "m", Reasoning: "high"}).body("low")["reasoning"].(map[string]string)["effort"]; got != "high" {
		t.Fatalf("request override not used: %q", got)
	}
}
