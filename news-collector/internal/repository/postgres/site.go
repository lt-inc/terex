package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"terex/news-collector/internal/domain"
)

// siteMigration adds the public site: per-flow site settings, long-form articles and their
// locally stored stock pictures. Idempotent like the rest of the migration.
const siteMigration = `
ALTER TABLE news_collector.flows
 ADD COLUMN IF NOT EXISTS site_enabled boolean NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS site_section text NOT NULL DEFAULT '',
 ADD COLUMN IF NOT EXISTS site_section_title text NOT NULL DEFAULT '',
 ADD COLUMN IF NOT EXISTS site_telegram_url text NOT NULL DEFAULT '',
 ADD COLUMN IF NOT EXISTS site_approve_mode text NOT NULL DEFAULT 'by_approve' CHECK (site_approve_mode IN ('by_approve','auto')),
 ADD COLUMN IF NOT EXISTS site_per_day integer NOT NULL DEFAULT 5,
 ADD COLUMN IF NOT EXISTS site_min_sources integer NOT NULL DEFAULT 2,
 ADD COLUMN IF NOT EXISTS site_prompt text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS news_collector.site_images(
 id bigserial PRIMARY KEY, content_type text NOT NULL, data bytea NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS news_collector.site_articles(
 id bigserial PRIMARY KEY, flow_id bigint NOT NULL REFERENCES news_collector.flows(id) ON DELETE CASCADE,
 cluster_ids bigint[] NOT NULL DEFAULT '{}', slug text NOT NULL UNIQUE, section text NOT NULL, lang text NOT NULL DEFAULT 'ru',
 title text NOT NULL, description text NOT NULL DEFAULT '', body text NOT NULL, tags jsonb NOT NULL DEFAULT '[]',
 sources jsonb NOT NULL DEFAULT '[]', image_id bigint REFERENCES news_collector.site_images(id) ON DELETE SET NULL,
 image_credit text NOT NULL DEFAULT '', image_credit_url text NOT NULL DEFAULT '',
 status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','rejected')),
 revision integer NOT NULL DEFAULT 1, source_count integer NOT NULL DEFAULT 0, centroid bytea,
 published_at timestamptz, content_updated_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS news_site_articles_public ON news_collector.site_articles(status, published_at DESC);
CREATE INDEX IF NOT EXISTS news_site_articles_flow ON news_collector.site_articles(flow_id, created_at DESC);
CREATE INDEX IF NOT EXISTS news_site_articles_clusters ON news_collector.site_articles USING gin(cluster_ids);
CREATE INDEX IF NOT EXISTS news_site_articles_section ON news_collector.site_articles(section, status, published_at DESC);
`

const siteCols = `sa.id, sa.flow_id, f.name, sa.cluster_ids, sa.slug, sa.section, f.site_section_title, f.site_telegram_url, sa.lang,
 sa.title, sa.description, sa.body, sa.tags, sa.sources, sa.image_id, sa.image_credit, sa.image_credit_url, sa.status, sa.revision,
 sa.source_count, sa.published_at, sa.content_updated_at, sa.created_at, sa.updated_at, sa.centroid`
const siteFrom = ` FROM news_collector.site_articles sa JOIN news_collector.flows f ON f.id=sa.flow_id`

func scanSite(r pgx.Row) (domain.SiteArticle, error) {
	var a domain.SiteArticle
	var c []byte
	err := r.Scan(&a.ID, &a.FlowID, &a.FlowName, &a.ClusterIDs, &a.Slug, &a.Section, &a.SectionTitle, &a.TelegramURL, &a.Lang,
		&a.Title, &a.Description, &a.Body, &a.Tags, &a.Sources, &a.ImageID, &a.ImageCredit, &a.ImageCreditURL, &a.Status, &a.Revision,
		&a.SourceCount, &a.PublishedAt, &a.ContentUpdatedAt, &a.CreatedAt, &a.UpdatedAt, &c)
	a.Centroid = DecodeVec(c)
	if a.Tags == nil {
		a.Tags = []string{}
	}
	if a.Sources == nil {
		a.Sources = []domain.Link{}
	}
	if a.ClusterIDs == nil {
		a.ClusterIDs = []int64{}
	}
	return a, err
}

