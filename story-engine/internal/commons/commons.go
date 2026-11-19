// Package commons finds freely licensed images on Wikimedia Commons and downloads them
// together with the attribution their licenses demand.
package commons

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"terex/story-engine/internal/cache"
)

const api = "https://commons.wikimedia.org/w/api.php"

type Client struct {
	HTTP     *http.Client
	CacheDir string
	// UserAgent must identify the project (Wikimedia policy) but carry no personal details.
	UserAgent string
	// ThumbWidth is the raster width requested from Commons. Use one of its standard steps (960,
	// 1280, 1920, 3840): other widths are rendered on demand and answered with 429 Too Many Requests.
	ThumbWidth int
}

func New(cacheDir string) *Client {
	return &Client{
		HTTP:       &http.Client{Timeout: 60 * time.Second},
		CacheDir:   cacheDir,
		UserAgent:  "terex-story-farm/0.1 (educational video project)",
		ThumbWidth: 1280,
	}
}

type Image struct {
	Title   string `json:"title"`    // "File:Name.jpg"
	URL     string `json:"url"`      // raster thumbnail
	PageURL string `json:"page_url"` // Commons description page
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	License string `json:"license"`
	Author  string `json:"author"`
	Credit  string `json:"credit"`
	Index   int    `json:"-"`
	Path    string `json:"-"` // local file after Download; never persisted, re-derived from the cache
}

// Attribution is the line to put in the video description.
func (i Image) Attribution() string {
	parts := []string{strings.TrimPrefix(i.Title, "File:")}
	if i.Author != "" {
		parts = append(parts, i.Author)
	}
	parts = append(parts, i.License, i.PageURL)
	return strings.Join(parts, " — ")
}

var tags = regexp.MustCompile(`<[^>]*>`)

func clean(s string) string {
	s = tags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

// Allowed reports whether a license permits reuse in a free educational video with credit.
func Allowed(license string) bool {
	l := strings.ToLower(strings.TrimSpace(license))
	if l == "" {
		return false
	}
	for _, bad := range []string{"-nc", " nc", "-nd", " nd", "fair use", "non-commercial", "noncommercial", "copyrighted", "gfdl-1"} {
		if strings.Contains(l, bad) {
			return false
		}
	}
	for _, good := range []string{"public domain", "pd", "cc0", "cc by", "cc-by", "attribution", "no restrictions", "free art"} {
		if strings.HasPrefix(l, good) {
			return true
		}
	}
	return false
}

type apiResp struct {
	Query struct {
		Pages map[string]struct {
			Title     string `json:"title"`
			Index     int    `json:"index"`
			ImageInfo []struct {
				ThumbURL    string `json:"thumburl"`
				URL         string `json:"url"`
				Width       int    `json:"width"`
				Height      int    `json:"height"`
				Mime        string `json:"mime"`
				DescURL     string `json:"descriptionurl"`
				ExtMetadata map[string]struct {
					Value string `json:"value"`
				} `json:"extmetadata"`
			} `json:"imageinfo"`
		} `json:"pages"`
	} `json:"query"`
}

// pace keeps requests to Commons at roughly one per second, as the API etiquette asks.
func (c *Client) pace(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(1200 * time.Millisecond):
		return nil
	}
}

func backoff(resp *http.Response, attempt int) time.Duration {
	if resp != nil {
		if v := resp.Header.Get("Retry-After"); v != "" {
			var sec int
			if _, err := fmt.Sscan(v, &sec); err == nil && sec > 0 && sec < 120 {
				return time.Duration(sec) * time.Second
			}
		}
	}
	return time.Duration(attempt) * 8 * time.Second
}

func (c *Client) get(ctx context.Context, q url.Values) (*apiResp, error) {
	q.Set("format", "json")
	q.Set("prop", "imageinfo")
	q.Set("iiprop", "url|size|mime|extmetadata")
	q.Set("iiurlwidth", fmt.Sprint(c.ThumbWidth))
	q.Set("iiextmetadatafilter", "LicenseShortName|Artist|Credit")
	var last error
	wait := time.Duration(0)
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		if err := c.pace(ctx); err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, api+"?"+q.Encode(), nil)
		req.Header.Set("User-Agent", c.UserAgent)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			last = fmt.Errorf("commons: %s", resp.Status)
			wait = backoff(resp, attempt+1)
			continue
		}
		var out apiResp
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, err
		}
		return &out, nil
	}
	return nil, last
}

func toImages(r *apiResp) []Image {
	var out []Image
	for _, p := range r.Query.Pages {
		if len(p.ImageInfo) == 0 {
			continue
		}
		ii := p.ImageInfo[0]
		if !strings.HasPrefix(ii.Mime, "image/") || ii.Mime == "image/gif" || ii.Mime == "image/tiff" {
			continue
		}
		u := ii.ThumbURL
		if u == "" {
			u = ii.URL
		}
		img := Image{
			Title: p.Title, URL: u, PageURL: ii.DescURL, Width: ii.Width, Height: ii.Height, Index: p.Index,
			License: clean(ii.ExtMetadata["LicenseShortName"].Value),
			Author:  clean(ii.ExtMetadata["Artist"].Value),
			Credit:  clean(ii.ExtMetadata["Credit"].Value),
		}
		out = append(out, img)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Index < out[b].Index })
	return out
}

