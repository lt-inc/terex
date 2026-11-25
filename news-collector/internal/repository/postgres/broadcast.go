package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"terex/news-collector/internal/domain"
)

// broadcastMigration: chats the userbot advertises in, advertising passes (runs), one send per chat of
// a run with its own invite link, and the userbot's login session (sealed by the caller).
// ad_joins.send_id says which send a join came from, so joins are counted per chat as well as per advert.
const broadcastMigration = `
CREATE TABLE IF NOT EXISTS news_collector.broadcast_chats(
 id bigserial PRIMARY KEY, ref text NOT NULL UNIQUE, title text NOT NULL DEFAULT '',
 keywords text[] NOT NULL DEFAULT '{}', note text NOT NULL DEFAULT '', enabled boolean NOT NULL DEFAULT true,
 cooldown_hours integer NOT NULL DEFAULT 24 CHECK (cooldown_hours BETWEEN 0 AND 8760),
 joined_at timestamptz, last_error text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS news_collector.broadcast_runs(
 id bigserial PRIMARY KEY, name text NOT NULL, status text NOT NULL DEFAULT 'running' CHECK (status IN ('running','paused','done','cancelled')),
 delay_min integer NOT NULL DEFAULT 45 CHECK (delay_min >= 5), delay_max integer NOT NULL DEFAULT 120 CHECK (delay_max >= delay_min),
 next_at timestamptz, started_at timestamptz, finished_at timestamptz, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS news_collector.broadcast_sends(
 id bigserial PRIMARY KEY, run_id bigint NOT NULL REFERENCES news_collector.broadcast_runs(id) ON DELETE CASCADE,
 chat_id bigint NOT NULL REFERENCES news_collector.broadcast_chats(id) ON DELETE CASCADE,
 ad_post_id bigint NOT NULL REFERENCES news_collector.ad_posts(id) ON DELETE CASCADE,
 status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sending','sent','failed','skipped')),
 error text NOT NULL DEFAULT '', invite_link text UNIQUE, message_id bigint, survived boolean,
 checks integer NOT NULL DEFAULT 0, checked_at timestamptz, sent_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (run_id, chat_id));
CREATE INDEX IF NOT EXISTS news_broadcast_sends_status ON news_collector.broadcast_sends(status, run_id);
ALTER TABLE news_collector.ad_joins ADD COLUMN IF NOT EXISTS send_id bigint REFERENCES news_collector.broadcast_sends(id) ON DELETE SET NULL;
CREATE TABLE IF NOT EXISTS news_collector.userbot_session(
 id integer PRIMARY KEY CHECK (id = 1), data bytea NOT NULL, updated_at timestamptz NOT NULL DEFAULT now());
`

// ---- userbot session ----

func (s *Store) UserbotSession(ctx context.Context) ([]byte, error) {
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT data FROM news_collector.userbot_session WHERE id=1`).Scan(&data)
	return data, mapErr(err)
}

func (s *Store) SaveUserbotSession(ctx context.Context, data []byte) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.userbot_session(id,data) VALUES(1,$1)
 ON CONFLICT (id) DO UPDATE SET data=EXCLUDED.data, updated_at=now()`, data)
	return err
}

func (s *Store) DeleteUserbotSession(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM news_collector.userbot_session WHERE id=1`)
	return err
}

// ---- chats ----

const chatCols = `c.id, c.ref, c.title, c.keywords, c.note, c.enabled, c.cooldown_hours, c.joined_at, c.last_error,
 (SELECT count(*) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.status='sent'),
 (SELECT count(*) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.survived IS TRUE),
 (SELECT count(*) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.survived IS FALSE),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends s ON s.id=j.send_id WHERE s.chat_id=c.id),
 (SELECT max(sent_at) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.status='sent'),
 c.created_at`

func scanChat(r pgx.Row) (domain.BroadcastChat, error) {
	var c domain.BroadcastChat
	err := r.Scan(&c.ID, &c.Ref, &c.Title, &c.Keywords, &c.Note, &c.Enabled, &c.CooldownHours, &c.JoinedAt, &c.LastError,
		&c.Sent, &c.Survived, &c.Deleted, &c.Joins, &c.LastSentAt, &c.CreatedAt)
	if c.Keywords == nil {
		c.Keywords = []string{}
	}
	return c, err
}

func (s *Store) BroadcastChats(ctx context.Context) ([]domain.BroadcastChat, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+chatCols+` FROM news_collector.broadcast_chats c ORDER BY c.created_at, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BroadcastChat{}
	for rows.Next() {
		c, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) BroadcastChat(ctx context.Context, id int64) (domain.BroadcastChat, error) {
	c, err := scanChat(s.pool.QueryRow(ctx, `SELECT `+chatCols+` FROM news_collector.broadcast_chats c WHERE c.id=$1`, id))
	return c, mapErr(err)
}

