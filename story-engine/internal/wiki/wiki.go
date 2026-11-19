// Package wiki reads Wikipedia: the article text that facts are taken from, the pictures the
// article itself uses, and category members for topic discovery.
package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	Lang      string // "ru", "en"
	HTTP      *http.Client
	UserAgent string
	// BaseURL overrides https://<lang>.wikipedia.org/w/api.php (tests).
	BaseURL string
}

func New(lang string) *Client {
	if lang == "" {
		lang = "ru"
	}
	return &Client{Lang: lang, HTTP: &http.Client{Timeout: 45 * time.Second}, UserAgent: "terex-story-farm/0.1 (educational video project)"}
}

// ErrNotFound means the title is not an article: missing, or a disambiguation page.
var ErrNotFound = errors.New("wikipedia: article not found")

type Article struct {
	Title   string
	URL     string
	Extract string // plain text of the whole article
	Images  []string
}

func (c *Client) api() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return fmt.Sprintf("https://%s.wikipedia.org/w/api.php", c.Lang)
}

func (c *Client) get(ctx context.Context, q url.Values, out any) error {
	q.Set("format", "json")
	q.Set("formatversion", "2")
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 3 * time.Second):
			}
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.api()+"?"+q.Encode(), nil)
		req.Header.Set("User-Agent", c.UserAgent)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			last = fmt.Errorf("wikipedia: %s", resp.Status)
			continue
		}
		return json.Unmarshal(body, out)
	}
	return last
}

// Fetch returns the full article text and the files the article uses.
func (c *Client) Fetch(ctx context.Context, title string) (Article, error) {
	var r struct {
		Query struct {
			Pages []struct {
				Title     string            `json:"title"`
				Missing   bool              `json:"missing"`
				PageProps map[string]string `json:"pageprops"`
				Extract   string            `json:"extract"`
				FullURL   string            `json:"fullurl"`
				Images    []struct {
					Title string `json:"title"`
				} `json:"images"`
			} `json:"pages"`
		} `json:"query"`
	}
	err := c.get(ctx, url.Values{
		"action": {"query"}, "prop": {"extracts|info|images|pageprops"}, "ppprop": {"disambiguation"}, "explaintext": {"1"}, "exsectionformat": {"plain"},
		"inprop": {"url"}, "imlimit": {"max"}, "titles": {title}, "redirects": {"1"},
	}, &r)
	if err != nil {
		return Article{}, err
	}
	if len(r.Query.Pages) == 0 || r.Query.Pages[0].Missing || strings.TrimSpace(r.Query.Pages[0].Extract) == "" {
		return Article{}, fmt.Errorf("%w: %q", ErrNotFound, title)
	}
	p := r.Query.Pages[0]
	if _, dis := p.PageProps["disambiguation"]; dis {
		return Article{}, fmt.Errorf("%w: %q is a disambiguation page", ErrNotFound, p.Title)
	}
	a := Article{Title: p.Title, URL: p.FullURL, Extract: p.Extract}
	for _, im := range p.Images {
		// The namespace comes localised ("Файл:"); Commons wants "File:".
		if i := strings.Index(im.Title, ":"); i >= 0 {
			im.Title = "File:" + im.Title[i+1:]
		}
		l := strings.ToLower(im.Title)
		if strings.HasSuffix(l, ".svg") || strings.HasSuffix(l, ".ogg") || strings.HasSuffix(l, ".webm") || strings.HasSuffix(l, ".tif") {
			continue
		}
		a.Images = append(a.Images, im.Title)
	}
	return a, nil
}

// Search returns article titles for a free-form query, best match first.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]string, error) {
	var r struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	if err := c.get(ctx, url.Values{
		"action": {"query"}, "list": {"search"}, "srsearch": {query}, "srnamespace": {"0"}, "srlimit": {fmt.Sprint(limit)},
	}, &r); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.Query.Search))
	for _, s := range r.Query.Search {
		out = append(out, s.Title)
	}
	return out, nil
}

// Resolve keeps the titles that are real articles (redirects followed, missing pages and
// disambiguation pages dropped) and returns their canonical titles in the input order.
func (c *Client) Resolve(ctx context.Context, titles []string) ([]string, error) {
	if len(titles) == 0 {
		return nil, nil
	}
	if len(titles) > 50 {
		titles = titles[:50]
	}
	var r struct {
		Query struct {
			Normalized []struct{ From, To string } `json:"normalized"`
			Redirects  []struct{ From, To string } `json:"redirects"`
			Pages      []struct {
				Title     string            `json:"title"`
				Missing   bool              `json:"missing"`
				Invalid   bool              `json:"invalid"`
				PageProps map[string]string `json:"pageprops"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := c.get(ctx, url.Values{
		"action": {"query"}, "prop": {"pageprops"}, "ppprop": {"disambiguation"}, "redirects": {"1"},
		"titles": {strings.Join(titles, "|")},
	}, &r); err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for _, p := range r.Query.Pages {
		if _, dis := p.PageProps["disambiguation"]; !p.Missing && !p.Invalid && !dis {
			ok[p.Title] = true
		}
	}
	follow := func(t string) string {
		for _, n := range r.Query.Normalized {
			if n.From == t {
				t = n.To
			}
		}
		for _, n := range r.Query.Redirects {
			if n.From == t {
				t = n.To
			}
		}
		return t
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range titles {
		if t = follow(t); ok[t] && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, nil
}

// CategoryMembers lists article titles of a category (no sub-categories, no files).
func (c *Client) CategoryMembers(ctx context.Context, category string, limit int) ([]string, error) {
	prefix := map[string]string{"ru": "Категория:", "en": "Category:"}[c.Lang]
	if prefix == "" {
		prefix = "Category:"
	}
	if !strings.Contains(category, ":") {
		category = prefix + category
	}
	var r struct {
		Query struct {
			Members []struct {
				Title string `json:"title"`
			} `json:"categorymembers"`
		} `json:"query"`
	}
	if err := c.get(ctx, url.Values{
		"action": {"query"}, "list": {"categorymembers"}, "cmtitle": {category}, "cmtype": {"page"},
		"cmnamespace": {"0"}, "cmlimit": {fmt.Sprint(limit)},
	}, &r); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.Query.Members))
	for _, m := range r.Query.Members {
		out = append(out, m.Title)
	}
	return out, nil
}
