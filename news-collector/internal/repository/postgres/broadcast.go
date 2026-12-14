package postgres

import (
	"context"
	"errors"
	"fmt"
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
 cooldown_hours integer NOT NULL DEFAULT 3 CHECK (cooldown_hours BETWEEN 0 AND 8760),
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
CREATE INDEX IF NOT EXISTS news_ad_joins_send ON news_collector.ad_joins(send_id) WHERE send_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS news_collector.userbot_session(
 id integer PRIMARY KEY CONSTRAINT userbot_slot_positive CHECK (id > 0), data bytea NOT NULL, updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS news_collector.userbot_settings(
 slot integer PRIMARY KEY CHECK(slot>0), sealed bytea, paused boolean NOT NULL DEFAULT false);
CREATE TABLE IF NOT EXISTS news_collector.userbot_pool(
 singleton boolean PRIMARY KEY CHECK(singleton), slot_count integer NOT NULL CHECK(slot_count > 0));
`

// ---- userbot session ----

func (s *Store) InitUserbotSlots(ctx context.Context, initial int) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `INSERT INTO news_collector.userbot_pool(singleton, slot_count)
 SELECT true, greatest($1, coalesce(max(id), 0)) FROM news_collector.userbot_session
 ON CONFLICT(singleton) DO UPDATE SET slot_count=greatest(userbot_pool.slot_count, excluded.slot_count)
 RETURNING slot_count`, initial).Scan(&count)
	return count, err
}

// AllocateUserbotSlot stores an imported session together with its slot, if one was supplied.
func (s *Store) AllocateUserbotSlot(ctx context.Context, sealed, proxy []byte, paused bool) (int, error) {
	var id int
	err := s.pool.QueryRow(ctx, `WITH allocated AS (
 UPDATE news_collector.userbot_pool SET slot_count=slot_count+1 WHERE singleton RETURNING slot_count
 ), imported AS (
 INSERT INTO news_collector.userbot_session(id,data)
 SELECT slot_count,$1::bytea FROM allocated WHERE $1::bytea IS NOT NULL
 ), configured AS (
 INSERT INTO news_collector.userbot_settings(slot,sealed,paused)
 SELECT slot_count,$2::bytea,$3 FROM allocated
 )
 SELECT slot_count FROM allocated`, sealed, proxy, paused).Scan(&id)
	return id, err
}

func (s *Store) UserbotSettings(ctx context.Context, slot int) ([]byte, bool, error) {
	var data []byte
	var paused bool
	err := s.pool.QueryRow(ctx, `SELECT sealed,paused FROM news_collector.userbot_settings WHERE slot=$1`, slot).Scan(&data, &paused)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	return data, paused, err
}

func (s *Store) SetUserbotProxy(ctx context.Context, slot int, data []byte) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.userbot_settings(slot,sealed) VALUES($1,$2)
 ON CONFLICT(slot) DO UPDATE SET sealed=excluded.sealed`, slot, data)
	return err
}

func (s *Store) SetUserbotPaused(ctx context.Context, slot int, paused bool) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.userbot_settings(slot,paused) VALUES($1,$2)
 ON CONFLICT(slot) DO UPDATE SET paused=excluded.paused`, slot, paused)
	return err
}

func (s *Store) UserbotSession(ctx context.Context, slot int) ([]byte, error) {
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT data FROM news_collector.userbot_session WHERE id=$1`, slot).Scan(&data)
	return data, mapErr(err)
}

func (s *Store) SaveUserbotSession(ctx context.Context, slot int, data []byte) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.userbot_session(id,data) VALUES($1,$2)
 ON CONFLICT (id) DO UPDATE SET data=EXCLUDED.data, updated_at=now()`, slot, data)
	return err
}

func (s *Store) DeleteUserbotSession(ctx context.Context, slot int) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM news_collector.userbot_session WHERE id=$1`, slot)
	return err
}

// ---- chats ----

