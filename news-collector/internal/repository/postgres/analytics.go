package postgres

import (
	"context"
	"time"

	"terex/news-collector/internal/domain"
)

const analyticsMigration = `
CREATE TABLE IF NOT EXISTS news_collector.channel_samples(
 channel_id bigint NOT NULL REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 chat_id text NOT NULL, sampled_at timestamptz NOT NULL DEFAULT now(),
 bot_id bigint NOT NULL, members integer, history jsonb, issue text NOT NULL,
 PRIMARY KEY(channel_id,chat_id,sampled_at));
CREATE TABLE IF NOT EXISTS news_collector.channel_movements(
 channel_id bigint NOT NULL REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 chat_id text NOT NULL, bot_id bigint NOT NULL, update_id bigint NOT NULL,
 happened_at timestamptz NOT NULL, joined boolean NOT NULL,
 PRIMARY KEY(bot_id,update_id));
CREATE INDEX IF NOT EXISTS news_movements_time ON news_collector.channel_movements(channel_id,happened_at);
`

func (s *Store) PruneAnalytics(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM news_collector.channel_samples WHERE sampled_at<now()-interval '32 days';
 DELETE FROM news_collector.channel_movements WHERE happened_at<now()-interval '32 days'`)
	return err
}

func (s *Store) RecordMovement(ctx context.Context, id, bot, update int64, at time.Time, joined bool, chatID, username string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.channel_movements
 SELECT id,chat_id,$2,$3,$4,$5 FROM news_collector.channels
 WHERE id=$1 AND (chat_id=$6 OR lower(chat_id)=lower($7)) ON CONFLICT DO NOTHING`, id, bot, update, at, joined, chatID, username)
	return err
}

func (s *Store) SaveSample(ctx context.Context, ch domain.Channel, bot int64, members *int, history map[int]domain.ChannelReach, issue string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.channel_samples(channel_id,chat_id,bot_id,members,history,issue)
 VALUES($1,$2,$3,$4,NULLIF($5::jsonb,'null'::jsonb),$6)`, ch.ID, ch.ChatID, bot, members, history, issue)
	return err
}

func (s *Store) ChannelStats(ctx context.Context, days int) ([]domain.ChannelStats, error) {
	rows, err := s.pool.Query(ctx, `WITH period AS (SELECT now()-make_interval(hours=>$1::int*24) AS since)
 SELECT c.id,c.title,c.chat_id,l.sampled_at,coalesce(l.issue,''),coalesce(b.last_error='' AND b.last_ok_at>now()-interval '5 minutes',false),
 a.members,a.sampled_at,a.members-a.first_members,a.first_at,a.trend,
 m.joins,m.leaves,h.history->($1::int::text),h.sampled_at
 FROM news_collector.channels c CROSS JOIN period p
 LEFT JOIN LATERAL (SELECT * FROM news_collector.channel_samples WHERE channel_id=c.id AND chat_id=c.chat_id ORDER BY sampled_at DESC LIMIT 1) l ON true
 LEFT JOIN news_collector.bot_offsets b ON b.bot_id=l.bot_id
 LEFT JOIN LATERAL (SELECT (array_agg(members ORDER BY sampled_at DESC))[1] members,max(sampled_at) sampled_at,
 (array_agg(members ORDER BY sampled_at))[1] first_members,min(sampled_at) first_at,
 array_agg(members ORDER BY sampled_at) trend FROM news_collector.channel_samples
 WHERE channel_id=c.id AND chat_id=c.chat_id AND members IS NOT NULL AND sampled_at>=p.since) a ON true
 LEFT JOIN LATERAL (SELECT count(*) FILTER(WHERE joined) joins,count(*) FILTER(WHERE NOT joined) leaves
 FROM news_collector.channel_movements WHERE channel_id=c.id AND chat_id=c.chat_id AND happened_at>=p.since) m ON true
 LEFT JOIN LATERAL (SELECT history,sampled_at FROM news_collector.channel_samples
 WHERE channel_id=c.id AND chat_id=c.chat_id AND history IS NOT NULL AND sampled_at>=p.since ORDER BY sampled_at DESC LIMIT 1) h ON true
 ORDER BY c.id`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ChannelStats{}
	for rows.Next() {
		var r domain.ChannelStats
		if err := rows.Scan(&r.ID, &r.Title, &r.ChatID, &r.Checked, &r.Issue, &r.Polling, &r.Members, &r.AsOf, &r.Change, &r.Start, &r.Trend, &r.Joined, &r.Left, &r.Reach, &r.ReachAt); err != nil {
			return nil, err
		}
		if len(r.Trend) < 2 {
			r.Change = nil
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
