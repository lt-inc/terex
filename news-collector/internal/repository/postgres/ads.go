package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"terex/news-collector/internal/domain"
)

// adsMigration: advertising posts with their own invite links, the joins counted through them,
// the people who started the bot (recipients of finished adverts) and each bot's update offset.
const adsMigration = `
CREATE TABLE IF NOT EXISTS news_collector.ad_images(
 id bigserial PRIMARY KEY, content_type text NOT NULL, data bytea NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS news_collector.ad_templates(
 id bigserial PRIMARY KEY, channel_id bigint NOT NULL REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 name text NOT NULL, body text NOT NULL, image_id bigint REFERENCES news_collector.ad_images(id) ON DELETE SET NULL,
 news_count integer NOT NULL DEFAULT 4 CHECK (news_count BETWEEN 0 AND 5), teaser_prompt text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (channel_id, name));
CREATE TABLE IF NOT EXISTS news_collector.ad_posts(
 id bigserial PRIMARY KEY, template_id bigint REFERENCES news_collector.ad_templates(id) ON DELETE SET NULL,
 channel_id bigint NOT NULL REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 title text NOT NULL, items jsonb NOT NULL DEFAULT '[]', html text NOT NULL,
 image_id bigint REFERENCES news_collector.ad_images(id) ON DELETE SET NULL,
 invite_link text NOT NULL UNIQUE, status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived','revoked')),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS news_ad_posts_created ON news_collector.ad_posts(created_at DESC);
CREATE TABLE IF NOT EXISTS news_collector.ad_joins(
 ad_post_id bigint NOT NULL REFERENCES news_collector.ad_posts(id) ON DELETE CASCADE,
 channel_id bigint NOT NULL, user_id bigint NOT NULL, joined_at timestamptz NOT NULL, left_at timestamptz,
 PRIMARY KEY (ad_post_id, user_id));
CREATE INDEX IF NOT EXISTS news_ad_joins_member ON news_collector.ad_joins(channel_id, user_id) WHERE left_at IS NULL;
CREATE TABLE IF NOT EXISTS news_collector.ad_recipients(
 bot_id bigint NOT NULL, user_id bigint NOT NULL, username text NOT NULL DEFAULT '', first_name text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (bot_id, user_id));
CREATE TABLE IF NOT EXISTS news_collector.bot_offsets(
 bot_id bigint PRIMARY KEY, bot_username text NOT NULL DEFAULT '', update_offset bigint NOT NULL DEFAULT 0, last_ok_at timestamptz, last_error text NOT NULL DEFAULT '');
`

// ---- images ----

func (s *Store) SaveAdImage(ctx context.Context, contentType string, data []byte) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.ad_images(content_type,data) VALUES($1,$2) RETURNING id`, contentType, data).Scan(&id)
	return id, err
}

func (s *Store) AdImage(ctx context.Context, id int64) (domain.AdImage, error) {
	img := domain.AdImage{ID: id}
	err := s.pool.QueryRow(ctx, `SELECT content_type,data FROM news_collector.ad_images WHERE id=$1`, id).Scan(&img.ContentType, &img.Data)
	return img, mapErr(err)
}

// ---- templates ----

const adTemplateCols = `t.id, t.channel_id, c.title, t.name, t.body, t.image_id, t.news_count, t.teaser_prompt,
 (SELECT count(*) FROM news_collector.ad_posts p WHERE p.template_id=t.id), t.created_at, t.updated_at`
const adTemplateFrom = ` FROM news_collector.ad_templates t JOIN news_collector.channels c ON c.id=t.channel_id`

func scanAdTemplate(r pgx.Row) (domain.AdTemplate, error) {
	var t domain.AdTemplate
	err := r.Scan(&t.ID, &t.ChannelID, &t.ChannelTitle, &t.Name, &t.Body, &t.ImageID, &t.NewsCount, &t.TeaserPrompt, &t.Posts, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func (s *Store) AdTemplates(ctx context.Context) ([]domain.AdTemplate, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+adTemplateCols+adTemplateFrom+` ORDER BY c.title, t.name, t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AdTemplate{}
	for rows.Next() {
		t, err := scanAdTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) AdTemplate(ctx context.Context, id int64) (domain.AdTemplate, error) {
	t, err := scanAdTemplate(s.pool.QueryRow(ctx, `SELECT `+adTemplateCols+adTemplateFrom+` WHERE t.id=$1`, id))
	return t, mapErr(err)
}

// AdTemplateByName finds a template by channel and name (the seed uses it to stay idempotent).
func (s *Store) AdTemplateByName(ctx context.Context, channelID int64, name string) (domain.AdTemplate, error) {
	t, err := scanAdTemplate(s.pool.QueryRow(ctx, `SELECT `+adTemplateCols+adTemplateFrom+` WHERE t.channel_id=$1 AND t.name=$2`, channelID, name))
	return t, mapErr(err)
}