func (s *Store) SaveBroadcastChat(ctx context.Context, c domain.BroadcastChat) (domain.BroadcastChat, error) {
	if c.Keywords == nil {
		c.Keywords = []string{} // a nil slice would be stored as NULL
	}
	if c.ID == 0 {
		err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.broadcast_chats(ref,title,keywords,note,enabled,cooldown_hours)
 VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, c.Ref, c.Title, c.Keywords, c.Note, c.Enabled, c.CooldownHours).Scan(&c.ID)
		if err != nil {
			return c, mapErr(err)
		}
		return s.BroadcastChat(ctx, c.ID)
	}
	// A new reference means another chat: it has to be joined again.
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET
 joined_at = CASE WHEN ref=$2 THEN joined_at ELSE NULL END, ref=$2, title=$3, keywords=$4, note=$5, enabled=$6, cooldown_hours=$7
 WHERE id=$1`, c.ID, c.Ref, c.Title, c.Keywords, c.Note, c.Enabled, c.CooldownHours)
	if err != nil {
		return c, mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return c, domain.ErrNotFound
	}
	return s.BroadcastChat(ctx, c.ID)
}

func (s *Store) DeleteBroadcastChat(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM news_collector.broadcast_chats WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// MarkChatJoined remembers the title Telegram reports and clears the last error.
func (s *Store) MarkChatJoined(ctx context.Context, id int64, title string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET joined_at=COALESCE(joined_at,now()),
 title=CASE WHEN $2<>'' THEN $2 ELSE title END, last_error='' WHERE id=$1`, id, title)
	return err
}

func (s *Store) SetChatError(ctx context.Context, id int64, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET last_error=$2 WHERE id=$1`, id, msg)
	return err
}

// LastChatSend is the time of the latest advert sent into the chat; zero when there was none.
func (s *Store) LastChatSend(ctx context.Context, chatID int64) (time.Time, error) {
	var t *time.Time
	err := s.pool.QueryRow(ctx, `SELECT max(sent_at) FROM news_collector.broadcast_sends WHERE chat_id=$1 AND status='sent'`, chatID).Scan(&t)
	if t == nil {
		return time.Time{}, err
	}
	return *t, err
}

// ---- runs ----

// SendPlan is one planned send of a new run.
type SendPlan struct{ ChatID, AdPostID int64 }

func (s *Store) CreateBroadcastRun(ctx context.Context, r domain.BroadcastRun, plan []SendPlan) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	status := r.Status
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO news_collector.broadcast_runs(name,status,delay_min,delay_max,started_at)
 VALUES($1,$2,$3,$4, CASE WHEN $2='running' THEN now() END) RETURNING id`, r.Name, status, r.DelayMin, r.DelayMax).Scan(&id)
	if err != nil {
		return 0, mapErr(err)
	}
	for _, p := range plan {
		if _, err = tx.Exec(ctx, `INSERT INTO news_collector.broadcast_sends(run_id,chat_id,ad_post_id) VALUES($1,$2,$3)`, id, p.ChatID, p.AdPostID); err != nil {
			return 0, mapErr(err)
		}
	}
	return id, tx.Commit(ctx)
}

const runCols = `r.id, r.name, r.status, r.delay_min, r.delay_max, r.next_at, r.started_at, r.finished_at, r.created_at,
 count(s.id), count(s.id) FILTER (WHERE s.status IN ('queued','sending')), count(s.id) FILTER (WHERE s.status='sent'),
 count(s.id) FILTER (WHERE s.status='failed'), count(s.id) FILTER (WHERE s.status='skipped'),
 count(s.id) FILTER (WHERE s.survived IS TRUE), count(s.id) FILTER (WHERE s.survived IS FALSE),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends x ON x.id=j.send_id WHERE x.run_id=r.id),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends x ON x.id=j.send_id WHERE x.run_id=r.id AND j.left_at IS NULL)`
const runFrom = ` FROM news_collector.broadcast_runs r LEFT JOIN news_collector.broadcast_sends s ON s.run_id=r.id`

