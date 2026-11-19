package http

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// StoryProxy forwards the panel's /api/story/* calls to the internal story-engine. The token is
// optional because the engine is only reachable inside the cluster; when set it is sent as a bearer.
type StoryProxy struct {
	URL, Token string
	Client     *http.Client
}

var storyPath = regexp.MustCompile(`^(flows(/[a-z0-9-]{1,40})?|stories(/[A-Za-z0-9-]{1,96}(/(retry|video|publish))?)?)$`)

func (p *StoryProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p == nil || p.URL == "" {
		writeJSON(w, 503, map[string]string{"detail": "story engine is not configured"})
		return
	}
	suffix := strings.TrimPrefix(r.URL.Path, "/api/story/")
	if !storyPath.MatchString(suffix) {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete {
		writeJSON(w, 405, map[string]string{"detail": "method not allowed"})
		return
	}
	base, err := url.Parse(strings.TrimRight(p.URL, "/") + "/" + suffix)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil {
		writeJSON(w, 503, map[string]string{"detail": "invalid story engine configuration"})
		return
	}
	base.RawQuery = r.URL.RawQuery
	body, err := io.ReadAll(io.LimitReader(r.Body, (1<<16)+1))
	if err != nil || len(body) > 1<<16 {
		writeJSON(w, 400, map[string]string{"detail": "request is too large"})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, base.String(), bytes.NewReader(body))
	if err != nil {
		writeJSON(w, 502, map[string]string{"detail": "story engine request failed"})
		return
	}
	if p.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Token)
	}
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"detail": "story engine is unavailable"})
		return
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil || len(data) > 8<<20 {
		writeJSON(w, 502, map[string]string{"detail": "story engine response is unavailable or too large"})
		return
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		writeJSON(w, 502, map[string]string{"detail": "story engine redirects are unsupported"})
		return
	}
	// The engine answers errors as {"error": "..."}; the panel reads "detail" like for every other API.
	if res.StatusCode >= 400 && bytes.Contains(data, []byte(`"error"`)) {
		data = bytes.Replace(data, []byte(`"error"`), []byte(`"detail"`), 1)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.StatusCode)
	_, _ = w.Write(data)
}