const chatCols = `c.id, c.ref, c.title, c.keywords, c.note, c.enabled, c.cooldown_hours, c.joined_at, c.last_error,
 (SELECT count(*) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.status='sent'),
 (SELECT count(*) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.survived IS TRUE),
 (SELECT count(*) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.survived IS FALSE),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends s ON s.id=j.send_id WHERE s.chat_id=c.id),
 (SELECT max(sent_at) FROM news_collector.broadcast_sends s WHERE s.chat_id=c.id AND s.status='sent'),
 (SELECT count(DISTINCT userbot_id) FROM news_collector.broadcast_sends WHERE chat_id=c.id AND membership_denied),
 c.created_at,c.all_channels,c.subscription_moderator_id,c.rules_url,c.blacklisted_at,c.blacklist_reason,ARRAY(
 SELECT m.channel_id FROM news_collector.broadcast_chat_channels m WHERE m.chat_id=c.id ORDER BY m.channel_id),c.telegram_id`

func scanChat(r pgx.Row) (domain.BroadcastChat, error) {
	var c domain.BroadcastChat
	err := r.Scan(&c.ID, &c.Ref, &c.Title, &c.Keywords, &c.Note, &c.Enabled, &c.CooldownHours, &c.JoinedAt, &c.LastError,
		&c.Sent, &c.Survived, &c.Deleted, &c.Joins, &c.LastSentAt, &c.RestrictedAccounts, &c.CreatedAt, &c.AllChannels, &c.ModeratorID, &c.RulesURL,
		&c.BlacklistedAt, &c.BlacklistReason, &c.ChannelIDs, &c.TelegramID)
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return c, err
	}
	defer tx.Rollback(ctx)
	if c.ID == 0 {
		if err = lockChatRef(ctx, tx, c.Ref); err != nil {
			return c, err
		}
		if _, err = chatIDByRef(ctx, tx, c.Ref, nil); !errors.Is(err, pgx.ErrNoRows) {
			if err == nil {
				err = domain.ErrConflict
			}
			return c, err
		}
		err = tx.QueryRow(ctx, `INSERT INTO news_collector.broadcast_chats(ref,title,keywords,note,enabled,cooldown_hours,all_channels,subscription_moderator_id,rules_url)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, c.Ref, c.Title, c.Keywords, c.Note, c.Enabled, c.CooldownHours, c.AllChannels, c.ModeratorID, c.RulesURL).Scan(&c.ID)
		if err != nil {
			return c, mapErr(err)
		}
	} else {
		// A chat is a stable destination. A different reference must be added as a new chat.
		tag, err := tx.Exec(ctx, `UPDATE news_collector.broadcast_chats SET
 title=$3,keywords=$4,note=$5,enabled=$6,cooldown_hours=$7,all_channels=$8,subscription_moderator_id=$9,rules_url=$10
 WHERE id=$1 AND ref=$2`, c.ID, c.Ref, c.Title, c.Keywords, c.Note, c.Enabled, c.CooldownHours, c.AllChannels, c.ModeratorID, c.RulesURL)
		if err != nil {
			return c, mapErr(err)
		}
		if tag.RowsAffected() == 0 {
			return c, fmt.Errorf("%w: the chat reference cannot be changed", domain.ErrConflict)
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM news_collector.broadcast_chat_channels WHERE chat_id=$1`, c.ID); err != nil {
		return c, err
	}
	if err = addChatChannels(ctx, tx, c.ID, c.ChannelIDs); err != nil {
		return c, err
	}
	if err = tx.Commit(ctx); err != nil {
		return c, err
	}
	return s.BroadcastChat(ctx, c.ID)
}

func (s *Store) DeleteBroadcastChat(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM news_collector.broadcast_chats c WHERE id=$1
 AND NOT EXISTS (SELECT FROM news_collector.broadcast_sends x WHERE x.chat_id=c.id)`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM news_collector.broadcast_chats WHERE id=$1)`, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("%w: chat has broadcast history; disable it instead", domain.ErrConflict)
		}
		return domain.ErrNotFound
	}
	return nil
}

