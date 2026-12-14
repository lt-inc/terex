package postgres

import (
	"context"
	"time"
)

type AccountStats struct {
	UserID    int64      `json:"-"`
	Sent      int        `json:"sent"`
	Deleted   int        `json:"deleted"`
	Joins     int        `json:"joins"`
	Failed    int        `json:"failed"`
	Denied    int        `json:"denied"`
	Uncertain int        `json:"uncertain"`
	Pending   int        `json:"pending"`
	LastSent  *time.Time `json:"last_sent,omitempty"`
}

func (s *Store) BroadcastStats(ctx context.Context, since time.Time) (map[int64]AccountStats, error) {
	rows, err := s.pool.Query(ctx, `SELECT userbot_id,count(*) FILTER(WHERE status='sent'),
 count(*) FILTER(WHERE survived IS FALSE),sum((SELECT count(*) FROM news_collector.ad_joins j WHERE j.send_id=s.id)),
 count(*) FILTER(WHERE status='failed'),count(*) FILTER(WHERE membership_denied),
 count(*) FILTER(WHERE uncertain),count(*) FILTER(WHERE status='awaiting_join'),max(sent_at)
 FROM news_collector.broadcast_sends s WHERE userbot_id IS NOT NULL AND COALESCE(processed_at,sent_at,created_at)>=$1
 GROUP BY userbot_id`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]AccountStats{}
	for rows.Next() {
		var a AccountStats
		if err := rows.Scan(&a.UserID, &a.Sent, &a.Deleted, &a.Joins, &a.Failed, &a.Denied, &a.Uncertain, &a.Pending, &a.LastSent); err != nil {
			return nil, err
		}
		out[a.UserID] = a
	}
	return out, rows.Err()
}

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