func scanRun(r pgx.Row) (domain.BroadcastRun, error) {
	var x domain.BroadcastRun
	err := r.Scan(&x.ID, &x.Name, &x.Status, &x.DelayMin, &x.DelayMax, &x.NextAt, &x.StartedAt, &x.FinishedAt, &x.CreatedAt,
		&x.Total, &x.Queued, &x.Sent, &x.Failed, &x.Skipped, &x.Survived, &x.Deleted, &x.Joins, &x.Active)
	x.Ads = []domain.RunAd{}
	return x, err
}

func (s *Store) BroadcastRuns(ctx context.Context, limit int) ([]domain.BroadcastRun, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+runCols+runFrom+` GROUP BY r.id ORDER BY r.id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	out := []domain.BroadcastRun{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Ads, err = s.runAds(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) BroadcastRun(ctx context.Context, id int64) (domain.BroadcastRun, error) {
	r, err := scanRun(s.pool.QueryRow(ctx, `SELECT `+runCols+runFrom+` WHERE r.id=$1 GROUP BY r.id`, id))
	if err != nil {
		return r, mapErr(err)
	}
	r.Ads, err = s.runAds(ctx, id)
	return r, err
}

func (s *Store) runAds(ctx context.Context, runID int64) ([]domain.RunAd, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.id, p.title, c.title, count(s.id),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends x ON x.id=j.send_id WHERE x.run_id=$1 AND x.ad_post_id=p.id)
 FROM news_collector.broadcast_sends s JOIN news_collector.ad_posts p ON p.id=s.ad_post_id
 JOIN news_collector.channels c ON c.id=p.channel_id WHERE s.run_id=$1 GROUP BY p.id, c.title ORDER BY p.id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.RunAd{}
	for rows.Next() {
		var a domain.RunAd
		if err := rows.Scan(&a.ID, &a.Title, &a.ChannelTitle, &a.Sends, &a.Joins); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SetBroadcastRunStatus(ctx context.Context, id int64, status string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_runs SET status=$2,
 started_at=CASE WHEN $2='running' THEN COALESCE(started_at,now()) ELSE started_at END,
 finished_at=CASE WHEN $2 IN ('done','cancelled') THEN now() ELSE NULL END WHERE id=$1`, id, status)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) SetBroadcastRunNext(ctx context.Context, id int64, at time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_runs SET next_at=$2 WHERE id=$1`, id, at)
	return err
}

// ---- sends ----

const sendCols = `s.id, s.run_id, s.chat_id, c.ref, c.title, s.ad_post_id, p.title, s.status, s.error, COALESCE(s.invite_link,''),
 s.message_id, s.survived, s.checks, s.checked_at, s.sent_at,
 (SELECT count(*) FROM news_collector.ad_joins j WHERE j.send_id=s.id), s.created_at`
const sendFrom = ` FROM news_collector.broadcast_sends s JOIN news_collector.broadcast_chats c ON c.id=s.chat_id
 JOIN news_collector.ad_posts p ON p.id=s.ad_post_id`

func scanSend(r pgx.Row) (domain.BroadcastSend, error) {
	var x domain.BroadcastSend
	err := r.Scan(&x.ID, &x.RunID, &x.ChatID, &x.ChatRef, &x.ChatTitle, &x.AdPostID, &x.AdTitle, &x.Status, &x.Error, &x.InviteLink,
		&x.MessageID, &x.Survived, &x.Checks, &x.CheckedAt, &x.SentAt, &x.Joins, &x.CreatedAt)
	return x, err
}

func (s *Store) collectSends(rows pgx.Rows, err error) ([]domain.BroadcastSend, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.BroadcastSend{}
	for rows.Next() {
		x, err := scanSend(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) BroadcastSends(ctx context.Context, runID int64) ([]domain.BroadcastSend, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sendCols+sendFrom+` WHERE s.run_id=$1 ORDER BY s.id`, runID)
	return s.collectSends(rows, err)
}

func (s *Store) BroadcastSend(ctx context.Context, id int64) (domain.BroadcastSend, error) {
	x, err := scanSend(s.pool.QueryRow(ctx, `SELECT `+sendCols+sendFrom+` WHERE s.id=$1`, id))
	return x, mapErr(err)
}

// ClaimBroadcastSend takes the next queued send of a running run whose pause is over and marks it
// 'sending'. ok is false when there is nothing to do.
func (s *Store) ClaimBroadcastSend(ctx context.Context, now time.Time) (domain.BroadcastSend, domain.BroadcastRun, bool, error) {
	var id, runID int64
	err := s.pool.QueryRow(ctx, `UPDATE news_collector.broadcast_sends SET status='sending' WHERE id=(
 SELECT s.id FROM news_collector.broadcast_sends s JOIN news_collector.broadcast_runs r ON r.id=s.run_id
 WHERE s.status='queued' AND r.status='running' AND (r.next_at IS NULL OR r.next_at<=$1)
 ORDER BY r.id, s.id LIMIT 1 FOR UPDATE OF s SKIP LOCKED) RETURNING id, run_id`, now).Scan(&id, &runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BroadcastSend{}, domain.BroadcastRun{}, false, nil
	}
	if err != nil {
		return domain.BroadcastSend{}, domain.BroadcastRun{}, false, err
	}
	send, err := s.BroadcastSend(ctx, id)
	if err != nil {
		return send, domain.BroadcastRun{}, false, err
	}
	run, err := s.BroadcastRun(ctx, runID)
	return send, run, err == nil, err
}

// RecoverBroadcastSends turns sends interrupted by a restart into failures: the message may or may not
// have gone out, and sending it again could post it twice.
func (s *Store) RecoverBroadcastSends(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='failed', error='interrupted by a restart, check the chat before retrying' WHERE status='sending'`)
	return tag.RowsAffected(), err
}