// MarkChatJoined records the authenticated Telegram destination when it is a supergroup.
func (s *Store) MarkChatJoined(ctx context.Context, id int64, title string, groupID int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET joined_at=COALESCE(joined_at,now()),
 title=CASE WHEN $2<>'' THEN $2 ELSE title END, last_error='',telegram_id=COALESCE(telegram_id,NULLIF($3::bigint,0))
 WHERE id=$1 AND (telegram_id IS NULL OR telegram_id=$3)`, id, title, groupID)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) SetChatError(ctx context.Context, id int64, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET last_error=$2 WHERE id=$1`, id, msg)
	return err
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
	err = tx.QueryRow(ctx, `INSERT INTO news_collector.broadcast_runs(name,status,delay_min,delay_max,started_at,channel_id,repeat_hours,repeat_at,include_new_chats)
 VALUES($1,$2,$3,$4,CASE WHEN $2='running' THEN now() END,$5,$6,
 CASE WHEN $6>0 THEN now()+make_interval(hours=>$6) END,$7) RETURNING id`,
		r.Name, status, r.DelayMin, r.DelayMax, r.ChannelID, r.RepeatHours, r.IncludeNewChats).Scan(&id)
	if err != nil {
		return 0, mapErr(err)
	}
	for _, p := range plan {
		tag, err := tx.Exec(ctx, `INSERT INTO news_collector.broadcast_sends(run_id,chat_id,ad_post_id)
 SELECT $1,c.id,a.id FROM news_collector.broadcast_chats c CROSS JOIN news_collector.ad_posts a
 WHERE c.id=$2 AND a.id=$3 AND c.enabled AND c.blacklisted_at IS NULL AND a.status<>'revoked' AND a.channel_id=$4
 AND (c.all_channels OR EXISTS(SELECT FROM news_collector.broadcast_chat_channels WHERE chat_id=c.id AND channel_id=$4))`,
			id, p.ChatID, p.AdPostID, r.ChannelID)
		if err != nil {
			return 0, mapErr(err)
		}
		if tag.RowsAffected() != 1 {
			return 0, fmt.Errorf("%w: a recipient or ad is no longer eligible", domain.ErrConflict)
		}
	}
	return id, tx.Commit(ctx)
}

const runCols = `r.id, r.name, CASE WHEN r.status='campaign' THEN 'running' ELSE r.status END, r.delay_min, r.delay_max, r.next_at, r.started_at, r.finished_at, r.created_at,
 count(s.id), count(s.id) FILTER (WHERE s.status IN ('queued','sending')), count(s.id) FILTER (WHERE s.status='sent'),
 count(s.id) FILTER (WHERE s.status='failed'), count(s.id) FILTER (WHERE s.status='skipped'), count(s.id) FILTER (WHERE s.status='awaiting_join'),
 count(s.id) FILTER (WHERE s.survived IS TRUE), count(s.id) FILTER (WHERE s.survived IS FALSE),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends x ON x.id=j.send_id WHERE x.run_id=r.id),
 (SELECT count(*) FROM news_collector.ad_joins j JOIN news_collector.broadcast_sends x ON x.id=j.send_id WHERE x.run_id=r.id AND j.left_at IS NULL),
 r.channel_id,r.repeat_hours,r.repeat_at,r.repeat_parent_id,r.include_new_chats,r.campaign_channel_id`
const runFrom = ` FROM news_collector.broadcast_runs r LEFT JOIN news_collector.broadcast_sends s ON s.run_id=r.id`

