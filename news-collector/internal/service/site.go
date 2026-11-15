package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/metrics"
	"terex/news-collector/internal/repository/llm"
)

// Public site: long-form articles written from the same stories as the Telegram posts.
// The site has its own prompt, daily limit, minimum of outlets and review queue, and a page
// grows with its story instead of a new page appearing for every follow-up.

const (
	siteArticlesPerStory = 8              // articles from the story sent to the model
	siteUpdateWindow     = 72 * time.Hour // a page is rewritten with new outlets only while it is fresh
	siteMaxRevisions     = 5
	siteContinuation     = 7 * 24 * time.Hour // a new story this close to a page continues it
)

// SiteConfig enables search engine notification (IndexNow) for published pages.
type SiteConfig struct {
	BaseURL     string // https://example.com, no trailing slash
	IndexNowKey string
	HTTP        *http.Client
}

// WithSite configures the public site. Without it articles are still generated and served.
func (s *Service) WithSite(c SiteConfig) *Service {
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	s.site = c
	return s
}

type siteDraftOut struct {
	Skip        bool     `json:"skip"`
	Reason      string   `json:"reason"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Body        string   `json:"body"`
	Tags        []string `json:"tags"`
	ImageQuery  string   `json:"image_query"`
}

// siteDue reports whether the flow may create another page today.
func (s *Service) siteDue(ctx context.Context, f domain.Flow) (bool, error) {
	loc, err := time.LoadLocation(f.Timezone)
	if err != nil {
		loc = time.UTC
	}
	local := s.now().In(loc)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	n, err := s.store.CountSiteArticles(ctx, f.ID, dayStart)
	return err == nil && n < f.SitePerDay, err
}

// siteStep does at most one model call for the flow: refresh a growing page, else write a new one.
func (s *Service) siteStep(ctx context.Context, f domain.Flow, force bool) (*domain.SiteArticle, error) {
	if !f.SiteEnabled || f.SiteSection == "" {
		if force {
			return nil, invalid("enable the site for this flow and choose a section first")
		}
		return nil, nil
	}
	if !s.llm.Ready() {
		return nil, llm.ErrNotConfigured
	}
	recent, err := s.store.RecentSiteArticles(ctx, f.ID, s.now().Add(-siteContinuation))
	if err != nil {
		return nil, err
	}
	candidates, err := s.store.SiteCandidates(ctx, f.ID, s.now().Add(-time.Duration(f.WindowHours)*time.Hour), f.SiteMinSources)
	if err != nil {
		return nil, err
	}
	for i := range candidates {
		candidates[i].Score = score(candidates[i], s.now())
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Score > candidates[j].Score })

	// Stories that continue an existing page are attached to it; the page is rewritten when it
	// gained at least two new outlets while it is still fresh.
	var fresh []domain.Cluster
	for _, c := range candidates {
		page := closestPage(c, recent, s.cfg.CoveredThreshold)
		if page == nil {
			fresh = append(fresh, c)
			continue
		}
		if err = s.store.AttachSiteClusters(ctx, page.ID, []int64{c.ID}); err != nil {
			return nil, err
		}
		page.ClusterIDs = append(page.ClusterIDs, c.ID)
	}
	for i := range recent {
		p := &recent[i]
		if p.Revision >= siteMaxRevisions || s.now().Sub(p.CreatedAt) > siteUpdateWindow {
			continue
		}
		n, err := s.store.SiteSourceCount(ctx, p.ClusterIDs)
		if err != nil {
			return nil, err
		}
		if n >= p.SourceCount+2 {
			return s.reviseSitePage(ctx, f, *p, n)
		}
	}

	if !force {
		ok, err := s.siteDue(ctx, f)
		if err != nil || !ok {
			return nil, err
		}
	}
	tried := 0
	for _, c := range fresh {
		if tried++; tried > 3 {
			break
		}
		a, err := s.writeSitePage(ctx, f, c)
		if errors.Is(err, errNothing) {
			metrics.StoriesSkipped.WithLabelValues(flowLabel(f.ID), "site_model_skip").Inc()
			// Remember the verdict so the story is not sent to the model again.
			_, _ = s.store.CreateSiteArticle(ctx, domain.SiteArticle{FlowID: f.ID, ClusterIDs: []int64{c.ID}, Slug: fmt.Sprintf("skipped-%d", c.ID),
				Section: f.SiteSection, Lang: f.Language, Title: c.Title, Body: "", Status: domain.SiteRejected, Tags: []string{}, Sources: []domain.Link{}})
			continue
		}
		return a, err
	}
	if force {
		return nil, fmt.Errorf("%w: no story with at least %d outlets is waiting for a site article", domain.ErrConflict, f.SiteMinSources)
	}
	return nil, nil
}

func closestPage(c domain.Cluster, pages []domain.SiteArticle, threshold float64) *domain.SiteArticle {
	var best *domain.SiteArticle
	bestSim := threshold
	for i := range pages {
		if len(pages[i].Centroid) == 0 {
			continue
		}
		if sim := cosine(c.Centroid, pages[i].Centroid); sim >= bestSim {
			best, bestSim = &pages[i], sim
		}
	}
	return best
}

func (s *Service) writeSitePage(ctx context.Context, f domain.Flow, c domain.Cluster) (*domain.SiteArticle, error) {
	arts, err := s.store.SiteClusterArticles(ctx, []int64{c.ID}, siteArticlesPerStory)
	if err != nil {
		return nil, err
	}
	if len(arts) == 0 {
		return nil, errNothing
	}
	out, err := s.askSite(ctx, f, arts, nil)
	if err != nil {
		return nil, err
	}
	a := domain.SiteArticle{
		FlowID: f.ID, ClusterIDs: []int64{c.ID}, Slug: slugify(out.Title), Section: f.SiteSection, Lang: f.Language,
		Title: out.Title, Description: out.Description, Body: out.Body, Tags: out.Tags, Sources: siteSources(arts),
		Status: domain.SiteDraft, SourceCount: c.Sources, Centroid: c.Centroid,
	}
	if f.SiteApproveMode == domain.ApproveAuto {
		a.Status = domain.SitePublished
	}
	if f.ImageMode != domain.ImageNone && f.ImageMode != "" {
		s.attachSiteImage(ctx, f, &a, out.ImageQuery)
	}
	id, err := s.store.CreateSiteArticle(ctx, a)
	if err != nil {
		return nil, err
	}
	metrics.SiteArticles.WithLabelValues(flowLabel(f.ID), "created").Inc()
	s.log.Info("site article drafted", "flow", f.ID, "article", id, "cluster", c.ID, "status", a.Status)
	created, err := s.store.SiteArticle(ctx, id)
	if err == nil && created.Status == domain.SitePublished {
		s.notifySearch(created)
	}
	return &created, err
}

func (s *Service) reviseSitePage(ctx context.Context, f domain.Flow, p domain.SiteArticle, outlets int) (*domain.SiteArticle, error) {
	arts, err := s.store.SiteClusterArticles(ctx, p.ClusterIDs, siteArticlesPerStory)
	if err != nil || len(arts) == 0 {
		return nil, err
	}
	out, err := s.askSite(ctx, f, arts, &p)
	if errors.Is(err, errNothing) {
		// Keep the current text; record the outlets so the page is not retried every tick.
		p.SourceCount = outlets
		return nil, s.store.ReviseSiteArticle(ctx, p)
	}
	if err != nil {
		return nil, err
	}
	// The URL stays: the slug is never regenerated after the first version.
	p.Title, p.Description, p.Body, p.Tags = out.Title, out.Description, out.Body, out.Tags
	p.Sources, p.SourceCount = siteSources(arts), outlets
	if err = s.store.ReviseSiteArticle(ctx, p); err != nil {
		return nil, err
	}
	metrics.SiteArticles.WithLabelValues(flowLabel(f.ID), "revised").Inc()
	s.log.Info("site article revised", "flow", f.ID, "article", p.ID, "outlets", outlets)
	updated, err := s.store.SiteArticle(ctx, p.ID)
	if err == nil && updated.Status == domain.SitePublished {
		s.notifySearch(updated)
	}
	return &updated, err
}

func (s *Service) askSite(ctx context.Context, f domain.Flow, arts []domain.Article, previous *domain.SiteArticle) (siteDraftOut, error) {
	var out siteDraftOut
	if err := s.llm.JSON(ctx, f.Model, buildSitePrompt(f, arts, previous), &out); err != nil {
		return out, err
	}
	out.Title = truncateRunes(cleanTitle(out.Title), 110)
	out.Description = truncateRunes(strings.Join(strings.Fields(cleanTitle(out.Description)), " "), 170)
	out.Body = cleanSiteBody(out.Body)
	if out.Skip || out.Title == "" || len([]rune(out.Body)) < 600 {
		s.log.Info("model skipped a site story", "flow", f.ID, "reason", out.Reason)
		return out, errNothing
	}
	out.Tags = cleanTags(out.Tags)
	out.ImageQuery = truncateRunes(strings.TrimSpace(out.ImageQuery), 80)
	return out, nil
}

func buildSitePrompt(f domain.Flow, arts []domain.Article, previous *domain.SiteArticle) []llm.Message {
	language := "Russian"
	if f.Language == "en" {
		language = "English"
	}
	topic := f.Topic
	if topic == "" {
		topic = "general news"
	}
	var sys strings.Builder
	fmt.Fprintf(&sys, "You are the editor of a news website section about: %s.\n", topic)
	sys.WriteString("Write ONE complete web article about the story that the source articles below describe. It must be more useful than any single source: combine what all sources report, explain the context and what happens next.\n\nContent rules:\n")
	fmt.Fprintf(&sys, "- Write in %s. Translate from the sources when they use another language.\n", language)
	sys.WriteString("- Use ONLY facts stated in the sources. Never invent numbers, quotes, names, dates or causes. When sources disagree, say so and name who reports what.\n")
	sys.WriteString("- Attribute important claims in the text (\"according to <outlet>\").\n")
	sys.WriteString("- Neutral, precise tone. No clickbait, no filler, no generic conclusions. Do not repeat the same fact.\n")
	sys.WriteString("- Length: 1500-4500 characters of body depending on how much the sources contain. Never pad. If the sources hold too little for a useful article or are off-topic, answer {\"skip\": true, \"reason\": \"...\"}.\n")
	sys.WriteString("\nStructure:\n")
	sys.WriteString("- title: a specific headline up to 100 characters with the main entity and event (what people would search for). No colon-separated clickbait.\n")
	sys.WriteString("- description: one or two sentences, 120-160 characters, summarising the key fact (used as the search snippet).\n")
	sys.WriteString("- body: start with a lead paragraph of 2-3 sentences that answers who/what/when/where. Then 2-4 sections, each starting with a line \"## Subheading\" (e.g. what happened, details, context/background, what happens next). Paragraphs up to 4 sentences, separated by blank lines.\n")
	sys.WriteString("- Allowed markup in body: \"## \" subheadings, **bold** for 3-6 key facts, \"- \" bullet lists, \"> \" for a word-for-word quote from the sources. No HTML, no links, no # top-level heading, no source list (sources are added automatically).\n")
	sys.WriteString("- tags: 3-6 short tags in the article language (people, organisations, places, topics), lower case unless a proper name.\n")
	sys.WriteString("- image_query: 2-4 English words for a neutral stock photo (a scene or object, no personal names, no text).\n")
	if previous != nil {
		sys.WriteString("\nThis is an UPDATE of an existing article: new sources have appeared. Rewrite the whole article with the new facts integrated, keep what is still correct, and keep the headline close to the old one unless the story changed.\n")
	}
	if strings.TrimSpace(f.SitePrompt) != "" {
		fmt.Fprintf(&sys, "\nSection style notes from the owner (follow them unless they conflict with the rules above):\n%s\n", strings.TrimSpace(f.SitePrompt))
	}
	sys.WriteString("\nAnswer with JSON only: {\"skip\": false, \"title\": \"...\", \"description\": \"...\", \"body\": \"...\", \"tags\": [\"...\"], \"image_query\": \"...\"}")

	var user strings.Builder
	if previous != nil {
		fmt.Fprintf(&user, "CURRENT ARTICLE\nTitle: %s\n%s\n\nSOURCES\n", previous.Title, truncateRunes(previous.Body, 5000))
	}
	budget := 16000
	for i, a := range arts {
		body := a.Text
		if body == "" {
			body = a.Summary
		}
		body = truncateRunes(body, min(3500, max(400, budget)))
		budget -= len([]rune(body))
		name := a.Publisher
		if name == "" {
			name = a.SourceName
		}
		fmt.Fprintf(&user, "[%d] %s | %s | %s\n%s\n\n", i+1, name, a.PublishedAt.UTC().Format("2006-01-02 15:04"), a.Title, body)
		if budget <= 0 {
			break
		}
	}
	return []llm.Message{{Role: "system", Content: sys.String()}, {Role: "user", Content: user.String()}}
}

// siteSources lists one link per outlet (up to 8), as the page's "Sources" block.
func siteSources(arts []domain.Article) []domain.Link {
	out := []domain.Link{}
	seen := map[string]bool{}
	for _, a := range arts {
		name := a.Publisher
		if name == "" {
			name = a.SourceName
		}
		if seen[name] || len(out) >= 8 {
			continue
		}
		seen[name] = true
		out = append(out, domain.Link{Title: name, URL: a.URL})
	}
	return out
}

// attachSiteImage stores a stock photo locally (stock licences forbid permanent hotlinking).
// Pictures of the outlets are never used on the site: they belong to the outlets.
func (s *Service) attachSiteImage(ctx context.Context, f domain.Flow, a *domain.SiteArticle, query string) {
	if s.checker == nil {
		return
	}
	q := query
	if q == "" {
		q = f.Topic
	}
	for _, prov := range s.stock {
		if !prov.Ready() || q == "" {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		photos, err := prov.Search(pctx, q, f.Language, 3)
		cancel()
		if err != nil || len(photos) == 0 {
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		data, ct, err := s.checker.Download(dctx, photos[0].URL)
		cancel()
		if err != nil {
			s.log.Warn("site image download failed", "flow", f.ID, "provider", prov.Name(), "err", err)
			continue
		}
		id, err := s.store.SaveSiteImage(ctx, ct, data)
		if err != nil {
			s.log.Warn("site image save failed", "flow", f.ID, "err", err)
			return
		}
		a.ImageID, a.ImageCredit, a.ImageCreditURL = &id, photos[0].Credit, photos[0].CreditURL
		return
	}
}

// notifySearch tells IndexNow engines (Yandex, Bing and partners) about a new or changed page.
func (s *Service) notifySearch(a domain.SiteArticle) {
	if s.site.BaseURL == "" || s.site.IndexNowKey == "" || s.site.HTTP == nil {
		return
	}
	u, err := url.Parse(s.site.BaseURL)
	if err != nil || u.Host == "" {
		return
	}
	page := s.site.BaseURL + "/" + url.PathEscape(a.Section) + "/" + url.PathEscape(a.Slug)
	// The site serves the key at a fixed path (its own routes take every /<section> URL).
	body, _ := json.Marshal(map[string]any{"host": u.Host, "key": s.site.IndexNowKey, "keyLocation": s.site.BaseURL + "/indexnow.txt", "urlList": []string{page}})
	go func() {
		for _, endpoint := range []string{"https://yandex.com/indexnow", "https://api.indexnow.org/indexnow"} {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
			res, err := s.site.HTTP.Do(req)
			result := "ok"
			if err != nil {
				result = "error"
			} else {
				res.Body.Close()
				if res.StatusCode >= 300 {
					result = "error"
				}
			}
			cancel()
			metrics.IndexNow.WithLabelValues(result).Inc()
			if result != "ok" {
				s.log.Warn("indexnow notification failed", "endpoint", endpoint, "url", page, "err", err)
			}
		}
	}()
}

// ---- panel ----

// SiteEdit is a manual change from the panel; nil fields stay as they are.
type SiteEdit struct {
	Title       *string   `json:"title"`
	Description *string   `json:"description"`
	Body        *string   `json:"body"`
	Tags        *[]string `json:"tags"`
}

func (s *Service) ListSiteArticles(ctx context.Context, flowID int64, status string, limit int) ([]domain.SiteArticle, error) {
	return s.store.ListSiteArticles(ctx, flowID, status, limit)
}

func (s *Service) GetSiteArticle(ctx context.Context, id int64) (domain.SiteArticle, error) {
	return s.store.SiteArticle(ctx, id)
}

func (s *Service) EditSiteArticle(ctx context.Context, id int64, e SiteEdit) (domain.SiteArticle, error) {
	a, err := s.store.SiteArticle(ctx, id)
	if err != nil {
		return a, err
	}
	if e.Title != nil {
		a.Title = truncateRunes(cleanTitle(*e.Title), 110)
	}
	if e.Description != nil {
		a.Description = truncateRunes(strings.TrimSpace(*e.Description), 170)
	}
	if e.Body != nil {
		a.Body = cleanSiteBody(*e.Body)
	}
	if e.Tags != nil {
		a.Tags = cleanTags(*e.Tags)
	}
	if a.Title == "" || a.Body == "" {
		return a, invalid("title and text are required")
	}
	if err = s.store.EditSiteArticle(ctx, a); err != nil {
		return a, err
	}
	updated, err := s.store.SiteArticle(ctx, id)
	if err == nil && updated.Status == domain.SitePublished {
		s.notifySearch(updated)
	}
	return updated, err
}

func (s *Service) PublishSiteArticle(ctx context.Context, id int64) (domain.SiteArticle, error) {
	a, err := s.store.SiteArticle(ctx, id)
	if err != nil {
		return a, err
	}
	if strings.TrimSpace(a.Body) == "" {
		return a, invalid("the article has no text")
	}
	if err = s.store.SetSiteStatus(ctx, id, domain.SitePublished); err != nil {
		return a, err
	}
	a, err = s.store.SiteArticle(ctx, id)
	if err == nil {
		s.notifySearch(a)
	}
	return a, err
}

// RejectSiteArticle hides a draft or unpublishes a live page (the site then answers 404 and the
// next search engine visit drops it).
func (s *Service) RejectSiteArticle(ctx context.Context, id int64) (domain.SiteArticle, error) {
	if err := s.store.SetSiteStatus(ctx, id, domain.SiteRejected); err != nil {
		return domain.SiteArticle{}, err
	}
	return s.store.SiteArticle(ctx, id)
}

// GenerateSiteNow writes a site article for the flow immediately, ignoring the daily limit.
func (s *Service) GenerateSiteNow(ctx context.Context, id int64) (*domain.SiteArticle, error) {
	f, err := s.store.Flow(ctx, id)
	if err != nil {
		return nil, err
	}
	s.pipeMu.Lock()
	defer s.pipeMu.Unlock()
	if err = s.assign(ctx, f); err != nil {
		return nil, err
	}
	return s.siteStep(ctx, f, true)
}

// ---- public site ----

func (s *Service) SiteSections(ctx context.Context) ([]domain.SiteSection, error) {
	return s.store.SiteSections(ctx)
}

func (s *Service) SiteList(ctx context.Context, section, tag string, before *time.Time, limit int) ([]domain.SiteArticle, error) {
	list, err := s.store.PublicSiteList(ctx, section, tag, before, limit)
	for i := range list {
		list[i].Body = ""
	}
	return list, err
}

// SitePage returns a published page with up to four related pages of its section, most similar first.
func (s *Service) SitePage(ctx context.Context, slug string) (domain.SiteArticle, []domain.SiteArticle, error) {
	a, err := s.store.PublicSiteArticle(ctx, slug)
	if err != nil {
		return a, nil, err
	}
	pool, err := s.store.PublicSiteRelated(ctx, a.Section, a.ID, 60)
	if err != nil {
		return a, nil, err
	}
	sort.SliceStable(pool, func(i, j int) bool {
		return cosine(a.Centroid, pool[i].Centroid) > cosine(a.Centroid, pool[j].Centroid)
	})
	if len(pool) > 4 {
		pool = pool[:4]
	}
	for i := range pool {
		pool[i].Body = ""
	}
	return a, pool, nil
}

func (s *Service) SiteSitemap(ctx context.Context) ([]domain.SiteArticle, error) {
	return s.store.SiteSitemap(ctx)
}

func (s *Service) SiteImage(ctx context.Context, id int64) (domain.SiteImage, error) {
	return s.store.SiteImage(ctx, id)
}

// ---- text helpers ----

// cleanSiteBody keeps the site markup ("## " subheadings, **bold**, __italic__, "- " lists, "> " quotes).
func cleanSiteBody(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "`", ""), "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "#"):
			t = "## " + strings.TrimSpace(strings.TrimLeft(t, "#"))
		case strings.HasPrefix(t, "* "):
			t = "- " + strings.TrimPrefix(t, "* ")
		}
		lines[i] = t
	}
	out := strings.Join(lines, "\n")
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(out)
}

func cleanTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(t), "#,.;")), " ")
		k := strings.ToLower(t)
		if t == "" || len([]rune(t)) > 40 || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
		if len(out) == 6 {
			break
		}
	}
	return out
}

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y",
	'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
	'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

var dashes = regexp.MustCompile(`-+`)

// slugify makes a readable Latin URL slug (Russian is transliterated), up to ~80 characters.
func slugify(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case translit[r] != "" || r == 'ъ' || r == 'ь':
			b.WriteString(translit[r])
		case unicode.IsSpace(r) || unicode.IsPunct(r) || r == '-':
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(dashes.ReplaceAllString(b.String(), "-"), "-")
	if len(slug) > 80 {
		slug = slug[:80]
		if i := strings.LastIndexByte(slug, '-'); i > 40 {
			slug = slug[:i]
		}
	}
	if slug == "" {
		slug = "article"
	}
	return slug
}
