package discovery

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/temoto/robotstxt"
	"golang.org/x/net/html"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/feed"
)

const catalogAgent = "TerexCatalog"
const catalogBytes = 2 << 20

type CatalogSource struct {
	URL                string `json:"url"`
	Format             string `json:"format"`
	Language           string `json:"language"`
	MaxPages           int    `json:"max_pages"`
	PlacementAuthority bool   `json:"placement_authority"`
}

type CatalogSnapshot struct {
	Entries     []domain.CatalogEntry
	Permissions []domain.CatalogPermission
}

type catalogRow struct {
	Ref         string `json:"ref"`
	Telegram    string `json:"telegram"`
	Title       string `json:"title"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Language    string `json:"language"`
	Kind        string `json:"kind"`
	TelegramID  int64  `json:"telegram_id"`
	Members     int64  `json:"members"`
}

type catalogGrant struct {
	Ref         string    `json:"ref"`
	TelegramID  int64     `json:"telegram_id"`
	ChannelID   int64     `json:"channel_id"`
	RulesURL    string    `json:"rules_url"`
	AllowText   bool      `json:"allow_automated_text"`
	AllowPhoto  bool      `json:"allow_automated_photo"`
	RepeatHours int       `json:"repeat_hours"`
	TopicID     int       `json:"topic_id"`
	ValidFrom   time.Time `json:"valid_from"`
	ExpiresAt   time.Time `json:"expires_at"`
}

var catalogUsername = regexp.MustCompile(`(?i)^[a-z][a-z0-9_]{3,31}$`)
var catalogLink = regexp.MustCompile(`(?i)https://(?:t|telegram)\.me/[a-z][a-z0-9_]{3,31}\b`)

func ParseCatalogSources(raw string) ([]CatalogSource, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var sources []CatalogSource
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sources); err != nil {
		return nil, errors.New("expected a JSON array of catalog sources")
	}
	if err := dec.Decode(new(any)); err != io.EOF || len(sources) > 20 {
		return nil, errors.New("expected one array of at most 20 catalog sources")
	}
	seen := map[string]bool{}
	for i := range sources {
		src := &sources[i]
		u, err := sourceURL(src.URL)
		if err != nil || seen[src.URL] {
			return nil, fmt.Errorf("catalog source %d requires a unique external HTTPS URL", i+1)
		}
		seen[src.URL] = true
		if src.Language != "" && len(src.Language) != 2 && len(src.Language) != 3 {
			return nil, fmt.Errorf("catalog source %d has an invalid language", i+1)
		}
		src.Language = strings.ToLower(src.Language)
		switch src.Format {
		case "json", "csv", "rss", "markdown":
			if src.MaxPages != 0 || src.PlacementAuthority && src.Format != "json" {
				return nil, fmt.Errorf("catalog source %d has incompatible settings", i+1)
			}
		case "html":
			if src.PlacementAuthority || src.MaxPages < 0 || src.MaxPages > 8 {
				return nil, fmt.Errorf("catalog source %d: HTML accepts at most 8 pages and cannot grant placement permission", i+1)
			}
			if src.MaxPages == 0 {
				src.MaxPages = 1
			}
			if u.RawQuery != "" {
				return nil, fmt.Errorf("catalog source %d: HTML root must not contain a query", i+1)
			}
		default:
			return nil, fmt.Errorf("catalog source %d has an unsupported format", i+1)
		}
	}
	return sources, nil
}

func sourceURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return nil, errors.New("expected an absolute HTTPS URL")
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	for _, host := range []string{"t.me", "telegram.me", "telegram.dog", "telegram.org", "telegra.ph"} {
		if h == host || strings.HasSuffix(h, "."+host) {
			return nil, errors.New("use a catalog hosted outside Telegram")
		}
	}
	return u, nil
}

func telegramRef(value string) string {
	s := strings.TrimSpace(value)
	if u, err := url.Parse(s); err == nil && u.IsAbs() &&
		(u.Scheme == "https" || u.Scheme == "http") && u.User == nil && u.Port() == "" {
		if h := strings.ToLower(u.Hostname()); h != "t.me" && h != "telegram.me" {
			return ""
		}
		s = strings.Trim(u.Path, "/")
	} else if strings.HasPrefix(s, "@") {
		s = s[1:]
	} else {
		return ""
	}
	s = strings.ToLower(s)
	if !catalogUsername.MatchString(s) {
		return ""
	}
	switch s {
	case "share", "joinchat", "addstickers", "proxy", "login", "socks", "iv", "start":
		return ""
	default:
		return "@" + s
	}
}

// FetchCatalog loads a catalog configured by an operator. The caller supplies a
// public-only client; redirects cannot expand the configured crawl.
func FetchCatalog(ctx context.Context, client *http.Client, source CatalogSource) (CatalogSnapshot, error) {
	u, err := sourceURL(source.URL)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if source.Format == "html" {
		return crawlHTML(ctx, &c, u, source)
	}
	body, err := catalogGet(ctx, &c, u)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	rows, grants, err := parseCatalog(body, source.Format)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	return makeSnapshot(rows, grants, source, source.URL), nil
}