func scanRun(r pgx.Row) (domain.BroadcastRun, error) {
	var x domain.BroadcastRun
	err := r.Scan(&x.ID, &x.Name, &x.Status, &x.DelayMin, &x.DelayMax, &x.NextAt, &x.StartedAt, &x.FinishedAt, &x.CreatedAt,
		&x.Total, &x.Queued, &x.Sent, &x.Failed, &x.Skipped, &x.AwaitingJoin, &x.Survived, &x.Deleted, &x.Joins, &x.Active, &x.ChannelID,
		&x.RepeatHours, &x.RepeatAt, &x.RepeatParentID, &x.IncludeNewChats, &x.CampaignChannelID)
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
	rows, err := s.pool.Query(ctx, `SELECT p.id, p.channel_id, p.title, c.title, count(s.id),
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
		if err := rows.Scan(&a.ID, &a.ChannelID, &a.Title, &a.ChannelTitle, &a.Sends, &a.Joins); err != nil {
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

// ---- sends ----

// The UI and the mutation must use the same eligibility rules.
const retryableSend = `s.status='failed' AND s.message_id IS NULL AND s.first_message_id IS NULL
 AND NOT s.membership_denied AND s.error NOT LIKE 'join:%INVITE_REQUEST_SENT%'
 AND EXISTS (SELECT 1 FROM news_collector.broadcast_chats dest WHERE dest.id=s.chat_id AND dest.enabled AND dest.blacklisted_at IS NULL)
 AND NOT s.uncertain AND NOT s.subscription_retried AND s.subscription_channel_id IS NULL AND s.subscription_account_id IS NULL`

const sendCols = `s.id, s.run_id, s.chat_id, c.ref, c.title, s.ad_post_id, p.title, s.status, s.error, COALESCE(s.invite_link,''),
 s.message_id, s.survived, s.checks, s.checked_at, s.sent_at,
 (SELECT count(*) FROM news_collector.ad_joins j WHERE j.send_id=s.id), s.created_at,
 s.first_message_id,s.subscription_channel_id,s.subscription_state,s.subscription_note,s.subscription_retried,s.uncertain,s.userbot_id,COALESCE(s.processed_at,s.sent_at),s.moderator_checked,s.membership_denied,(` + retryableSend + `)`
const sendFrom = ` FROM news_collector.broadcast_sends s JOIN news_collector.broadcast_chats c ON c.id=s.chat_id
 JOIN news_collector.ad_posts p ON p.id=s.ad_post_id`

func scanSend(r pgx.Row) (domain.BroadcastSend, error) {
	var x domain.BroadcastSend
	err := r.Scan(&x.ID, &x.RunID, &x.ChatID, &x.ChatRef, &x.ChatTitle, &x.AdPostID, &x.AdTitle, &x.Status, &x.Error, &x.InviteLink,
		&x.MessageID, &x.Survived, &x.Checks, &x.CheckedAt, &x.SentAt, &x.Joins, &x.CreatedAt,
		&x.FirstMessageID, &x.SubscriptionChannelID, &x.SubscriptionState, &x.SubscriptionNote, &x.SubscriptionRetried, &x.Uncertain, &x.UserbotID, &x.ProcessedAt, &x.ModeratorChecked, &x.MembershipDenied, &x.Retryable)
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

// ClaimBroadcastSend assigns one eligible send. Workers skip locked sends and their chats.
func (s *Store) ClaimBroadcastSend(ctx context.Context, now time.Time, userID int64) (domain.BroadcastSend, domain.BroadcastRun, bool, error) {
	var send domain.BroadcastSend
	var run domain.BroadcastRun
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return send, run, false, err
	}
	defer tx.Rollback(ctx)

	var id int64
	err = tx.QueryRow(ctx, `WITH turns AS (
 SELECT COALESCE(channel_id,0) AS channel,max(dispatch_order) AS turn
 FROM news_collector.broadcast_runs WHERE status IN ('running','campaign') GROUP BY COALESCE(channel_id,0)
 )
 SELECT s.id FROM news_collector.broadcast_sends s
 JOIN news_collector.broadcast_runs r ON r.id=s.run_id
 JOIN turns t ON t.channel=COALESCE(r.channel_id,0)
 JOIN news_collector.broadcast_chats c ON c.id=s.chat_id
 LEFT JOIN news_collector.broadcast_join_requests j ON j.chat_id=s.chat_id AND j.userbot_id=$2
 WHERE s.status='queued' AND r.status IN ('running','campaign') AND (s.userbot_id IS NULL OR s.userbot_id=$2)
 AND NOT EXISTS (SELECT FROM news_collector.userbot_waits WHERE user_id=$2 AND ready_at>$1)
 AND NOT EXISTS (SELECT FROM news_collector.broadcast_sends active WHERE active.chat_id=s.chat_id AND active.status='sending')
 ORDER BY j.chat_id IS NOT NULL,s.userbot_id IS NULL,t.turn,r.dispatch_order,r.id,s.id LIMIT 1 FOR UPDATE OF s,c SKIP LOCKED`, now, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return send, run, false, nil
	}
	if err != nil {
		return send, run, false, err
	}

	// Re-read the active sends after taking the chat lock. The initial SELECT may have started
	// before a different worker committed its claim for this chat.
	err = tx.QueryRow(ctx, `UPDATE news_collector.broadcast_sends s SET status='sending',userbot_id=$2
 FROM news_collector.broadcast_runs r WHERE s.id=$1 AND r.id=s.run_id AND r.status IN ('running','campaign')
 AND NOT EXISTS (SELECT FROM news_collector.broadcast_sends active WHERE active.chat_id=s.chat_id AND active.status='sending')
 RETURNING r.id,r.channel_id,r.delay_min,r.delay_max,r.campaign_channel_id`, id, userID).Scan(&run.ID, &run.ChannelID, &run.DelayMin, &run.DelayMax, &run.CampaignChannelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return send, run, false, nil
	}
	if err != nil {
		return send, run, false, err
	}
	send, err = scanSend(tx.QueryRow(ctx, `SELECT `+sendCols+sendFrom+` WHERE s.id=$1`, id))
	if err != nil {
		return send, run, false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE news_collector.broadcast_runs
 SET dispatch_order=nextval('news_collector.broadcast_dispatch_order') WHERE id=$1`, run.ID); err != nil {
		return send, run, false, err
	}
	err = tx.Commit(ctx)
	return send, run, err == nil, err
}

