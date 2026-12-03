package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"terex/news-collector/internal/domain"
)

const campaignMigration = `
CREATE TABLE IF NOT EXISTS news_collector.broadcast_campaigns (
 channel_id bigint PRIMARY KEY REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 ad_post_id bigint NOT NULL REFERENCES news_collector.ad_posts(id) ON DELETE CASCADE,
 mode text NOT NULL CHECK(mode IN ('preview','active','paused')),
 interval_hours integer NOT NULL CHECK(interval_hours BETWEEN 3 AND 8760),
 updated_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE news_collector.broadcast_runs ADD COLUMN IF NOT EXISTS campaign_channel_id bigint;
ALTER TABLE news_collector.broadcast_runs DROP CONSTRAINT IF EXISTS broadcast_runs_status_check;
ALTER TABLE news_collector.broadcast_runs ADD CONSTRAINT broadcast_runs_status_check
 CHECK(status IN ('running','paused','done','cancelled','campaign'));
CREATE TABLE IF NOT EXISTS news_collector.broadcast_campaign_slots (
 channel_id bigint NOT NULL, telegram_id bigint NOT NULL, slot_at timestamptz NOT NULL,
 source text NOT NULL, rules_url text NOT NULL,topic_id integer NOT NULL CHECK(topic_id>=0),
 send_id bigint NOT NULL UNIQUE REFERENCES news_collector.broadcast_sends(id) ON DELETE CASCADE,
 PRIMARY KEY(channel_id,telegram_id,slot_at));
`

const campaignPlacementSQL = `
WITH policies AS (
 SELECT p.*, e.title, e.page_url, src.refreshed_at,src.last_error,
 count(*) FILTER (WHERE src.last_error='' AND src.refreshed_at>$2::timestamptz-interval '45 minutes' AND p.expires_at>$2)
   OVER(PARTITION BY p.telegram_id) AS active_sources
 FROM news_collector.chat_catalog_permissions p
 JOIN news_collector.chat_catalog_entries e ON e.source=p.source AND e.ref=p.ref
 JOIN news_collector.chat_catalog_sources src ON src.url=p.source
 WHERE p.channel_id=$1
), candidates AS (
 SELECT DISTINCT ON (p.telegram_id) p.*,
   old.run_id AS last_run_id,
   CASE
    WHEN p.last_error<>'' OR p.refreshed_at<=$2::timestamptz-interval '45 minutes' THEN 'stale'
    WHEN p.expires_at<=$2 THEN 'expired'
    WHEN p.active_sources<>1 THEN 'conflict'
    WHEN a.status IS DISTINCT FROM 'active' THEN 'ad_unavailable'
    WHEN a.image_id IS NOT NULL AND NOT p.allow_photo THEN 'format'
    WHEN c.id IS NOT NULL AND (NOT c.enabled OR c.blacklisted_at IS NOT NULL) THEN 'blocked'
    WHEN c.ref<>p.ref OR (c.telegram_id IS NOT NULL AND c.telegram_id<>p.telegram_id) THEN 'identity'
    WHEN old.status IN ('queued','sending','awaiting_join') THEN 'queued'
    WHEN old.uncertain OR pending.unresolved THEN 'uncertain'
    WHEN old.status='failed' OR old.survived IS FALSE THEN 'failed'
    WHEN old.status='skipped' AND old.error<>'campaign settings changed' THEN 'skipped'
    WHEN published.already_sent AND p.repeat_hours=0 THEN 'one_time'
    WHEN pending.other_send THEN 'busy'
    ELSE 'ready'
   END AS state,
   greatest(p.valid_from,campaign.updated_at,
      latest.sent_at+make_interval(hours=>greatest(campaign.interval_hours,p.repeat_hours,COALESCE(c.cooldown_hours,3)))) AS due_at
 FROM policies p JOIN news_collector.broadcast_campaigns campaign ON campaign.channel_id=p.channel_id
 LEFT JOIN news_collector.ad_posts a ON a.id=campaign.ad_post_id AND a.channel_id=campaign.channel_id
 LEFT JOIN LATERAL (
   SELECT id,ref,telegram_id,enabled,blacklisted_at,cooldown_hours FROM news_collector.broadcast_chats
   WHERE telegram_id=p.telegram_id OR ref=p.ref ORDER BY (telegram_id=p.telegram_id) DESC NULLS LAST,id LIMIT 1
 ) c ON true
 LEFT JOIN LATERAL (
   SELECT s.run_id,s.status,s.uncertain,s.survived,s.error FROM news_collector.broadcast_campaign_slots slot
   JOIN news_collector.broadcast_sends s ON s.id=slot.send_id
   WHERE slot.channel_id=p.channel_id AND slot.telegram_id=p.telegram_id ORDER BY slot.slot_at DESC LIMIT 1
 ) old ON true
 LEFT JOIN LATERAL (
   SELECT EXISTS (SELECT FROM news_collector.broadcast_campaign_slots slot
   JOIN news_collector.broadcast_sends s ON s.id=slot.send_id
   WHERE slot.channel_id=p.channel_id AND slot.telegram_id=p.telegram_id AND s.status='sent') AS already_sent
 ) published ON true
 LEFT JOIN LATERAL (
   SELECT max(s.sent_at) AS sent_at FROM news_collector.broadcast_sends s
   WHERE s.chat_id=c.id AND s.status='sent'
 ) latest ON true
 LEFT JOIN LATERAL (
   SELECT EXISTS (SELECT FROM news_collector.broadcast_sends s
     WHERE s.chat_id=c.id AND s.status IN ('queued','sending','awaiting_join')) AS other_send,
     EXISTS (SELECT FROM news_collector.broadcast_sends s
       WHERE s.chat_id=c.id AND s.ad_post_id=a.id AND s.uncertain) AS unresolved
 ) pending ON true
 ORDER BY p.telegram_id,(p.last_error='' AND p.refreshed_at>$2::timestamptz-interval '45 minutes' AND p.expires_at>$2) DESC,p.source
), schedule AS (
 SELECT *, CASE WHEN state<>'ready' THEN state
                WHEN due_at>=expires_at THEN 'outside_window'
                WHEN due_at>$2 THEN 'scheduled' ELSE 'ready' END AS status FROM candidates
)
 SELECT ref,title,rules_url,topic_id,status,CASE WHEN status IN ('ready','scheduled') THEN due_at END,
        last_run_id,page_url,source,telegram_id
 FROM schedule `