type catalogHTTPError int

func (e catalogHTTPError) Error() string { return fmt.Sprintf("catalog returned HTTP %d", int(e)) }

func catalogGet(ctx context.Context, client *http.Client, u *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid catalog URL")
	}
	req.Header.Set("User-Agent", catalogAgent+"/1.0")
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("catalog fetch failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, catalogHTTPError(res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, catalogBytes+1))
	if err != nil || len(body) > catalogBytes {
		return nil, errors.New("catalog response unreadable or larger than 2 MiB")
	}
	return body, nil
}

func parseCatalog(data []byte, format string) ([]catalogRow, []catalogGrant, error) {
	switch format {
	case "json":
		if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
			var rows []catalogRow
			err := json.Unmarshal(data, &rows)
			return rows, nil, err
		}
		var doc struct {
			Entries     *[]catalogRow     `json:"entries"`
			Permissions []json.RawMessage `json:"permissions"`
		}
		if err := json.Unmarshal(data, &doc); err != nil || doc.Entries == nil {
			return nil, nil, errors.New("expected a JSON catalog with an entries array")
		}
		var grants []catalogGrant
		for _, raw := range doc.Permissions {
			var g catalogGrant
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&g); err != nil {
				return nil, nil, errors.New("invalid or unsupported catalog permission")
			}
			grants = append(grants, g)
		}
		return *doc.Entries, grants, nil
	case "csv":
		return parseCatalogCSV(data)
	case "rss":
		f, err := feed.Parse(data)
		if err != nil {
			return nil, nil, err
		}
		var rows []catalogRow
		for _, item := range f.Items {
			if ref := telegramRef(item.Link); ref != "" {
				rows = append(rows, catalogRow{Ref: ref, Title: item.Title, Description: item.Summary})
			}
			for _, link := range catalogLink.FindAllString(item.Summary, -1) {
				rows = append(rows, catalogRow{Ref: link, Title: item.Title, Description: item.Summary})
			}
		}
		return rows, nil, nil
	case "markdown":
		var rows []catalogRow
		for line := range strings.SplitSeq(string(data), "\n") {
			for _, link := range catalogLink.FindAllString(line, -1) {
				rows = append(rows, catalogRow{Ref: link, Title: line})
			}
		}
		return rows, nil, nil
	}
	return nil, nil, errors.New("unsupported catalog format")
}

func parseCatalogCSV(data []byte) ([]catalogRow, []catalogGrant, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	header, err := reader.Read()
	if err != nil {
		return nil, nil, err
	}
	columns := map[string]int{}
	for i, field := range header {
		columns[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(field, "\ufeff")))] = i
	}
	if _, ok := columns["ref"]; !ok {
		return nil, nil, errors.New("CSV catalog needs a ref column")
	}
	var rows []catalogRow
	for {
		record, err := reader.Read()
		if err == io.EOF {
			return rows, nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		value := func(name string) string {
			if col, ok := columns[name]; ok {
				return record[col]
			}
			return ""
		}
		members, _ := strconv.ParseInt(value("members"), 10, 64)
		id, _ := strconv.ParseInt(value("telegram_id"), 10, 64)
		rows = append(rows, catalogRow{
			Ref: value("ref"), Title: value("title"), Kind: value("kind"), Members: members,
			Description: value("description"), Language: value("language"), TelegramID: id,
		})
	}
}