func (s *Store) UserbotDelayed(ctx context.Context, userID int64, now time.Time) (bool, error) {
	var delayed bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM news_collector.userbot_waits WHERE user_id=$1 AND ready_at>$2)`, userID, now).Scan(&delayed)
	return delayed, err
}

func (s *Store) DelayUserbot(ctx context.Context, userID int64, until time.Time, reason string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.userbot_waits(user_id,ready_at,reason) VALUES($1,$2,COALESCE(NULLIF($3,''),'telegram'))
 ON CONFLICT(user_id) DO UPDATE SET ready_at=EXCLUDED.ready_at,
 reason=CASE WHEN $3='' AND userbot_waits.ready_at>now() AND userbot_waits.reason='bot_api'
             THEN userbot_waits.reason ELSE EXCLUDED.reason END
 WHERE userbot_waits.ready_at<=EXCLUDED.ready_at`, userID, until, reason)
	return err
}

// RecoverBroadcastSends turns sends interrupted by a restart into failures: the message may or may not
// have gone out, and sending it again could post it twice.
func (s *Store) RecoverBroadcastSends(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='failed', uncertain=true, processed_at=now(), error='interrupted by a restart, check the chat before retrying' WHERE status='sending'`)
	return tag.RowsAffected(), err
}

func (s *Store) MarkSendSent(ctx context.Context, id int64, messageID int64, link string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='sent', error='', message_id=$2, invite_link=$3, sent_at=now(), processed_at=now() WHERE id=$1`, id, messageID, link)
	return err
}

// SetSendLink stores the invite link before the message goes out, so a join through it is never orphaned.
func (s *Store) SetSendLink(ctx context.Context, id int64, link string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET invite_link=$2 WHERE id=$1`, id, link)
	return err
}

func (s *Store) MarkSendEnded(ctx context.Context, id int64, status, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status=$2, error=$3, processed_at=now() WHERE id=$1`, id, status, msg)
	return err
}

func (s *Store) MembershipDenied(ctx context.Context, chatID, userID int64) (bool, error) {
	var denied bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM news_collector.broadcast_sends
 WHERE chat_id=$1 AND userbot_id=$2 AND membership_denied)`, chatID, userID).Scan(&denied)
	return denied, err
}

func (s *Store) MarkMembershipDenied(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends
 SET status='failed', membership_denied=true, error='USER_BANNED_IN_CHANNEL',processed_at=now()
 WHERE id=$1 AND status='sending'`, id)
	return err
}