type scheduledPlacement struct {
	domain.CampaignPlacement
	source  string
	groupID int64
}

func scanScheduledPlacement(row pgx.Row) (scheduledPlacement, error) {
	var p scheduledPlacement
	err := row.Scan(&p.Ref, &p.Title, &p.RulesURL, &p.TopicID, &p.Status, &p.NextAt, &p.LastRunID, &p.SearchURL, &p.source, &p.groupID)
	return p, err
}

func (s *Store) Campaign(ctx context.Context, channelID int64, now time.Time) (domain.CampaignOverview, error) {
	out := domain.CampaignOverview{
		BroadcastCampaign: domain.BroadcastCampaign{ChannelID: channelID, Mode: "preview", IntervalHours: 24},
		Placements:        []domain.CampaignPlacement{},
	}
	if _, err := s.Channel(ctx, channelID); err != nil {
		return out, err
	}
	err := s.pool.QueryRow(ctx, `SELECT ad_post_id,mode,interval_hours FROM news_collector.broadcast_campaigns WHERE channel_id=$1`,
		channelID).Scan(&out.AdPostID, &out.Mode, &out.IntervalHours)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	rows, err := s.pool.Query(ctx, campaignPlacementSQL+`ORDER BY (status NOT IN ('ready','scheduled')),due_at,ref LIMIT 200`, channelID, now)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanScheduledPlacement(rows)
		if err != nil {
			return out, err
		}
		out.Placements = append(out.Placements, p.CampaignPlacement)
	}
	return out, rows.Err()
}

