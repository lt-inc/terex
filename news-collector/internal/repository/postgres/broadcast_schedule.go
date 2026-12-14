package postgres

import (
	"context"
	"time"

	"terex/news-collector/internal/domain"
)

// QueueRepeatedBroadcast advances one schedule and creates its next pass atomically.
func (s *Store) QueueRepeatedBroadcast(ctx context.Context, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
 WITH due AS (
   SELECT r.id FROM news_collector.broadcast_runs r
   WHERE r.status='done' AND r.repeat_hours>0 AND r.repeat_at<=$1 AND r.channel_id IS NOT NULL
     AND NOT EXISTS (SELECT FROM news_collector.broadcast_runs child
                     WHERE child.repeat_parent_id=r.id AND child.status IN ('running','paused'))
   ORDER BY r.repeat_at,r.id LIMIT 1 FOR UPDATE SKIP LOCKED
 ), advanced AS (
   UPDATE news_collector.broadcast_runs r SET repeat_at=$1::timestamptz+make_interval(hours=>r.repeat_hours)
   FROM due WHERE r.id=due.id RETURNING r.*
 ), candidates AS (
   SELECT r.id AS parent_id,s.chat_id,s.ad_post_id,true AS original
   FROM advanced r JOIN news_collector.broadcast_sends s ON s.run_id=r.id
   UNION ALL
   SELECT r.id,c.id,ad.id,false
   FROM advanced r
   JOIN news_collector.chat_search_findings f ON f.channel_id=r.channel_id
     AND f.status='approved' AND f.reviewed_at>=r.created_at
   JOIN news_collector.chat_search_targets t ON t.id=f.target_id
   CROSS JOIN LATERAL (
     SELECT c.id FROM news_collector.broadcast_chats c
     WHERE c.telegram_id=t.telegram_id OR c.ref=t.ref
     ORDER BY (c.telegram_id=t.telegram_id) DESC NULLS LAST,c.id LIMIT 1
   ) c
   CROSS JOIN LATERAL (
     SELECT a.id FROM news_collector.broadcast_sends original
     JOIN news_collector.ad_posts a ON a.id=original.ad_post_id
     WHERE original.run_id=r.id AND a.status='active' AND a.channel_id=r.channel_id ORDER BY a.id LIMIT 1
   ) ad
   WHERE r.include_new_chats
 ), eligible AS (
   SELECT DISTINCT ON (x.chat_id) x.parent_id,x.chat_id,x.ad_post_id
   FROM candidates x JOIN advanced r ON r.id=x.parent_id
   JOIN news_collector.broadcast_chats c ON c.id=x.chat_id
   JOIN news_collector.ad_posts a ON a.id=x.ad_post_id
   WHERE c.enabled AND c.blacklisted_at IS NULL AND a.status='active' AND a.channel_id=r.channel_id
     AND (c.all_channels OR EXISTS(SELECT FROM news_collector.broadcast_chat_channels
                                    WHERE chat_id=c.id AND channel_id=a.channel_id))
     AND NOT EXISTS (
       SELECT FROM news_collector.broadcast_sends other
       JOIN news_collector.broadcast_runs other_run ON other_run.id=other.run_id
       WHERE other.chat_id=c.id AND (
         (other.status='sent' AND other.sent_at>$1::timestamptz-make_interval(hours=>c.cooldown_hours))
         OR other.status IN ('queued','sending','awaiting_join')
         OR ((other.run_id=r.id OR other_run.repeat_parent_id=r.id) AND
             (other.membership_denied OR other.uncertain OR (other.status='failed' AND other.first_message_id IS NOT NULL)))
       )
     )
   ORDER BY x.chat_id,x.original DESC,x.ad_post_id
 ), recipients AS (
   SELECT e.* FROM eligible e ORDER BY (
     SELECT max(s.sent_at) FROM news_collector.broadcast_sends s WHERE s.chat_id=e.chat_id
   ) NULLS FIRST,e.chat_id LIMIT 2000
 ), child AS (
   INSERT INTO news_collector.broadcast_runs(name,status,delay_min,delay_max,started_at,channel_id,repeat_parent_id)
   SELECT r.name,'running',r.delay_min,r.delay_max,$1,r.channel_id,r.id FROM advanced r
   WHERE EXISTS (SELECT FROM recipients WHERE parent_id=r.id)
   RETURNING id,repeat_parent_id
 )
 INSERT INTO news_collector.broadcast_sends(run_id,chat_id,ad_post_id)
 SELECT child.id,recipients.chat_id,recipients.ad_post_id FROM child
 JOIN recipients ON recipients.parent_id=child.repeat_parent_id ORDER BY recipients.chat_id`, now)
	return err
}

func (s *Store) StopBroadcastRepeat(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_runs SET repeat_at=NULL,repeat_hours=0,include_new_chats=false WHERE id=$1`, id)
	return err
}

func (s *Store) SetBroadcastAutoAdd(ctx context.Context, id int64, enabled bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_runs SET include_new_chats=$2
 WHERE id=$1 AND repeat_hours>0 AND status<>'cancelled'`, id, enabled)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return err
}

// Serialize with schedule expansion so an in-flight repeat cannot add a child
// between stopping the parents and pausing their children.
func (s *Store) PauseAllBroadcastRuns(ctx context.Context) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `LOCK TABLE news_collector.broadcast_runs IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `UPDATE news_collector.broadcast_runs
 SET status=CASE WHEN status='running' THEN 'paused' ELSE status END,
 repeat_at=NULL,repeat_hours=0,include_new_chats=false
 WHERE campaign_channel_id IS NULL AND (status='running' OR repeat_hours>0 OR repeat_at IS NOT NULL OR include_new_chats)`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}
