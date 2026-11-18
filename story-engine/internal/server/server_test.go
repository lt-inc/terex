package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"terex/story-engine/internal/engine"
	"terex/story-engine/internal/store"
)

func newServer(t *testing.T, token string) (*Server, *httptest.Server) {
	e := engine.New(&engine.Engine{
		Store: store.Dir{Root: t.TempDir()}, Flows: []engine.Flow{{ID: "f", Language: "ru"}},
	})
	s := &Server{Engine: e, Token: token}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func do(t *testing.T, method, url, body, auth string) (int, string) {
	req, _ := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, b.String()
}

func TestAuthProtectsAPIButNotProbes(t *testing.T) {
	_, ts := newServer(t, "secret")
	if c, _ := do(t, "GET", ts.URL+"/health", "", ""); c != 200 {
		t.Fatal("health must be open for probes")
	}
	if c, _ := do(t, "GET", ts.URL+"/metrics", "", ""); c != 200 {
		t.Fatal("metrics must be open for Prometheus")
	}
	if c, _ := do(t, "GET", ts.URL+"/stories", "", ""); c != 401 {
		t.Fatal("stories need the token")
	}
	if c, _ := do(t, "GET", ts.URL+"/stories", "", "wrong"); c != 401 {
		t.Fatal("wrong token")
	}
	if c, _ := do(t, "GET", ts.URL+"/stories", "", "secret"); c != 200 {
		t.Fatal("right token")
	}
}

func TestCreateListGetRetry(t *testing.T) {
	_, ts := newServer(t, "")
	if c, _ := do(t, "POST", ts.URL+"/stories", `{"flow_id":"nope","topic":"x"}`, ""); c != 400 {
		t.Fatalf("unknown flow must be 400, got %d", c)
	}
	c, body := do(t, "POST", ts.URL+"/stories", `{"flow_id":"f","topic":"Багратион"}`, "")
	if c != 202 || !strings.Contains(body, `"status": "queued"`) && !strings.Contains(body, `"status":"queued"`) {
		t.Fatalf("%d %s", c, body)
	}
	if c, body := do(t, "GET", ts.URL+"/stories?status=queued", "", ""); c != 200 || !strings.Contains(body, "Багратион") {
		t.Fatalf("%d %s", c, body)
	}
	if c, _ := do(t, "GET", ts.URL+"/stories/missing", "", ""); c != 404 {
		t.Fatal("404 expected")
	}
	if c, _ := do(t, "POST", ts.URL+"/stories/missing/retry", "", ""); c != 400 {
		t.Fatal("retry of an unknown story")
	}
	if _, m := do(t, "GET", ts.URL+"/metrics", "", ""); !strings.Contains(m, `story_engine_stories{flow="f",status="queued"} 1`) {
		t.Fatalf("metrics:\n%s", m)
	}
}