func (s *Store) SaveCampaign(ctx context.Context, c domain.BroadcastCampaign) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if c.Mode == "active" {
		var mode string
		var adID int64
		var interval int
		err = tx.QueryRow(ctx, `SELECT mode,ad_post_id,interval_hours FROM news_collector.broadcast_campaigns WHERE channel_id=$1 FOR UPDATE`,
			c.ChannelID).Scan(&mode, &adID, &interval)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (adID != c.AdPostID || interval != c.IntervalHours || mode == "paused") {
			return fmt.Errorf("%w: save a preview with these settings before starting", domain.ErrConflict)
		}
		if err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO news_collector.broadcast_campaigns(channel_id,ad_post_id,mode,interval_hours)
 SELECT a.channel_id,a.id,$3,$4 FROM news_collector.ad_posts a
 WHERE a.channel_id=$1 AND a.id=$2 AND (a.status='active' OR $3='paused')
 ON CONFLICT(channel_id) DO UPDATE SET ad_post_id=EXCLUDED.ad_post_id,mode=EXCLUDED.mode,interval_hours=EXCLUDED.interval_hours,
 updated_at=CASE WHEN (broadcast_campaigns.ad_post_id,broadcast_campaigns.mode,broadcast_campaigns.interval_hours)
 IS DISTINCT FROM (EXCLUDED.ad_post_id,EXCLUDED.mode,EXCLUDED.interval_hours) THEN now() ELSE broadcast_campaigns.updated_at END`,
		c.ChannelID, c.AdPostID, c.Mode, c.IntervalHours)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: choose an active advert for this channel", domain.ErrInvalid)
	}
	if _, err = tx.Exec(ctx, `UPDATE news_collector.broadcast_sends s SET status='skipped',error='campaign settings changed',processed_at=now()
 FROM news_collector.broadcast_runs r WHERE s.run_id=r.id AND r.campaign_channel_id=$1 AND s.status='queued'
 AND ($2<>'active' OR s.ad_post_id<>$3)`, c.ChannelID, c.Mode, c.AdPostID); err != nil {
		return err
	}
	if err = closeCampaignRuns(ctx, tx, c.ChannelID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) QueueCampaigns(ctx context.Context, now time.Time) error {
	rows, err := s.pool.Query(ctx, `SELECT channel_id FROM news_collector.broadcast_campaigns WHERE mode='active' ORDER BY channel_id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err = s.queueCampaign(ctx, id, now); err != nil {
			failures = append(failures, fmt.Errorf("campaign %d: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Store) queueCampaign(ctx context.Context, channelID int64, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var adID int64
	var title string
	err = tx.QueryRow(ctx, `SELECT c.ad_post_id,n.title FROM news_collector.broadcast_campaigns c
 JOIN news_collector.channels n ON n.id=c.channel_id WHERE c.channel_id=$1 AND c.mode='active' FOR UPDATE OF c`,
		channelID).Scan(&adID, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, campaignPlacementSQL+`WHERE status='ready' ORDER BY due_at,telegram_id LIMIT 20`, channelID, now)
	if err != nil {
		return err
	}
	placements, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (scheduledPlacement, error) {
		return scanScheduledPlacement(row)
	})
	if err != nil {
		return err
	}
	sort.Slice(placements, func(i, j int) bool { return placements[i].Ref < placements[j].Ref })
	var runID int64
	for _, p := range placements {
		if err = lockChatRef(ctx, tx, p.Ref); err != nil {
			return err
		}
		var chatID int64
		err = tx.QueryRow(ctx, `INSERT INTO news_collector.broadcast_chats(ref,title,telegram_id,all_channels)
 VALUES($1,$2,$3,false) ON CONFLICT DO NOTHING RETURNING id`, p.Ref, p.Title, p.groupID).Scan(&chatID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `UPDATE news_collector.broadcast_chats SET telegram_id=COALESCE(telegram_id,$2)
 WHERE ref=$1 AND enabled AND blacklisted_at IS NULL AND (telegram_id IS NULL OR telegram_id=$2)
 AND NOT EXISTS (SELECT FROM news_collector.broadcast_chats other WHERE other.telegram_id=$2 AND other.ref<>$1)
 RETURNING id`, p.Ref, p.groupID).Scan(&chatID)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var occupied bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM news_collector.broadcast_sends WHERE chat_id=$1
 AND status IN ('queued','sending','awaiting_join')) OR EXISTS(SELECT FROM news_collector.broadcast_campaign_slots
 WHERE channel_id=$2 AND telegram_id=$3 AND slot_at=$4)`, chatID, channelID, p.groupID, p.NextAt).Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			continue
		}
		if runID == 0 {
			if err = tx.QueryRow(ctx, `INSERT INTO news_collector.broadcast_runs(name,status,channel_id,campaign_channel_id,started_at)
 VALUES($1,'campaign',$2,$2,$3) RETURNING id`, "Кампания · "+title, channelID, now).Scan(&runID); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `WITH send AS (
 INSERT INTO news_collector.broadcast_sends(run_id,chat_id,ad_post_id) VALUES($1,$2,$3) RETURNING id
 )
 INSERT INTO news_collector.broadcast_campaign_slots(channel_id,telegram_id,slot_at,source,rules_url,topic_id,send_id)
 SELECT $4,$5,$6,$7,$8,$9,id FROM send`, runID, chatID, adID, channelID, p.groupID, p.NextAt, p.source, p.RulesURL, p.TopicID); err != nil {
			return err
		}
	}
	if err = closeCampaignRuns(ctx, tx, channelID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func closeCampaignRuns(ctx context.Context, tx pgx.Tx, channelID int64) error {
	_, err := tx.Exec(ctx, `UPDATE news_collector.broadcast_runs r SET status='done',finished_at=now()
 WHERE r.campaign_channel_id=$1 AND r.status='campaign' AND NOT EXISTS (SELECT FROM news_collector.broadcast_sends s
 WHERE s.run_id=r.id AND s.status IN ('queued','sending','awaiting_join'))`, channelID)
	return err
}

func (s *Store) CampaignTopic(ctx context.Context, sendID int64) (int, error) {
	var topic int
	err := s.pool.QueryRow(ctx, `SELECT topic_id FROM news_collector.broadcast_campaign_slots WHERE send_id=$1`, sendID).Scan(&topic)
	return topic, mapErr(err)
}

// Campaign gates apply to the particular grant that created the slot. Refreshing a
// catalog cannot silently replace a grant with one from an unrelated authority.
const campaignSendAllowed = `
EXISTS (
 SELECT 1 FROM news_collector.broadcast_campaign_slots slot
 JOIN news_collector.broadcast_campaigns campaign ON campaign.channel_id=slot.channel_id
 JOIN news_collector.chat_catalog_permissions p ON p.source=slot.source AND p.channel_id=slot.channel_id AND p.telegram_id=slot.telegram_id
 JOIN news_collector.chat_catalog_sources src ON src.url=p.source
 WHERE slot.send_id=s.id AND campaign.mode='active' AND campaign.ad_post_id=a.id AND a.status='active'
 AND slot.telegram_id=c.telegram_id AND p.ref=c.ref AND p.rules_url=slot.rules_url AND p.topic_id=slot.topic_id
 AND src.last_error='' AND src.refreshed_at>now()-interval '45 minutes'
 AND p.valid_from<=now() AND p.expires_at>now()
 AND p.allow_text AND (a.image_id IS NULL OR p.allow_photo)
 AND NOT EXISTS (SELECT FROM news_collector.chat_catalog_permissions other JOIN news_collector.chat_catalog_sources other_src ON other_src.url=other.source
 WHERE other.channel_id=p.channel_id AND other.telegram_id=p.telegram_id AND other.source<>p.source
 AND other.expires_at>now() AND other_src.last_error='' AND other_src.refreshed_at>now()-interval '45 minutes')
 AND NOT EXISTS (SELECT FROM news_collector.broadcast_sends prior WHERE prior.id<>s.id AND prior.chat_id=c.id AND prior.status='sent'
 AND prior.sent_at>now()-make_interval(hours=>greatest(campaign.interval_hours,p.repeat_hours,c.cooldown_hours)))
 AND (p.repeat_hours>0 OR NOT EXISTS (SELECT FROM news_collector.broadcast_campaign_slots previous
 JOIN news_collector.broadcast_sends done ON done.id=previous.send_id
 WHERE previous.channel_id=slot.channel_id AND previous.telegram_id=slot.telegram_id AND done.status='sent'))
 )
`
