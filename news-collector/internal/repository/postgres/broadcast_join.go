package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const broadcastJoinMigration = `
ALTER TABLE news_collector.broadcast_sends ADD COLUMN IF NOT EXISTS join_wait_until timestamptz;
CREATE TABLE IF NOT EXISTS news_collector.broadcast_join_requests (
 chat_id bigint NOT NULL REFERENCES news_collector.broadcast_chats(id) ON DELETE CASCADE,
 userbot_id bigint NOT NULL,
 next_check_at timestamptz NOT NULL,
 PRIMARY KEY (chat_id,userbot_id));
DO $$ BEGIN
 IF NOT EXISTS (SELECT FROM pg_constraint WHERE conname='broadcast_sends_status_with_join_check'
                AND conrelid='news_collector.broadcast_sends'::regclass) THEN
  ALTER TABLE news_collector.broadcast_sends DROP CONSTRAINT IF EXISTS broadcast_sends_status_check;
  ALTER TABLE news_collector.broadcast_sends ADD CONSTRAINT broadcast_sends_status_with_join_check
   CHECK (status IN ('queued','sending','awaiting_join','sent','failed','skipped'));
  INSERT INTO news_collector.broadcast_join_requests(chat_id,userbot_id,next_check_at)
  SELECT DISTINCT pending.chat_id,pending.userbot_id,now()
  FROM news_collector.broadcast_sends pending
  WHERE pending.status='failed' AND pending.userbot_id IS NOT NULL
  AND pending.error LIKE 'join:%INVITE_REQUEST_SENT%'
  AND COALESCE(pending.processed_at,pending.created_at)>now()-interval '7 days'
  AND NOT EXISTS (SELECT FROM news_collector.broadcast_sends sent
    WHERE sent.chat_id=pending.chat_id AND sent.userbot_id=pending.userbot_id
    AND sent.status='sent' AND sent.sent_at>COALESCE(pending.processed_at,pending.created_at))
  ON CONFLICT(chat_id,userbot_id) DO NOTHING;
 END IF;
END $$;
CREATE INDEX IF NOT EXISTS broadcast_join_requests_due ON news_collector.broadcast_join_requests(userbot_id,next_check_at,chat_id);
`

func (s *Store) BroadcastJoinPending(ctx context.Context, chatID, userID int64) (bool, error) {
	var pending bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM news_collector.broadcast_join_requests
 WHERE chat_id=$1 AND userbot_id=$2)`, chatID, userID).Scan(&pending)
	return pending, err
}

func (s *Store) WaitForBroadcastJoin(ctx context.Context, sendID int64, deadline, firstCheck time.Time) error {
	_, err := s.pool.Exec(ctx, `WITH owning_run AS (
 SELECT r.status FROM news_collector.broadcast_runs r JOIN news_collector.broadcast_sends s ON s.run_id=r.id
 WHERE s.id=$1 FOR SHARE OF r
 ), waiting AS (
 UPDATE news_collector.broadcast_sends s
 SET status=CASE WHEN r.status='cancelled' THEN 'skipped' ELSE 'awaiting_join' END,
     error=CASE WHEN r.status='cancelled' THEN 'run cancelled' ELSE '' END,
     join_wait_until=$2
 FROM owning_run r WHERE s.id=$1 AND s.status='sending' AND s.userbot_id IS NOT NULL
 RETURNING s.chat_id,s.userbot_id,s.status
 )
 INSERT INTO news_collector.broadcast_join_requests(chat_id,userbot_id,next_check_at)
 SELECT chat_id,userbot_id,$3 FROM waiting WHERE status='awaiting_join'
 ON CONFLICT(chat_id,userbot_id) DO NOTHING`, sendID, deadline, firstCheck)
	return err
}

// TakeBroadcastJoinCheck reserves a read-only membership check for this account.
func (s *Store) TakeBroadcastJoinCheck(ctx context.Context, userID int64, now, next time.Time) (int64, string, error) {
	var chatID int64
	var ref string
	err := s.pool.QueryRow(ctx, `WITH due AS (
 SELECT j.chat_id,c.ref FROM news_collector.broadcast_join_requests j
 JOIN news_collector.broadcast_chats c ON c.id=j.chat_id
 WHERE j.userbot_id=$1 AND j.next_check_at<=$2 AND c.enabled AND c.blacklisted_at IS NULL
 AND EXISTS (SELECT FROM news_collector.broadcast_sends s
             JOIN news_collector.broadcast_runs r ON r.id=s.run_id
             WHERE s.chat_id=j.chat_id AND s.userbot_id=j.userbot_id
             AND s.status='awaiting_join' AND s.join_wait_until>$2 AND r.status='running')
 ORDER BY j.next_check_at,j.chat_id LIMIT 1 FOR UPDATE OF j SKIP LOCKED
 )
 UPDATE news_collector.broadcast_join_requests j SET next_check_at=$3
 FROM due WHERE j.chat_id=due.chat_id AND j.userbot_id=$1
 RETURNING j.chat_id,due.ref`, userID, now, next).Scan(&chatID, &ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", nil
	}
	return chatID, ref, err
}

func (s *Store) ConfirmBroadcastJoin(ctx context.Context, chatID, userID int64, now time.Time) error {
	_, err := s.pool.Exec(ctx, `WITH approved AS (
 DELETE FROM news_collector.broadcast_join_requests WHERE chat_id=$1 AND userbot_id=$2 RETURNING chat_id,userbot_id
 )
 UPDATE news_collector.broadcast_sends s SET status='queued',error='',join_wait_until=NULL
 FROM approved a, news_collector.broadcast_runs r WHERE s.chat_id=a.chat_id AND s.userbot_id=a.userbot_id
 AND s.status='awaiting_join' AND s.join_wait_until>$3 AND r.id=s.run_id AND r.status IN ('running','paused')`, chatID, userID, now)
	return err
}

func (s *Store) ExpireBroadcastJoinWaits(ctx context.Context, now time.Time) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `WITH expired AS (
 UPDATE news_collector.broadcast_sends s SET status='skipped',processed_at=$1,
  error='Telegram не подтвердил вступление за 24 часа.'
 FROM news_collector.broadcast_runs r WHERE s.status='awaiting_join' AND s.join_wait_until<=$1
 AND r.id=s.run_id AND r.status='running' RETURNING s.run_id
 ) SELECT DISTINCT run_id FROM expired`, now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