func (s *Store) SaveAdTemplate(ctx context.Context, t domain.AdTemplate) (domain.AdTemplate, error) {
	if t.ID == 0 {
		err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.ad_templates(channel_id,name,body,image_id,news_count,teaser_prompt)
 VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, t.ChannelID, t.Name, t.Body, t.ImageID, t.NewsCount, t.TeaserPrompt).Scan(&t.ID)
		if err != nil {
			return t, mapErr(err)
		}
		return s.AdTemplate(ctx, t.ID)
	}
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.ad_templates SET channel_id=$2,name=$3,body=$4,image_id=$5,news_count=$6,teaser_prompt=$7,updated_at=now()
 WHERE id=$1`, t.ID, t.ChannelID, t.Name, t.Body, t.ImageID, t.NewsCount, t.TeaserPrompt)
	if err != nil {
		return t, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return t, domain.ErrNotFound
	}
	return s.AdTemplate(ctx, t.ID)
}

// DeleteAdTemplate removes a template; the adverts made from it keep their text and link.
func (s *Store) DeleteAdTemplate(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM news_collector.ad_templates WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ---- news of a channel ----

// ChannelNews lists the channel's published posts, newest first.
func (s *Store) ChannelNews(ctx context.Context, channelID int64, limit int) ([]domain.AdNews, error) {
	return s.channelNews(ctx, `AND f.channel_id=$1 ORDER BY p.published_at DESC, p.id DESC LIMIT $2`, channelID, limit)
}

// ChannelNewsByIDs returns the given posts if they were published in the channel, in no particular order.
func (s *Store) ChannelNewsByIDs(ctx context.Context, channelID int64, ids []int64) ([]domain.AdNews, error) {
	return s.channelNews(ctx, `AND f.channel_id=$1 AND p.id = ANY($2)`, channelID, ids)
}

func (s *Store) channelNews(ctx context.Context, tail string, args ...any) ([]domain.AdNews, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.id, p.title, p.text, p.message_id, p.published_at FROM news_collector.posts p
 JOIN news_collector.flows f ON f.id=p.flow_id WHERE p.status='published' AND p.message_id IS NOT NULL AND p.published_at IS NOT NULL `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AdNews{}
	for rows.Next() {
		var n domain.AdNews
		if err := rows.Scan(&n.PostID, &n.Title, &n.Text, &n.MessageID, &n.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ---- ad posts ----

const adPostCols = `p.id, p.template_id, COALESCE(t.name,''), p.channel_id, c.title, p.title, p.items, p.html, p.image_id, p.invite_link, p.status,
 (SELECT count(*) FROM news_collector.ad_joins j WHERE j.ad_post_id=p.id),
 (SELECT count(*) FROM news_collector.ad_joins j WHERE j.ad_post_id=p.id AND j.left_at IS NULL),
 (SELECT max(joined_at) FROM news_collector.ad_joins j WHERE j.ad_post_id=p.id),
 p.created_at, p.updated_at`
const adPostFrom = ` FROM news_collector.ad_posts p JOIN news_collector.channels c ON c.id=p.channel_id
 LEFT JOIN news_collector.ad_templates t ON t.id=p.template_id`

func scanAdPost(r pgx.Row) (domain.AdPost, error) {
	var p domain.AdPost
	err := r.Scan(&p.ID, &p.TemplateID, &p.TemplateName, &p.ChannelID, &p.ChannelTitle, &p.Title, &p.Items, &p.HTML, &p.ImageID, &p.InviteLink, &p.Status,
		&p.Joins, &p.Active, &p.LastJoinAt, &p.CreatedAt, &p.UpdatedAt)
	if p.Items == nil {
		p.Items = []domain.AdItem{}
	}
	return p, err
}

// AdPosts lists adverts newest first; status "" means every status.
func (s *Store) AdPosts(ctx context.Context, status string, limit int) ([]domain.AdPost, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+adPostCols+adPostFrom+` WHERE ($1='' OR p.status=$1) ORDER BY p.created_at DESC, p.id DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AdPost{}
	for rows.Next() {
		p, err := scanAdPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AdPost(ctx context.Context, id int64) (domain.AdPost, error) {
	p, err := scanAdPost(s.pool.QueryRow(ctx, `SELECT `+adPostCols+adPostFrom+` WHERE p.id=$1`, id))
	return p, mapErr(err)
}

func (s *Store) CreateAdPost(ctx context.Context, p domain.AdPost) (domain.AdPost, error) {
	err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.ad_posts(template_id,channel_id,title,items,html,image_id,invite_link)
 VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`, p.TemplateID, p.ChannelID, p.Title, p.Items, p.HTML, p.ImageID, p.InviteLink).Scan(&p.ID)
	if err != nil {
		return p, mapErr(err)
	}
	return s.AdPost(ctx, p.ID)
}

// EditAdPost stores the editable parts: title, news items, text and picture.
func (s *Store) EditAdPost(ctx context.Context, p domain.AdPost) (domain.AdPost, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.ad_posts SET title=$2,items=$3,html=$4,image_id=$5,updated_at=now() WHERE id=$1`,
		p.ID, p.Title, p.Items, p.HTML, p.ImageID)
	if err != nil {
		return p, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return p, domain.ErrNotFound
	}
	return s.AdPost(ctx, p.ID)
}

func (s *Store) SetAdPostStatus(ctx context.Context, id int64, status string) (domain.AdPost, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.ad_posts SET status=$2,updated_at=now() WHERE id=$1`, id, status)
	if err != nil {
		return domain.AdPost{}, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.AdPost{}, domain.ErrNotFound
	}
	return s.AdPost(ctx, id)
}

