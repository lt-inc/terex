package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"terex/news-collector/internal/domain"
)

// The site's SQL runs only in production otherwise: review states, the public reads that the
// website uses and the picture visibility rule.
func TestSiteArticlesLifecycle(t *testing.T) {
	dsn := os.Getenv("NEWS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NEWS_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_ = s.Exec(ctx, `DROP SCHEMA IF EXISTS news_collector CASCADE`)
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	f, err := s.SaveFlow(ctx, domain.Flow{Name: "f", Language: "ru", ApproveMode: "by_approve", PostsPerDay: 3, WindowStart: 9, WindowEnd: 22, Timezone: "UTC",
		MinIntervalMin: 60, MinSources: 1, MinRelevance: 0.25, WindowHours: 24, MaxPending: 5, MaxChars: 900, ImageMode: "auto", SourceIDs: []int64{},
		SiteEnabled: true, SiteSection: "tech", SiteSectionTitle: "Технологии", SiteApproveMode: "by_approve", SitePerDay: 5, SiteMinSources: 2})
	if err != nil {
		t.Fatal(err)
	}

	src, _ := s.CreateSource(ctx, domain.Source{Name: "s", Kind: "rss", URL: "https://x/rss", Lang: "ru", Enabled: true, FetchIntervalMin: 30})
	if _, err = s.InsertArticle(ctx, domain.Article{SourceID: src.ID, URL: "https://x/1", Title: "t", Publisher: "A", PublishedAt: time.Now()}, "h1"); err != nil {
		t.Fatal(err)
	}
	arts, _ := s.RecentArticles(ctx, 0, 5)
	arts[0].Embedding = []float32{1, 0}
	cluster, err := s.CreateCluster(ctx, f.ID, arts[0], 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := s.SiteCandidates(ctx, f.ID, time.Now().Add(-48*time.Hour), 1); err != nil || len(c) != 1 {
		t.Fatalf("an uncovered story is a candidate: %v %v", c, err)
	}

	img, err := s.SaveSiteImage(ctx, "image/jpeg", []byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	draft := domain.SiteArticle{FlowID: f.ID, ClusterIDs: []int64{cluster}, Slug: "same", Section: "tech", Lang: "ru", Title: "T", Body: "b",
		Tags: []string{"ai"}, Sources: []domain.Link{{Title: "A", URL: "https://x/1"}}, ImageID: &img, Status: domain.SiteDraft, SourceCount: 1}
	id, err := s.CreateSiteArticle(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateSiteArticle(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := s.SiteArticle(ctx, second); a.Slug != "same-2" {
		t.Fatalf("a slug clash gets a suffix: %q", a.Slug)
	}
	if c, _ := s.SiteCandidates(ctx, f.ID, time.Now().Add(-48*time.Hour), 1); len(c) != 0 {
		t.Fatalf("a covered story is not a candidate: %v", c)
	}
	if n, err := s.CountSiteArticles(ctx, f.ID, time.Now().Add(-time.Hour)); err != nil || n != 2 {
		t.Fatalf("count: %d %v", n, err)
	}
	if n, err := s.SiteSourceCount(ctx, []int64{cluster}); err != nil || n != 1 {
		t.Fatalf("outlets: %d %v", n, err)
	}

	// A draft is invisible to the website, its picture too.
	if _, err = s.PublicSiteArticle(ctx, "same"); err != domain.ErrNotFound {
		t.Fatalf("a draft must not be public: %v", err)
	}
	if _, err = s.SiteImage(ctx, img); err != domain.ErrNotFound {
		t.Fatalf("a draft's picture must not be public: %v", err)
	}

	if err = s.SetSiteStatus(ctx, id, domain.SitePublished); err != nil {
		t.Fatal(err)
	}
	pub, err := s.PublicSiteArticle(ctx, "same")
	if err != nil || pub.PublishedAt == nil || pub.SectionTitle != "Технологии" || len(pub.Sources) != 1 {
		t.Fatalf("published page: %+v %v", pub, err)
	}
	if _, err = s.SiteImage(ctx, img); err != nil {
		t.Fatalf("a published picture is public: %v", err)
	}
	if list, err := s.PublicSiteList(ctx, "tech", "ai", nil, 10); err != nil || len(list) != 1 {
		t.Fatalf("list by section and tag: %v %v", list, err)
	}
	before := pub.PublishedAt.Add(-time.Second)
	if list, _ := s.PublicSiteList(ctx, "", "", &before, 10); len(list) != 0 {
		t.Fatalf("the cursor excludes newer pages: %v", list)
	}
	if secs, err := s.SiteSections(ctx); err != nil || len(secs) != 1 || secs[0].Articles != 1 {
		t.Fatalf("sections: %+v %v", secs, err)
	}
	if sm, err := s.SiteSitemap(ctx); err != nil || len(sm) != 1 || sm[0].ContentUpdatedAt == nil {
		t.Fatalf("sitemap: %+v %v", sm, err)
	}

	// Edits and revisions of a live page keep its URL and publish date and stamp the update.
	pub.Title, pub.Body, pub.Tags = "T2", "b2", []string{"ml"}
	if err = s.EditSiteArticle(ctx, pub); err != nil {
		t.Fatal(err)
	}
	if err = s.AttachSiteClusters(ctx, id, []int64{cluster, cluster + 1000}); err != nil {
		t.Fatal(err)
	}
	pub, _ = s.SiteArticle(ctx, id)
	pub.Body = "b3"
	if err = s.ReviseSiteArticle(ctx, pub); err != nil {
		t.Fatal(err)
	}
	got, _ := s.SiteArticle(ctx, id)
	if got.Slug != "same" || got.Revision != 2 || got.ContentUpdatedAt == nil || len(got.ClusterIDs) != 2 || got.Title != "T2" {
		t.Fatalf("revised page: %+v", got)
	}

	if err = s.SetSiteStatus(ctx, id, domain.SiteRejected); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublicSiteArticle(ctx, "same"); err != domain.ErrNotFound {
		t.Fatalf("an unpublished page disappears: %v", err)
	}
	if err = s.SetSiteStatus(ctx, 999999, domain.SitePublished); err != domain.ErrNotFound {
		t.Fatalf("unknown id: %v", err)
	}
	if list, err := s.ListSiteArticles(ctx, f.ID, domain.SiteDraft, 10); err != nil || len(list) != 1 {
		t.Fatalf("review list: %v %v", list, err)
	}
	if n, err := s.DeleteOrphanSiteImages(ctx, time.Now().Add(time.Minute)); err != nil || n != 0 {
		t.Fatalf("the remaining draft still uses the picture: %d %v", n, err)
	}
}
