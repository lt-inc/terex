package http

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	llmservice "terex/main-be/internal/service/llm"
	"terex/proto/llmctl"
)

type quedulaStub struct {
	err   error
	saved llmctl.Settings
	days  int
}

func (q *quedulaStub) Overview(context.Context) (*llmctl.Overview, error) {
	if q.err != nil {
		return nil, q.err
	}
	return &llmctl.Overview{Scope: llmctl.ScopeQuedula, Effective: llmctl.Settings{Provider: "openrouter", OpenRouterModel: "m"}}, nil
}
func (q *quedulaStub) Save(_ context.Context, in llmctl.Settings) (*llmctl.Overview, error) {
	q.saved = in
	return q.Overview(nil)
}
func (q *quedulaStub) Usage(_ context.Context, days int) (*llmctl.UsageReport, error) {
	q.days = days
	return &llmctl.UsageReport{Rows: []llmctl.UsageRow{{Service: "quedula", Operation: "editor-plan", Requests: 1}}}, q.err
}

func TestQuedulaLLMRoutes(t *testing.T) {
	stub := &quedulaStub{}
	a := &API{LLM: &llmservice.Service{Quedula: stub}}
	h := a.Router()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/llm/quedula", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"scope":"quedula"`) {
		t.Fatal(w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/llm/quedula/settings", strings.NewReader(`{"provider":"openrouter","openrouter_model":"google/y"}`)))
	if w.Code != 200 || stub.saved.OpenRouterModel != "google/y" {
		t.Fatal(w.Code, w.Body.String(), stub.saved)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/llm/quedula/settings", strings.NewReader(`{"provider":"bing"}`)))
	if w.Code != 400 {
		t.Fatalf("invalid provider must be a 400, got %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/llm/quedula/usage?days=30", nil))
	if w.Code != 200 || stub.days != 30 || !strings.Contains(w.Body.String(), "editor-plan") {
		t.Fatal(w.Code, w.Body.String(), stub.days)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/llm/quedula/usage?days=abc", nil))
	if w.Code != 200 || stub.days != 7 {
		t.Fatalf("default days: %d %d", w.Code, stub.days)
	}
}

func TestQuedulaLLMRouteErrors(t *testing.T) {
	// not configured -> 404 with a readable message
	a := &API{LLM: &llmservice.Service{}}
	w := httptest.NewRecorder()
	a.Router().ServeHTTP(w, httptest.NewRequest("GET", "/api/llm/quedula", nil))
	if w.Code != 404 || !strings.Contains(w.Body.String(), "quedula is not configured") {
		t.Fatal(w.Code, w.Body.String())
	}
	// unreachable -> an error status for this endpoint only
	a = &API{LLM: &llmservice.Service{Quedula: &quedulaStub{err: errors.New("quedula is unavailable")}}}
	w = httptest.NewRecorder()
	a.Router().ServeHTTP(w, httptest.NewRequest("GET", "/api/llm/quedula", nil))
	if w.Code < 500 || !strings.Contains(w.Body.String(), "quedula is unavailable") {
		t.Fatal(w.Code, w.Body.String())
	}
}
