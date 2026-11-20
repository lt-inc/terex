package quedula

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"terex/main-be/internal/domain"
	"terex/proto/llmctl"
)

const overviewJSON = `{"scope":"quedula","settings":null,"effective":{"provider":"openrouter","openrouter_model":"anthropic/claude-sonnet-4.5","anthropic_model":"","effort":""},` +
	`"status":{"providers":{"openrouter":true,"anthropic":false},"defaults":{"provider":"openrouter","openrouter_model":"anthropic/claude-sonnet-4.5","anthropic_model":"","effort":""}}}`

func TestOverviewSaveUsage(t *testing.T) {
	var gotBody, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("the internal port is cluster-only: no auth header expected, got %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/internal/llm":
			_, _ = io.WriteString(w, overviewJSON)
		case r.Method == "PUT" && r.URL.Path == "/internal/llm":
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			if r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("content type %q", r.Header.Get("Content-Type"))
			}
			_, _ = io.WriteString(w, overviewJSON)
		case r.Method == "GET" && r.URL.Path == "/internal/llm/usage":
			gotQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"since":"2026-11-01T00:00:00Z","rows":[{"day":"2026-11-20","service":"quedula","operation":"editor-plan","provider":"openrouter","model":"m","requests":3,"failed":0,"input_tokens":10,"output_tokens":5,"cost_usd":0.02,"priced_requests":3}]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New(srv.URL + "/") // trailing slash must not double up
	ctx := context.Background()

	o, err := c.Overview(ctx)
	if err != nil || o.Scope != "quedula" || !o.Status.Providers["openrouter"] || o.Effective.OpenRouterModel != "anthropic/claude-sonnet-4.5" {
		t.Fatalf("%v %+v", err, o)
	}
	if _, err := c.Save(ctx, llmctl.Settings{Provider: "openrouter", OpenRouterModel: "google/y"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotBody, `"openrouter_model":"google/y"`) {
		t.Fatalf("settings not sent: %s", gotBody)
	}
	u, err := c.Usage(ctx, 30)
	if err != nil || gotQuery != "days=30" || len(u.Rows) != 1 || u.Rows[0].Service != "quedula" || u.Rows[0].CostUSD != 0.02 {
		t.Fatalf("%v %q %+v", err, gotQuery, u)
	}
}

func TestOverviewDefaultsScopeWhenMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"effective":{"provider":"openrouter"}}`)
	}))
	defer srv.Close()
	o, err := New(srv.URL).Overview(context.Background())
	if err != nil || o.Scope != llmctl.ScopeQuedula {
		t.Fatalf("%v %+v", err, o)
	}
}

func TestInvalidSettingsMapToErrInvalidWithTheMessage(t *testing.T) {
	for _, status := range []int{http.StatusUnprocessableEntity, http.StatusBadRequest} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"detail":"quedula has no API key for anthropic"}`)
		}))
		_, err := New(srv.URL).Save(context.Background(), llmctl.Settings{Provider: "anthropic"})
		srv.Close()
		if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "no API key for anthropic") {
			t.Fatalf("status %d: %v", status, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(422) }))
	defer srv.Close()
	if _, err := New(srv.URL).Save(context.Background(), llmctl.Settings{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("an empty 422 body must still be ErrInvalid: %v", err)
	}
}

func TestUnreachableAndBrokenResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing listens any more
	_, err := New(url).Overview(context.Background())
	if err == nil || err.Error() != "quedula is unavailable" {
		t.Fatalf("unreachable: %v", err)
	}
	if errors.Is(err, domain.ErrInvalid) {
		t.Fatal("an unreachable backend is not invalid input")
	}

	srv5 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv5.Close()
	if _, err := New(srv5.URL).Usage(context.Background(), 7); err == nil || !strings.Contains(err.Error(), "HTTP 500") || errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("500: %v", err)
	}

	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "not json") }))
	defer srvBad.Close()
	if _, err := New(srvBad.URL).Overview(context.Background()); err == nil || !strings.Contains(err.Error(), "bad response") {
		t.Fatalf("bad json: %v", err)
	}
}