// RecordAdJoin counts a join through an invite link: an advert's own link, or the link made for one
// send of a broadcast (which counts for the advert as well and remembers the send). A person who
// comes back through the same link is counted once and becomes active again. It reports whether the
// link belongs to an advert.
func (s *Store) RecordAdJoin(ctx context.Context, inviteLink string, userID int64, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `WITH sn AS (SELECT id, ad_post_id FROM news_collector.broadcast_sends WHERE invite_link=$1),
 target AS (
  SELECT id AS ad_id, channel_id, NULL::bigint AS send_id FROM news_collector.ad_posts WHERE invite_link=$1
  UNION ALL
  SELECT p.id, p.channel_id, sn.id FROM news_collector.ad_posts p JOIN sn ON sn.ad_post_id=p.id)
 INSERT INTO news_collector.ad_joins(ad_post_id,channel_id,user_id,joined_at,send_id)
 SELECT ad_id, channel_id, $2, $3, send_id FROM target
 ON CONFLICT (ad_post_id,user_id) DO UPDATE SET left_at=NULL, send_id=COALESCE(news_collector.ad_joins.send_id, EXCLUDED.send_id)`, inviteLink, userID, at)
	return tag.RowsAffected() > 0, err
}

// RecordAdLeave marks a person who joined the channel through any advert as gone.
func (s *Store) RecordAdLeave(ctx context.Context, channelID, userID int64, at time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.ad_joins SET left_at=$3 WHERE channel_id=$1 AND user_id=$2 AND left_at IS NULL`, channelID, userID, at)
	return tag.RowsAffected(), err
}

// ---- recipients and bot offsets ----

func (s *Store) UpsertAdRecipient(ctx context.Context, r domain.AdRecipient) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.ad_recipients(bot_id,user_id,username,first_name) VALUES($1,$2,$3,$4)
 ON CONFLICT (bot_id,user_id) DO UPDATE SET username=EXCLUDED.username, first_name=EXCLUDED.first_name`, r.BotID, r.UserID, r.Username, r.FirstName)
	return err
}

func (s *Store) AdRecipients(ctx context.Context) ([]domain.AdRecipient, error) {
	rows, err := s.pool.Query(ctx, `SELECT bot_id,user_id,username,first_name,created_at FROM news_collector.ad_recipients ORDER BY created_at, user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AdRecipient{}
	for rows.Next() {
		var r domain.AdRecipient
		if err := rows.Scan(&r.BotID, &r.UserID, &r.Username, &r.FirstName, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) AdRecipient(ctx context.Context, botID, userID int64) (domain.AdRecipient, error) {
	r := domain.AdRecipient{BotID: botID, UserID: userID}
	err := s.pool.QueryRow(ctx, `SELECT username,first_name,created_at FROM news_collector.ad_recipients WHERE bot_id=$1 AND user_id=$2`, botID, userID).
		Scan(&r.Username, &r.FirstName, &r.CreatedAt)
	return r, mapErr(err)
}

// BotOffset is the next update id to request; 0 when the bot was never polled.
func (s *Store) BotOffset(ctx context.Context, botID int64) (int64, error) {
	var off int64
	err := s.pool.QueryRow(ctx, `SELECT update_offset FROM news_collector.bot_offsets WHERE bot_id=$1`, botID).Scan(&off)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return off, err
}

// SaveBotPoll records a poll: the new offset after a success, or only the error.
func (s *Store) SaveBotPoll(ctx context.Context, botID int64, username string, offset int64, pollErr string) error {
	if pollErr != "" {
		_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.bot_offsets(bot_id,bot_username,last_error) VALUES($1,$2,$3)
 ON CONFLICT (bot_id) DO UPDATE SET bot_username=EXCLUDED.bot_username, last_error=EXCLUDED.last_error`, botID, username, pollErr)
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.bot_offsets(bot_id,bot_username,update_offset,last_ok_at,last_error) VALUES($1,$2,$3,now(),'')
 ON CONFLICT (bot_id) DO UPDATE SET bot_username=EXCLUDED.bot_username, update_offset=GREATEST(news_collector.bot_offsets.update_offset, EXCLUDED.update_offset), last_ok_at=now(), last_error=''`, botID, username, offset)
	return err
}

func (s *Store) BotPollStates(ctx context.Context) ([]domain.BotPollState, error) {
	rows, err := s.pool.Query(ctx, `SELECT bot_id,bot_username,last_ok_at,last_error FROM news_collector.bot_offsets ORDER BY bot_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BotPollState{}
	for rows.Next() {
		var b domain.BotPollState
		if err := rows.Scan(&b.BotID, &b.BotUsername, &b.LastOKAt, &b.LastError); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
