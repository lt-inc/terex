package postgres

import (
	"context"
	"time"
)

// QueueRepeatedBroadcast schedules at most one due pass and advances its schedule atomically.
// The parent is the approved recipient list. The schedule excludes ambiguous sends.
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
 ), recipients AS (
   SELECT r.id AS parent_id,s.chat_id,s.ad_post_id
   FROM advanced r JOIN news_collector.broadcast_sends s ON s.run_id=r.id
   JOIN news_collector.broadcast_chats c ON c.id=s.chat_id
   JOIN news_collector.ad_posts a ON a.id=s.ad_post_id
   WHERE c.enabled AND c.blacklisted_at IS NULL AND a.status='active' AND a.channel_id=r.channel_id
     AND (c.all_channels OR EXISTS(SELECT FROM news_collector.broadcast_chat_channels
                                    WHERE chat_id=c.id AND channel_id=a.channel_id))
     AND NOT EXISTS (
       SELECT FROM news_collector.broadcast_sends other
       JOIN news_collector.broadcast_runs other_run ON other_run.id=other.run_id
       WHERE other.chat_id=c.id AND (
         (other.status='sent' AND other.sent_at>$1::timestamptz-make_interval(hours=>c.cooldown_hours))
         OR other.status IN ('queued','sending')
         OR ((other.run_id=r.id OR other_run.repeat_parent_id=r.id) AND
             (other.uncertain OR (other.status='failed' AND other.first_message_id IS NOT NULL)))
       )
     )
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
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_runs SET repeat_at=NULL,repeat_hours=0 WHERE id=$1`, id)
	return err
}
