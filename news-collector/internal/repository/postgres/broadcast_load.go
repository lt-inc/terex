package postgres

import (
	"context"
	"time"
)

type BroadcastActivity struct {
	UserID      int64
	PauseUntil  *time.Time
	PauseReason string
	RunID       *int64
	Chat        string
}

func (s *Store) BroadcastActivities(ctx context.Context, now time.Time) ([]BroadcastActivity, error) {
	rows, err := s.pool.Query(ctx, `
 SELECT COALESCE(w.user_id,a.userbot_id),w.ready_at,COALESCE(w.reason,''),a.run_id,COALESCE(a.title,'')
 FROM (SELECT user_id,ready_at,reason FROM news_collector.userbot_waits WHERE ready_at>$1) w
 FULL JOIN (
   SELECT s.userbot_id,s.run_id,COALESCE(NULLIF(c.title,''),c.ref) AS title
   FROM news_collector.broadcast_sends s JOIN news_collector.broadcast_chats c ON c.id=s.chat_id
   WHERE s.status='sending' AND s.userbot_id IS NOT NULL
 ) a ON w.user_id=a.userbot_id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BroadcastActivity
	for rows.Next() {
		var a BroadcastActivity
		if err := rows.Scan(&a.UserID, &a.PauseUntil, &a.PauseReason, &a.RunID, &a.Chat); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
