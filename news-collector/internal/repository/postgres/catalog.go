package postgres

import (
	"context"
	"strings"
	"unicode"

	"terex/news-collector/internal/domain"
)

const catalogMigration = `
CREATE TABLE IF NOT EXISTS news_collector.chat_catalog_sources (
 url text PRIMARY KEY, refreshed_at timestamptz, last_error text NOT NULL DEFAULT '');
ALTER TABLE news_collector.chat_catalog_sources ADD COLUMN IF NOT EXISTS github_license text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS news_collector.chat_catalog_entries (
 source text NOT NULL REFERENCES news_collector.chat_catalog_sources(url) ON DELETE CASCADE,
 ref text NOT NULL, page_url text NOT NULL, title text NOT NULL, description text NOT NULL,
 language text NOT NULL, kind text NOT NULL, telegram_id bigint NOT NULL, members bigint NOT NULL, search_text text NOT NULL,
 PRIMARY KEY(source,ref));
CREATE INDEX IF NOT EXISTS news_catalog_channel ON news_collector.chat_catalog_entries(telegram_id) WHERE telegram_id>0;
CREATE TABLE IF NOT EXISTS news_collector.chat_catalog_permissions (
 source text NOT NULL, ref text NOT NULL, telegram_id bigint NOT NULL, channel_id bigint NOT NULL,
 rules_url text NOT NULL, allow_text boolean NOT NULL, allow_photo boolean NOT NULL,
 repeat_hours integer NOT NULL CHECK(repeat_hours BETWEEN 0 AND 8760), topic_id integer NOT NULL CHECK(topic_id>=0),
 valid_from timestamptz NOT NULL, expires_at timestamptz NOT NULL CHECK(expires_at>valid_from),
 PRIMARY KEY(source,telegram_id,channel_id),
 FOREIGN KEY(source,ref) REFERENCES news_collector.chat_catalog_entries(source,ref) ON DELETE CASCADE);
CREATE INDEX IF NOT EXISTS news_catalog_permissions_channel ON news_collector.chat_catalog_permissions(channel_id,telegram_id);
`

// KeepCatalogSources removes both stale search records and permissions for deleted or
// reconfigured sources. Only successful snapshots replace an active source.
func (s *Store) KeepCatalogSources(ctx context.Context, urls, authorities []string, discoverGitHub bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM news_collector.chat_catalog_sources
 WHERE NOT (url=ANY($1::text[])) AND (github_license='' OR NOT $2)`, urls, discoverGitHub); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM news_collector.chat_catalog_permissions WHERE NOT (source=ANY($1::text[]))`, authorities); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO news_collector.chat_catalog_sources(url) SELECT unnest($1::text[])
 ON CONFLICT (url) DO UPDATE SET github_license='' WHERE chat_catalog_sources.github_license<>''`, urls); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) CatalogSearchTopics(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT trim(p.phrase) AS topic
 FROM news_collector.chat_search_profiles CROSS JOIN LATERAL unnest(phrases) AS p(phrase)
 WHERE trim(p.phrase) <> '' ORDER BY topic`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var topics []string
	for rows.Next() {
		var topic string
		if err = rows.Scan(&topic); err != nil {
			return nil, err
		}
		topics = append(topics, topic)
	}
	return topics, rows.Err()
}

func (s *Store) PruneGitHubCatalogs(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM news_collector.chat_catalog_sources WHERE url IN (
 SELECT url FROM news_collector.chat_catalog_sources
 WHERE github_license<>'' AND refreshed_at<now()-interval '30 days'
 UNION ALL
 (SELECT url FROM news_collector.chat_catalog_sources WHERE github_license<>''
  ORDER BY refreshed_at DESC NULLS LAST,url OFFSET 60))`)
	return err
}

func (s *Store) CatalogRefreshError(ctx context.Context, source, message string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.chat_catalog_sources SET last_error=$2 WHERE url=$1`, source, message)
	return err
}