func makeSnapshot(rows []catalogRow, grants []catalogGrant, source CatalogSource, page string) CatalogSnapshot {
	var out CatalogSnapshot
	byRef := map[string]domain.CatalogEntry{}
	for _, row := range rows {
		ref := telegramRef(row.Ref)
		if ref == "" {
			ref = telegramRef(row.Telegram)
		}
		if ref == "" {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(row.Kind))
		switch kind {
		case "group", "supergroup":
			kind = "group"
		case "channel", "bot", "user":
			continue
		default:
			kind = ""
		}
		title := row.Title
		if title == "" {
			title = row.Name
		}
		lang := strings.ToLower(strings.TrimSpace(row.Language))
		if lang == "" {
			lang = source.Language
		}
		entry := domain.CatalogEntry{
			Ref: ref, Title: catalogText(title, 160), Description: catalogText(row.Description, 500),
			Language: catalogText(lang, 3), Kind: kind, SourceURL: page,
			TelegramID: max(0, row.TelegramID), Members: max(0, row.Members),
		}
		prev, seen := byRef[ref]
		if seen && (prev.TelegramID > 0 && prev.TelegramID != entry.TelegramID || prev.Members >= entry.Members) {
			continue
		}
		byRef[ref] = entry
	}
	for _, entry := range byRef {
		out.Entries = append(out.Entries, entry)
	}
	if !source.PlacementAuthority || source.Format != "json" {
		return out
	}
	for _, g := range grants {
		ref := telegramRef(g.Ref)
		entry := byRef[ref]
		origin, _ := url.Parse(source.URL)
		u, err := url.Parse(g.RulesURL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Host != origin.Host ||
			g.TelegramID <= 0 || g.ChannelID <= 0 || entry.TelegramID != g.TelegramID ||
			entry.Kind != "group" || entry.Members < 100 || !g.AllowText ||
			g.RepeatHours < 0 || g.RepeatHours > 8760 || g.TopicID < 0 || g.TopicID > 2147483647 || g.ValidFrom.IsZero() || !g.ExpiresAt.After(g.ValidFrom) {
			continue
		}
		out.Permissions = append(out.Permissions, domain.CatalogPermission{
			Ref: ref, TelegramID: g.TelegramID, ChannelID: g.ChannelID, RulesURL: u.String(),
			AllowText: g.AllowText, AllowPhoto: g.AllowPhoto, RepeatHours: g.RepeatHours, TopicID: g.TopicID,
			ValidFrom: g.ValidFrom, ExpiresAt: g.ExpiresAt,
		})
	}
	return out
}

func catalogText(s string, maxRunes int) string {
	text := []rune(strings.Join(strings.Fields(s), " "))
	return string(text[:min(len(text), maxRunes)])
}

func crawlHTML(ctx context.Context, client *http.Client, root *url.URL, source CatalogSource) (CatalogSnapshot, error) {
	robotsURL := *root
	robotsURL.Path, robotsURL.RawPath = "/robots.txt", ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL.String(), nil)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	req.Header.Set("User-Agent", catalogAgent+"/1.0")
	res, err := client.Do(req)
	if err != nil {
		return CatalogSnapshot{}, errors.New("robots.txt unavailable")
	}
	defer res.Body.Close()
	// A missing file permits access. Other errors and ambiguous redirects do not.
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound {
		return CatalogSnapshot{}, fmt.Errorf("robots.txt returned HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 512<<10))
	if err != nil {
		return CatalogSnapshot{}, errors.New("could not read robots.txt")
	}
	robots, err := robotstxt.FromStatusAndBytes(res.StatusCode, raw)
	if err != nil {
		return CatalogSnapshot{}, errors.New("invalid robots.txt")
	}
	policy := robots.FindGroup(catalogAgent)

	pages := []*url.URL{root}
	visited := map[string]bool{root.String(): true}
	entries := map[string]domain.CatalogEntry{}
	var pathPrefix string
	if strings.HasSuffix(root.Path, "/") {
		pathPrefix = root.Path
	} else {
		pathPrefix = root.Path + "/"
	}
	for position := 0; position < len(pages); position++ {
		page := pages[position]
		if !policy.Test(page.EscapedPath()) {
			if position == 0 {
				return CatalogSnapshot{}, errors.New("catalog root disallowed by robots.txt")
			}
			continue
		}
		if position > 0 {
			wait := time.NewTimer(max(time.Second, policy.CrawlDelay))
			select {
			case <-ctx.Done():
				wait.Stop()
				return CatalogSnapshot{}, ctx.Err()
			case <-wait.C:
			}
		}
		body, err := catalogGet(ctx, client, page)
		if err != nil {
			return CatalogSnapshot{}, err
		}
		doc, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			return CatalogSnapshot{}, errors.New("invalid HTML catalog")
		}
		for node := range doc.Descendants() {
			if node.Type != html.ElementNode || node.Data != "a" {
				continue
			}
			attrs := map[string]string{}
			for _, attr := range node.Attr {
				attrs[attr.Key] = attr.Val
			}
			if ref := telegramRef(attrs["href"]); ref != "" {
				var title strings.Builder
				for child := range node.Descendants() {
					if child.Type == html.TextNode {
						title.WriteString(child.Data)
					}
				}
				members, _ := strconv.ParseInt(attrs["data-members"], 10, 64)
				part := makeSnapshot([]catalogRow{{Ref: ref, Title: title.String(), Description: attrs["title"], Kind: attrs["data-kind"], Members: members}}, nil, source, page.String())
				if len(part.Entries) == 1 {
					entry := part.Entries[0]
					if old, ok := entries[ref]; !ok || entry.Members > old.Members {
						entries[ref] = entry
					}
				}
				continue
			}
			if len(pages) >= source.MaxPages {
				continue
			}
			link, err := page.Parse(attrs["href"])
			if err != nil || link.Scheme != root.Scheme || link.Host != root.Host || link.User != nil || link.RawQuery != "" ||
				!(strings.HasPrefix(link.Path, pathPrefix) || root.Path == "") {
				continue
			}
			link.Fragment = ""
			key := link.String()
			if !visited[key] {
				pages = append(pages, link)
				visited[key] = true
			}
		}
	}
	out := CatalogSnapshot{}
	for _, entry := range entries {
		out.Entries = append(out.Entries, entry)
	}
	return out, nil
}
