// Package server is the HTTP face of story-engine: health, metrics and a small JSON API.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"terex/story-engine/internal/engine"
	"terex/story-engine/internal/llm"
)

type Server struct {
	Engine *engine.Engine
	LLM    *llm.Client
	// Token, when set, is required (Authorization: Bearer) for everything except /health and /metrics.
	Token string
	// Kick wakes the worker after a story is queued; may be nil.
	Kick func()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /metrics", s.metrics)
	mux.Handle("GET /flows", s.auth(http.HandlerFunc(s.flows)))
	mux.Handle("GET /stories", s.auth(http.HandlerFunc(s.list)))
	mux.Handle("GET /stories/{id}", s.auth(http.HandlerFunc(s.get)))
	mux.Handle("POST /stories", s.auth(http.HandlerFunc(s.create)))
	mux.Handle("GET /stories/{id}/video", s.auth(http.HandlerFunc(s.video)))
	mux.Handle("POST /stories/{id}/retry", s.auth(http.HandlerFunc(s.retry)))
	return mux
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Token != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
				writeJSON(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) flows(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.Engine.Flows)
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	out := []engine.Story{}
	for _, st := range s.Engine.List() {
		if status == "" || st.Status == status {
			st.Script, st.Pictures = nil, nil // the list stays small; GET /stories/{id} has the details
			out = append(out, st)
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	st, ok := s.Engine.Get(r.PathValue("id"))
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) video(w http.ResponseWriter, r *http.Request) {
	links, err := s.Engine.VideoLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		code := 409
		if strings.Contains(err.Error(), "not found") {
			code = 404
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, links)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FlowID string `json:"flow_id"`
		Topic  string `json:"topic"` // Wikipedia article title; empty = the flow picks one
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad JSON"})
		return
	}
	st, err := s.Engine.Enqueue(r.Context(), in.FlowID, strings.TrimSpace(in.Topic))
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if s.Kick != nil {
		s.Kick()
	}
	writeJSON(w, 202, st)
}

func (s *Server) retry(w http.ResponseWriter, r *http.Request) {
	if err := s.Engine.Retry(r.Context(), r.PathValue("id")); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if s.Kick != nil {
		s.Kick()
	}
	writeJSON(w, 202, map[string]string{"status": "queued"})
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	count := map[string]int{}
	var cost float64
	for _, st := range s.Engine.List() {
		count[st.FlowID+"\x00"+st.Status]++
		cost += st.CostUSD
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# TYPE story_engine_stories gauge\n")
	for _, k := range keys {
		p := strings.SplitN(k, "\x00", 2)
		fmt.Fprintf(&b, "story_engine_stories{flow=%q,status=%q} %d\n", p[0], p[1], count[k])
	}
	b.WriteString("# TYPE story_engine_cost_usd counter\n")
	fmt.Fprintf(&b, "story_engine_cost_usd %.6f\n", cost)
	if s.LLM != nil {
		u := s.LLM.Total()
		b.WriteString("# TYPE story_engine_llm_calls_total counter\n")
		fmt.Fprintf(&b, "story_engine_llm_calls_total %d\n", u.Calls)
		b.WriteString("# TYPE story_engine_llm_tokens_total counter\n")
		fmt.Fprintf(&b, "story_engine_llm_tokens_total{kind=\"prompt\"} %d\n", u.PromptTokens)
		fmt.Fprintf(&b, "story_engine_llm_tokens_total{kind=\"completion\"} %d\n", u.CompletionTokens)
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	w.Write([]byte(b.String()))
}