func (s *Store) CatalogSourceStats(ctx context.Context, channelID int64) ([]domain.CatalogSourceStats, error) {
	rows, err := s.pool.Query(ctx, `SELECT s.url,s.refreshed_at,
 (SELECT count(*) FROM news_collector.chat_catalog_entries e WHERE e.source=s.url),
 (SELECT count(*) FROM news_collector.chat_catalog_permissions p
 WHERE p.source=s.url AND p.channel_id=$1 AND p.valid_from<=now() AND p.expires_at>now()
 AND s.refreshed_at>now()-interval '45 minutes'),s.last_error,s.github_license
 FROM news_collector.chat_catalog_sources s ORDER BY (s.github_license<>''),s.url`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.CatalogSourceStats{}
	for rows.Next() {
		var x domain.CatalogSourceStats
		if err = rows.Scan(&x.URL, &x.UpdatedAt, &x.Entries, &x.Approved, &x.LastError, &x.GitHubLicense); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) ReplaceCatalog(ctx context.Context, source string, entries []domain.CatalogEntry, permissions []domain.CatalogPermission) error {
	return s.replaceCatalog(ctx, source, "", entries, permissions)
}

func (s *Store) ReplaceGitHubCatalog(ctx context.Context, source, license string, entries []domain.CatalogEntry) error {
	return s.replaceCatalog(ctx, source, license, entries, nil)
}

func (s *Store) replaceCatalog(ctx context.Context, source, githubLicense string, entries []domain.CatalogEntry, permissions []domain.CatalogPermission) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `INSERT INTO news_collector.chat_catalog_sources(url,refreshed_at,github_license) VALUES($1,now(),$2)
 ON CONFLICT(url) DO UPDATE SET refreshed_at=now(),last_error='',github_license=excluded.github_license
 WHERE excluded.github_license='' OR chat_catalog_sources.github_license<>''`, source, githubLicense)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return nil
	}
	if _, err = tx.Exec(ctx, `DELETE FROM news_collector.chat_catalog_entries WHERE source=$1`, source); err != nil {
		return err
	}
	if len(entries) > 0 {
		refs, pages, titles, descriptions, languages, kinds := make([]string, 0, len(entries)), []string{}, []string{}, []string{}, []string{}, []string{}
		ids, members, search := []int64{}, []int64{}, []string{}
		for _, x := range entries {
			refs, pages, titles = append(refs, x.Ref), append(pages, x.SourceURL), append(titles, x.Title)
			descriptions, languages, kinds = append(descriptions, x.Description), append(languages, x.Language), append(kinds, x.Kind)
			ids, members = append(ids, x.TelegramID), append(members, x.Members)
			search = append(search, strings.ToLower(x.Title+" "+x.Description+" "+x.Ref))
		}
		if _, err = tx.Exec(ctx, `INSERT INTO news_collector.chat_catalog_entries
 SELECT $1,u.* FROM unnest($2::text[],$3::text[],$4::text[],$5::text[],$6::text[],$7::text[],$8::bigint[],$9::bigint[],$10::text[]) AS u`,
			source, refs, pages, titles, descriptions, languages, kinds, ids, members, search); err != nil {
			return err
		}
	}
	for _, p := range permissions {
		if _, err = tx.Exec(ctx, `INSERT INTO news_collector.chat_catalog_permissions
 (source,ref,telegram_id,channel_id,rules_url,allow_text,allow_photo,repeat_hours,topic_id,valid_from,expires_at)
 SELECT $1,$2,$3,c.id,$5,$6,$7,$8,$9,$10,$11 FROM news_collector.channels c WHERE c.id=$4`,
			source, p.Ref, p.TelegramID, p.ChannelID, p.RulesURL, p.AllowText, p.AllowPhoto, p.RepeatHours, p.TopicID, p.ValidFrom, p.ExpiresAt); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) SearchCatalog(ctx context.Context, phrase, language string) ([]domain.CatalogEntry, error) {
	terms := strings.FieldsFunc(strings.ToLower(phrase), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(terms) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `WITH matching AS (
 SELECT DISTINCT ON (CASE WHEN e.telegram_id>0 THEN e.telegram_id::text ELSE e.ref END)
        e.*, src.refreshed_at
 FROM news_collector.chat_catalog_entries e JOIN news_collector.chat_catalog_sources src ON src.url=e.source
 WHERE (e.language='' OR e.language=$2)
   AND (e.members>=100 OR e.members=0)
   AND NOT EXISTS (SELECT FROM unnest($1::text[]) word WHERE strpos(e.search_text,word)=0)
 ORDER BY CASE WHEN e.telegram_id>0 THEN e.telegram_id::text ELSE e.ref END,e.members DESC,src.refreshed_at DESC,e.source
 )
 SELECT ref,title,description,language,kind,page_url,telegram_id,members FROM matching ORDER BY members DESC,ref LIMIT 100`, terms, language)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.CatalogEntry
	for rows.Next() {
		var x domain.CatalogEntry
		if err = rows.Scan(&x.Ref, &x.Title, &x.Description, &x.Language, &x.Kind, &x.SourceURL, &x.TelegramID, &x.Members); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
