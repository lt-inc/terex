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

// NewsProxy forwards the panel's /api/news/* calls to the internal news-collector with its
// own bearer token. Only the collector's known routes are reachable.
type NewsProxy struct {
	URL, Token string
	Client     *http.Client
}

var newsPath = regexp.MustCompile(`^(status|channel-stats|llm(/settings|/usage)?|articles|sources(/test|/\d{1,18}(/fetch)?)?|channels(/\d{1,18}(/(verify|test))?)?|flows(/\d{1,18}(/(generate|generate-site|stories))?)?|posts(/\d{1,18}(/(approve|reject|hold|preview|images))?)?|site/articles(/\d{1,18}(/(publish|reject))?)?|ads(/(templates(/\d{1,18})?|images(/\d{1,18})?|channels/\d{1,18}/news|recipients|preview|teasers|\d{1,18}(/(send|archive|restore|revoke))?))?|broadcast/(userbot(/(login|code|password|logout|slots|proxy|overview|participation))?|chats(/import|/\d{1,18})?|runs(/\d{1,18}(/(pause|resume|cancel|retry))?)?))$`)

var newsDiscoveryPath = regexp.MustCompile(`^broadcast/(runs/pause-all|campaigns/\d{1,18}|chats/(bulk|\d{1,18}/restore)|runs/\d{1,18}/(stop-repeat|include-new-chats|fixed-recipients)|search/\d{1,18}(/(run|findings|review|import))?)$`)

// Advert pictures are uploaded as base64 JSON (up to 5 MB of image) and served back as images.
var (
	newsImageUpload = "ads/images"
	newsImagePath   = regexp.MustCompile(`^ads/images/\d{1,18}$`)
	newsImageTypes  = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}
)

const (
	newsBodyLimit  = 1 << 20
	newsImageLimit = 8 << 20
)

func (p *NewsProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p == nil || p.URL == "" || p.Token == "" {
		writeJSON(w, 503, map[string]string{"detail": "news collector is not configured"})
		return
	}
	suffix := strings.TrimPrefix(r.URL.Path, "/api/news/")
	if !newsPath.MatchString(suffix) && !newsDiscoveryPath.MatchString(suffix) {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
	default:
		writeJSON(w, 405, map[string]string{"detail": "method not allowed"})
		return
	}
	base, err := url.Parse(strings.TrimRight(p.URL, "/") + "/api/" + suffix)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil {
		writeJSON(w, 503, map[string]string{"detail": "invalid news collector configuration"})
		return
	}
	base.RawQuery = r.URL.RawQuery
	bodyLimit := newsBodyLimit
	if suffix == newsImageUpload {
		bodyLimit = newsImageLimit
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(bodyLimit)+1))
	if err != nil || len(body) > bodyLimit {
		writeJSON(w, 400, map[string]string{"detail": "request is too large"})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, base.String(), bytes.NewReader(body))
	if err != nil {
		writeJSON(w, 502, map[string]string{"detail": "news collector request failed"})
		return
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Content-Type", "application/json")
	client := p.Client
	if client == nil {
		// generation can take minutes (reasoning models), so the deadline is generous
		client = &http.Client{Timeout: 6 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"detail": "news collector is unavailable"})
		return
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil || len(data) > 8<<20 {
		writeJSON(w, 502, map[string]string{"detail": "news collector response is unavailable or too large"})
		return
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		writeJSON(w, 502, map[string]string{"detail": "news collector redirects are unsupported"})
		return
	}
	if ct := res.Header.Get("Content-Type"); res.StatusCode == 200 && newsImagePath.MatchString(suffix) && newsImageTypes[ct] {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(200)
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.StatusCode)
	_, _ = w.Write(data)
}