func (s *Store) siteArticles(ctx context.Context, tail string, args ...any) ([]domain.SiteArticle, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+siteCols+siteFrom+` `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SiteArticle{}
	for rows.Next() {
		a, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SiteArticle(ctx context.Context, id int64) (domain.SiteArticle, error) {
	a, err := scanSite(s.pool.QueryRow(ctx, `SELECT `+siteCols+siteFrom+` WHERE sa.id=$1`, id))
	return a, mapErr(err)
}

// ListSiteArticles is the panel's review list (newest first).
func (s *Store) ListSiteArticles(ctx context.Context, flowID int64, status string, limit int) ([]domain.SiteArticle, error) {
	return s.siteArticles(ctx, `WHERE sa.body <> '' AND ($1::bigint=0 OR sa.flow_id=$1) AND ($2::text='' OR sa.status=$2) ORDER BY sa.created_at DESC LIMIT $3`, flowID, status, limit)
}

// RecentSiteArticles are the flow's live pages (not rejected) created since the cutoff; used to
// decide whether a new story is really a continuation of an existing page.
func (s *Store) RecentSiteArticles(ctx context.Context, flowID int64, since time.Time) ([]domain.SiteArticle, error) {
	return s.siteArticles(ctx, `WHERE sa.flow_id=$1 AND sa.status<>'rejected' AND sa.created_at >= $2 ORDER BY sa.created_at DESC`, flowID, since)
}

// SiteCandidates are the flow's recent stories (open or already posted to Telegram) that no site
// article covers yet, with enough independent outlets.
func (s *Store) SiteCandidates(ctx context.Context, flowID int64, since time.Time, minSources int) ([]domain.Cluster, error) {
	list, err := s.clusters(ctx, `WHERE k.flow_id=$1 AND k.status IN ('open','used') AND k.last_at >= $2
   AND NOT EXISTS (SELECT 1 FROM news_collector.site_articles sa WHERE sa.cluster_ids @> ARRAY[k.id])`, flowID, since)
	if err != nil {
		return nil, err
	}
	out := []domain.Cluster{}
	for _, c := range list {
		if c.Sources >= minSources {
			out = append(out, c)
		}
	}
	return out, nil
}

// SiteSourceCount counts independent outlets across all stories of a page.
func (s *Store) SiteSourceCount(ctx context.Context, clusterIDs []int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(DISTINCT COALESCE(NULLIF(a.publisher,''), 'src:' || a.source_id::text))
 FROM news_collector.flow_articles fa JOIN news_collector.articles a ON a.id=fa.article_id WHERE fa.cluster_id = ANY($1) AND a.published_at>now()-interval '168 hours'`, clusterIDs).Scan(&n)
	return n, err
}

// SiteClusterArticles returns the best articles across several stories (longest text first).
func (s *Store) SiteClusterArticles(ctx context.Context, clusterIDs []int64, limit int) ([]domain.Article, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+articleCols+`, src.name FROM news_collector.flow_articles fa
 JOIN news_collector.articles a ON a.id=fa.article_id JOIN news_collector.sources src ON src.id=a.source_id
 WHERE fa.cluster_id = ANY($1) AND a.published_at>now()-interval '168 hours' ORDER BY length(a.text) DESC, a.published_at LIMIT $2`, clusterIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Article
	for rows.Next() {
		var a domain.Article
		var sim *int64
		var emb []byte
		if err = rows.Scan(&a.ID, &a.SourceID, &a.URL, &a.Title, &a.Summary, &a.Text, &a.Publisher, &a.Lang, &a.PublishedAt, &a.Status, &sim, &emb, &a.DupOf, &a.ImageURL, &a.SourceName); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CountSiteArticles counts pages the flow created since the cutoff (for the daily limit).
func (s *Store) CountSiteArticles(ctx context.Context, flowID int64, since time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM news_collector.site_articles WHERE flow_id=$1 AND created_at >= $2 AND body <> ''`, flowID, since).Scan(&n)
	return n, err
}

// CreateSiteArticle inserts a page; on a slug clash it retries with a numeric suffix.
func (s *Store) CreateSiteArticle(ctx context.Context, a domain.SiteArticle) (int64, error) {
	tags, _ := json.Marshal(a.Tags)
	srcs, _ := json.Marshal(a.Sources)
	for i := 1; i <= 50; i++ {
		slug := a.Slug
		if i > 1 {
			slug += "-" + strconv.Itoa(i)
		}
		var id int64
		err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.site_articles(flow_id,cluster_ids,slug,section,lang,title,description,body,tags,sources,
 image_id,image_credit,image_credit_url,status,source_count,centroid,published_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::text,$15,$16, CASE WHEN $14::text='published' THEN now() END)
 ON CONFLICT (slug) DO NOTHING RETURNING id`,
			a.FlowID, a.ClusterIDs, slug, a.Section, a.Lang, a.Title, a.Description, a.Body, tags, srcs,
			a.ImageID, a.ImageCredit, a.ImageCreditURL, a.Status, a.SourceCount, EncodeVec(a.Centroid)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		return id, mapErr(err)
	}
	return 0, domain.ErrConflict
}

// AttachSiteClusters records that more stories belong to the page without rewriting it.
func (s *Store) AttachSiteClusters(ctx context.Context, id int64, clusterIDs []int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.site_articles
 SET cluster_ids = (SELECT array_agg(DISTINCT x ORDER BY x) FROM unnest(cluster_ids || $2::bigint[]) x) WHERE id=$1`, id, clusterIDs)
	return err
}

// ReviseSiteArticle stores regenerated text. A published page keeps its URL and publish date and
// gets a content update date (shown on the page and used as dateModified).
func (s *Store) ReviseSiteArticle(ctx context.Context, a domain.SiteArticle) error {
	tags, _ := json.Marshal(a.Tags)
	srcs, _ := json.Marshal(a.Sources)
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.site_articles SET cluster_ids=$2, title=$3, description=$4, body=$5, tags=$6, sources=$7,
 source_count=$8, centroid=$9, revision=revision+1, updated_at=now(),
 content_updated_at = CASE WHEN status='published' THEN now() ELSE content_updated_at END WHERE id=$1`,
		a.ID, a.ClusterIDs, a.Title, a.Description, a.Body, tags, srcs, a.SourceCount, EncodeVec(a.Centroid))
	return err
}

// EditSiteArticle saves manual edits from the panel.
func (s *Store) EditSiteArticle(ctx context.Context, a domain.SiteArticle) error {
	tags, _ := json.Marshal(a.Tags)
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.site_articles SET title=$2, description=$3, body=$4, tags=$5, updated_at=now(),
 content_updated_at = CASE WHEN status='published' THEN now() ELSE content_updated_at END WHERE id=$1`, a.ID, a.Title, a.Description, a.Body, tags)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) SetSiteStatus(ctx context.Context, id int64, status string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.site_articles SET status=$2::text, updated_at=now(),
 published_at = CASE WHEN $2::text='published' THEN COALESCE(published_at, now()) ELSE published_at END WHERE id=$1`, id, status)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) SaveSiteImage(ctx context.Context, contentType string, data []byte) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.site_images(content_type,data) VALUES($1,$2) RETURNING id`, contentType, data).Scan(&id)
	return id, err
}

