package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStoryProxyForwardsFlowEditingAndPublishing(t *testing.T) {
	var got []string
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		if r.URL.Path == "/flows/missing" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"not found"}`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer engine.Close()
	p := &StoryProxy{URL: engine.URL, Token: "t"}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, httptest.NewRequest(method, "/api/story/"+path, strings.NewReader(body)))
		return rec
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "flows"}, {"PUT", "flows/flow-1a2b"}, {"DELETE", "flows/flow-1a2b"}, {"POST", "stories/20261118-x-ab/publish"},
	} {
		if rec := call(c.method, c.path, `{"a":1}`); rec.Code != 200 {
			t.Fatalf("%s %s: %d", c.method, c.path, rec.Code)
		}
	}
	if len(got) != 4 || got[1] != `PUT /flows/flow-1a2b Bearer t {"a":1}` {
		t.Fatalf("%q", got)
	}
	if rec := call("PUT", "flows/missing", "{}"); rec.Code != 404 || !strings.Contains(rec.Body.String(), `"detail"`) {
		t.Fatalf("engine errors keep their code and use detail: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct{ method, path string }{{"PUT", "flows/../stories"}, {"PATCH", "flows/x"}, {"POST", "stories/x/delete"}, {"PUT", "flows/UPPER"}} {
		if rec := call(c.method, c.path, ""); rec.Code != 404 && rec.Code != 405 {
			t.Fatalf("%s %s must be refused, got %d", c.method, c.path, rec.Code)
		}
	}
}