func (s *Store) MarkSendSent(ctx context.Context, id int64, messageID int64, link string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='sent', error='', message_id=$2, invite_link=$3, sent_at=now() WHERE id=$1`, id, messageID, link)
	return err
}

// SetSendLink stores the invite link before the message goes out, so a join through it is never orphaned.
func (s *Store) SetSendLink(ctx context.Context, id int64, link string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET invite_link=$2 WHERE id=$1`, id, link)
	return err
}

func (s *Store) MarkSendEnded(ctx context.Context, id int64, status, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status=$2, error=$3 WHERE id=$1`, id, status, msg)
	return err
}

func (s *Store) RequeueSend(ctx context.Context, id int64, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='queued', error=$2 WHERE id=$1`, id, msg)
	return err
}

// RetryBroadcastSends puts the failed sends of a run back in the queue.
func (s *Store) RetryBroadcastSends(ctx context.Context, runID int64) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='queued', error='' WHERE run_id=$1 AND status='failed' AND message_id IS NULL`, runID)
	return tag.RowsAffected(), err
}

// SkipQueuedSends marks what is left of a cancelled run.
func (s *Store) SkipQueuedSends(ctx context.Context, runID int64, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='skipped', error=$2 WHERE run_id=$1 AND status='queued'`, runID, msg)
	return err
}

// FinishRunIfDone closes a running run that has nothing left to send.
func (s *Store) FinishRunIfDone(ctx context.Context, runID int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_runs SET status='done', finished_at=now()
 WHERE id=$1 AND status='running' AND NOT EXISTS (SELECT 1 FROM news_collector.broadcast_sends WHERE run_id=$1 AND status IN ('queued','sending'))`, runID)
	return tag.RowsAffected() > 0, err
}

// SendsToCheck lists sent adverts due for a "was it deleted?" check: the first one shortly after the post
// (moderators and bots act fast), the second after a while.
func (s *Store) SendsToCheck(ctx context.Context, first, second time.Duration, limit int) ([]domain.BroadcastSend, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sendCols+sendFrom+` WHERE s.status='sent' AND s.message_id IS NOT NULL AND s.survived IS DISTINCT FROM FALSE AND (
 (s.checks=0 AND s.sent_at <= now() - make_interval(secs => $1)) OR (s.checks=1 AND s.sent_at <= now() - make_interval(secs => $2)))
 ORDER BY s.sent_at LIMIT $3`, first.Seconds(), second.Seconds(), limit)
	return s.collectSends(rows, err)
}

func (s *Store) SaveSendCheck(ctx context.Context, id int64, survived bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET survived=$2, checks=checks+1, checked_at=now() WHERE id=$1`, id, survived)
	return err
}

// SkipSendCheck gives up on a check that cannot be made (the chat is gone, we were kicked), so it is
// not retried every few seconds.
func (s *Store) SkipSendCheck(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET checks=checks+1, checked_at=now() WHERE id=$1`, id)
	return err
}
