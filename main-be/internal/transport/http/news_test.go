package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestNewsProxyForwardsWithOwnTokenAndKeepsStatus(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/posts/7/approve" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer news-only" || r.URL.Query().Get("x") != "1" {
			t.Errorf("unexpected request %s %s auth=%q", r.Method, r.URL.String(), r.Header.Get("Authorization"))
		}
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"error":"post is not in a state that allows this"}`))
	}))
	defer remote.Close()
	a := &API{News: &NewsProxy{URL: remote.URL, Token: "news-only"}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/news/posts/7/approve?x=1", strings.NewReader(`{}`))
	r.Header.Set("Authorization", "Bearer operator-credential-must-not-leak")
	a.Router().ServeHTTP(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "allows this") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestNewsProxyRoutes(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer remote.Close()
	p := &NewsProxy{URL: remote.URL, Token: "t"}
	for _, ok := range []string{"status", "channel-stats?days=7", "articles", "sources", "sources/test", "sources/12", "sources/12/fetch", "channels", "channels/3/verify", "channels/3/test",
		"flows", "flows/9", "flows/9/generate", "flows/9/stories", "posts", "posts/5", "posts/5/approve", "posts/5/reject", "posts/5/preview", "posts/5/images",
		"ads", "ads/4", "ads/4/send", "ads/4/archive", "ads/4/restore", "ads/4/revoke", "ads/templates", "ads/templates/2", "ads/images", "ads/images/8",
		"ads/channels/3/news", "ads/recipients", "ads/preview", "ads/teasers",
		"broadcast/userbot", "broadcast/userbot/login", "broadcast/userbot/code", "broadcast/userbot/password", "broadcast/userbot/logout",
		"broadcast/chats", "broadcast/chats/import", "broadcast/chats/5", "broadcast/runs", "broadcast/runs/7", "broadcast/runs/7/pause", "broadcast/runs/7/retry"} {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", "/api/news/"+ok, nil))
		if w.Code != 200 {
			t.Errorf("%s -> %d", ok, w.Code)
		}
	}
	for _, bad := range []string{"", "../status", "flows/9/other", "flows/x", "posts/5/approve/extra", "internal", "sources/12/fetch/x", "flows/9/../../health",
		"ads/4/delete", "ads/channels/3", "broadcast", "broadcast/runs/x", "broadcast/runs/7/delete", "broadcast/userbot/session", "ads/templates/x", "ads/images/8/raw"} {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", "/api/news/"+bad, nil))
		if w.Code != 404 {
			t.Errorf("%q -> %d, want 404", bad, w.Code)
		}
	}
}

func TestNewsProxyNotConfigured(t *testing.T) {
	a := &API{}
	w := httptest.NewRecorder()
	a.Router().ServeHTTP(w, httptest.NewRequest("GET", "/api/news/status", nil))
	if w.Code != 503 {
		t.Fatalf("an unconfigured collector must answer 503, got %d", w.Code)
	}
}

func TestNewsProxyAdImages(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ads/images/8":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG"))
		case "/api/ads/images/9":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<script>"))
		case "/api/ads/images":
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"size":` + strconv.Itoa(len(body)) + `}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer remote.Close()
	p := &NewsProxy{URL: remote.URL, Token: "t"}

	w := httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("GET", "/api/news/ads/images/8", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "\x89PNG" {
		t.Fatalf("image passthrough: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	w = httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("GET", "/api/news/ads/images/9", nil))
	if w.Header().Get("Content-Type") != "application/json" {
		t.Fatal("only image types may pass through")
	}

	big := strings.Repeat("a", 3<<20) // a picture upload is larger than the usual 1 MiB limit
	w = httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("POST", "/api/news/ads/images", strings.NewReader(big)))
	if w.Code != 200 {
		t.Fatalf("picture upload -> %d", w.Code)
	}
	w = httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("POST", "/api/news/ads", strings.NewReader(big)))
	if w.Code != 400 {
		t.Fatalf("other routes keep the 1 MiB limit, got %d", w.Code)
	}
}