// SiteImage returns a picture only while a published page uses it.
func (s *Store) SiteImage(ctx context.Context, id int64) (domain.SiteImage, error) {
	var im domain.SiteImage
	err := s.pool.QueryRow(ctx, `SELECT i.id, i.content_type, i.data FROM news_collector.site_images i
 WHERE i.id=$1 AND EXISTS (SELECT 1 FROM news_collector.site_articles sa WHERE sa.image_id=i.id AND sa.status='published')`, id).Scan(&im.ID, &im.ContentType, &im.Data)
	return im, mapErr(err)
}

// DeleteOrphanSiteImages removes pictures no live page uses any more.
func (s *Store) DeleteOrphanSiteImages(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM news_collector.site_images i WHERE i.created_at < $1
 AND NOT EXISTS (SELECT 1 FROM news_collector.site_articles sa WHERE sa.image_id=i.id AND sa.status<>'rejected')`, before)
	return tag.RowsAffected(), err
}

// ---- public site reads (published only) ----

func (s *Store) PublicSiteArticle(ctx context.Context, slug string) (domain.SiteArticle, error) {
	a, err := scanSite(s.pool.QueryRow(ctx, `SELECT `+siteCols+siteFrom+` WHERE sa.slug=$1 AND sa.status='published'`, slug))
	return a, mapErr(err)
}

// PublicSiteList returns published pages, newest first, optionally by section/tag, before a cursor.
func (s *Store) PublicSiteList(ctx context.Context, section, tag string, before *time.Time, limit int) ([]domain.SiteArticle, error) {
	return s.siteArticles(ctx, `WHERE sa.status='published' AND ($1::text='' OR sa.section=$1) AND ($2::text='' OR sa.tags ? $2::text)
 AND ($3::timestamptz IS NULL OR sa.published_at < $3) ORDER BY sa.published_at DESC, sa.id DESC LIMIT $4`, section, tag, before, limit)
}

// PublicSiteRelated returns recent published pages of the same section (the caller ranks them).
func (s *Store) PublicSiteRelated(ctx context.Context, section string, excludeID int64, limit int) ([]domain.SiteArticle, error) {
	return s.siteArticles(ctx, `WHERE sa.status='published' AND sa.section=$1 AND sa.id<>$2 ORDER BY sa.published_at DESC LIMIT $3`, section, excludeID, limit)
}

// SiteSitemap lists every published page (slug and dates only).
func (s *Store) SiteSitemap(ctx context.Context) ([]domain.SiteArticle, error) {
	rows, err := s.pool.Query(ctx, `SELECT slug, section, title, published_at, COALESCE(content_updated_at, published_at)
 FROM news_collector.site_articles WHERE status='published' ORDER BY published_at DESC LIMIT 50000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SiteArticle{}
	for rows.Next() {
		var a domain.SiteArticle
		if err = rows.Scan(&a.Slug, &a.Section, &a.Title, &a.PublishedAt, &a.ContentUpdatedAt); err != nil {
			return nil, err
		}
		a.Tags, a.Sources, a.ClusterIDs = []string{}, []domain.Link{}, []int64{}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SiteSections lists sections of site-enabled flows with their published page counts.
func (s *Store) SiteSections(ctx context.Context) ([]domain.SiteSection, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (f.site_section) f.site_section, f.site_section_title, f.language, f.site_telegram_url,
 (SELECT count(*) FROM news_collector.site_articles sa WHERE sa.section=f.site_section AND sa.status='published')
 FROM news_collector.flows f WHERE f.site_enabled AND f.site_section <> '' ORDER BY f.site_section, f.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SiteSection{}
	for rows.Next() {
		var x domain.SiteSection
		if err = rows.Scan(&x.Slug, &x.Title, &x.Lang, &x.TelegramURL, &x.Articles); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