func (s *Store) BlacklistRejectedSend(ctx context.Context, id int64, reason string) error {
	_, err := s.pool.Exec(ctx, `WITH rejected AS (
 UPDATE news_collector.broadcast_sends SET status='failed',error=$2,processed_at=now()
 WHERE id=$1 AND status='sending' RETURNING chat_id
 ) UPDATE news_collector.broadcast_chats c SET blacklisted_at=now(),blacklist_reason=$2
 FROM rejected WHERE c.id=rejected.chat_id AND c.blacklisted_at IS NULL`, id, reason)
	return err
}

func (s *Store) RestoreBlacklistedChat(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET blacklisted_at=NULL,blacklist_reason=''
 WHERE id=$1 AND blacklisted_at IS NOT NULL`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) RequeueSend(ctx context.Context, id int64, msg string) error {
	_, err := s.pool.Exec(ctx, `WITH owning_run AS (
 SELECT r.status FROM news_collector.broadcast_runs r
 JOIN news_collector.broadcast_sends s ON s.run_id=r.id WHERE s.id=$1 FOR SHARE OF r
 )
 UPDATE news_collector.broadcast_sends s
 SET status=CASE WHEN r.status='cancelled' THEN 'skipped' ELSE 'queued' END,
     error=CASE WHEN r.status='cancelled' THEN 'run cancelled' ELSE $2 END
 FROM owning_run r WHERE s.id=$1 AND s.status='sending'`, id, msg)
	return err
}

// RetryBroadcastSends puts the failed sends of a run back in the queue.
func (s *Store) RetryBroadcastSends(ctx context.Context, runID int64) (int64, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends s SET status='queued', error='', processed_at=NULL
 WHERE run_id=$1 AND `+retryableSend, runID)
	return tag.RowsAffected(), err
}

// SkipQueuedSends marks what is left of a cancelled run.
func (s *Store) SkipQueuedSends(ctx context.Context, runID int64, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET status='skipped', error=$2 WHERE run_id=$1 AND status IN ('queued','awaiting_join')`, runID, msg)
	return err
}

// FinishRunIfDone closes a running run that has nothing left to send.
func (s *Store) FinishRunIfDone(ctx context.Context, runID int64) (bool, error) {
	var done bool
	err := s.pool.QueryRow(ctx, `WITH finished AS (
 UPDATE news_collector.broadcast_runs SET status='done', finished_at=now(),
 repeat_at=CASE WHEN repeat_hours>0 THEN greatest(repeat_at,now()+make_interval(hours=>repeat_hours)) END
 WHERE id=$1 AND status IN ('running','campaign') AND NOT EXISTS (SELECT 1 FROM news_collector.broadcast_sends WHERE run_id=$1 AND status IN ('queued','sending','awaiting_join'))
 RETURNING id,repeat_parent_id,finished_at
 ), rescheduled AS (
 UPDATE news_collector.broadcast_runs parent
 SET repeat_at=greatest(parent.repeat_at,f.finished_at+make_interval(hours=>parent.repeat_hours))
 FROM finished f WHERE parent.id=f.repeat_parent_id AND parent.repeat_hours>0
 )
 SELECT EXISTS(SELECT FROM finished)`, runID).Scan(&done)
	return done, err
}

// SendsToCheck lists sent adverts due for a "was it deleted?" check: the first one shortly after the post
// (moderators and bots act fast), the second after a while.
func (s *Store) SendsToCheck(ctx context.Context, first, second time.Duration, limit int, accountIDs []int64, legacyReady bool) ([]domain.BroadcastSend, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sendCols+sendFrom+` WHERE s.status='sent' AND s.message_id IS NOT NULL AND s.survived IS DISTINCT FROM FALSE AND (
 (s.checks=0 AND s.sent_at <= now() - make_interval(secs => $1)) OR (s.checks=1 AND s.sent_at <= now() - make_interval(secs => $2)))
 AND (s.userbot_id=ANY($4::bigint[]) OR (s.userbot_id IS NULL AND $5))
 ORDER BY s.sent_at LIMIT $3`, first.Seconds(), second.Seconds(), limit, accountIDs, legacyReady)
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