// Search returns usable candidates for query, best match first. minWidth drops tiny originals.
func (c *Client) Search(ctx context.Context, query string, minWidth int) ([]Image, error) {
	r, err := c.get(ctx, url.Values{
		"action": {"query"}, "generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"25"},
		"gsrsearch": {query + " filetype:bitmap"},
	})
	if err != nil {
		return nil, err
	}
	var out []Image
	for _, img := range toImages(r) {
		if img.Width < minWidth || !Allowed(img.License) {
			continue
		}
		if ratio := float64(img.Width) / float64(max(img.Height, 1)); ratio > 3.2 || ratio < 0.3 {
			continue
		}
		out = append(out, img)
	}
	return out, nil
}

// Category lists usable files of a Commons category. Curated categories give far better
// pictures than free-text search.
func (c *Client) Category(ctx context.Context, name string, minWidth int) ([]Image, error) {
	if !strings.HasPrefix(name, "Category:") {
		name = "Category:" + name
	}
	r, err := c.get(ctx, url.Values{
		"action": {"query"}, "generator": {"categorymembers"}, "gcmtitle": {name}, "gcmtype": {"file"}, "gcmlimit": {"60"},
	})
	if err != nil {
		return nil, err
	}
	var out []Image
	for _, img := range toImages(r) {
		if img.Width >= minWidth && Allowed(img.License) {
			out = append(out, img)
		}
	}
	return out, nil
}

// ByTitles fetches many pinned files in one request (Commons allows 50), skipping files whose
// license is not allowed or that are too small. Order of the input is kept.
func (c *Client) ByTitles(ctx context.Context, titles []string, minWidth int) ([]Image, error) {
	byTitle := map[string]Image{}
	for start := 0; start < len(titles); start += 40 {
		end := min(start+40, len(titles))
		r, err := c.get(ctx, url.Values{"action": {"query"}, "titles": {strings.Join(titles[start:end], "|")}})
		if err != nil {
			return nil, err
		}
		for _, img := range toImages(r) {
			if img.Width >= minWidth && Allowed(img.License) {
				byTitle[img.Title] = img
			}
		}
	}
	var out []Image
	for _, t := range titles {
		if img, ok := byTitle[strings.ReplaceAll(t, "_", " ")]; ok {
			out = append(out, img)
		}
	}
	return out, nil
}

var thumbWidth = regexp.MustCompile(`/\d+px-`)

// SmallURL is a cheap-to-look-at version of the picture for vision checks (about 330 px wide).
func (i Image) SmallURL() string {
	if strings.Contains(i.URL, "/thumb/") {
		return thumbWidth.ReplaceAllString(i.URL, "/330px-")
	}
	return i.URL
}

// ByTitle fetches one pinned file.
func (c *Client) ByTitle(ctx context.Context, title string) (Image, error) {
	if !strings.HasPrefix(title, "File:") {
		title = "File:" + title
	}
	r, err := c.get(ctx, url.Values{"action": {"query"}, "titles": {title}})
	if err != nil {
		return Image{}, err
	}
	imgs := toImages(r)
	if len(imgs) == 0 {
		return Image{}, fmt.Errorf("commons: %s not found", title)
	}
	if !Allowed(imgs[0].License) {
		return Image{}, fmt.Errorf("commons: %s has license %q which is not allowed", title, imgs[0].License)
	}
	return imgs[0], nil
}

// Download stores the image in the cache (by URL hash) and fills Path.
func (c *Client) Download(ctx context.Context, img Image) (Image, error) {
	if err := os.MkdirAll(c.CacheDir, 0o755); err != nil {
		return img, err
	}
	sum := sha256.Sum256([]byte(img.URL))
	ext := strings.ToLower(filepath.Ext(strings.Split(img.URL, "?")[0]))
	if ext == "" || len(ext) > 5 {
		ext = ".jpg"
	}
	path := filepath.Join(c.CacheDir, hex.EncodeToString(sum[:8])+ext)
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		cache.Touch(path)
		img.Path = path
		return img, nil
	}
	var last error
	wait := time.Duration(0)
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return img, ctx.Err()
			case <-time.After(wait):
			}
		}
		if err := c.pace(ctx); err != nil {
			return img, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, img.URL, nil)
		req.Header.Set("User-Agent", c.UserAgent)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			wait = backoff(resp, attempt+1)
			resp.Body.Close()
			last = fmt.Errorf("download %s: %s", img.Title, resp.Status)
			continue
		}
		tmp := path + ".part"
		f, err := os.Create(tmp)
		if err != nil {
			resp.Body.Close()
			return img, err
		}
		_, err = io.Copy(f, io.LimitReader(resp.Body, 40<<20))
		resp.Body.Close()
		f.Close()
		if err != nil {
			last = err
			continue
		}
		if err := os.Rename(tmp, path); err != nil {
			return img, err
		}
		img.Path = path
		return img, nil
	}
	return img, last
}
