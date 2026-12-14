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

const discoveryMigration = `
DO $$ BEGIN
 IF (SELECT column_default FROM information_schema.columns WHERE table_schema='news_collector'
 AND table_name='broadcast_chats' AND column_name='cooldown_hours') = '24' THEN
  ALTER TABLE news_collector.broadcast_chats ALTER COLUMN cooldown_hours SET DEFAULT 3;
  UPDATE news_collector.broadcast_chats SET cooldown_hours=3 WHERE cooldown_hours=24;
 END IF;
END $$;
ALTER TABLE news_collector.userbot_session DROP CONSTRAINT IF EXISTS userbot_session_id_check;
CREATE TABLE IF NOT EXISTS news_collector.userbot_waits(user_id bigint PRIMARY KEY, ready_at timestamptz NOT NULL);
ALTER TABLE news_collector.broadcast_sends ADD COLUMN IF NOT EXISTS userbot_id bigint;
ALTER TABLE news_collector.broadcast_sends ADD COLUMN IF NOT EXISTS processed_at timestamptz;
ALTER TABLE news_collector.broadcast_sends ADD COLUMN IF NOT EXISTS moderator_checked boolean NOT NULL DEFAULT false;
ALTER TABLE news_collector.userbot_waits ADD COLUMN IF NOT EXISTS reason text NOT NULL DEFAULT 'pace';
CREATE SEQUENCE IF NOT EXISTS news_collector.broadcast_dispatch_order;
ALTER TABLE news_collector.broadcast_runs
 ADD COLUMN IF NOT EXISTS include_new_chats boolean NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS dispatch_order bigint NOT NULL DEFAULT 0,
 ADD COLUMN IF NOT EXISTS repeat_hours integer NOT NULL DEFAULT 0,
 ADD COLUMN IF NOT EXISTS repeat_at timestamptz,
 ADD COLUMN IF NOT EXISTS repeat_parent_id bigint REFERENCES news_collector.broadcast_runs(id);
ALTER TABLE news_collector.broadcast_chats ADD COLUMN IF NOT EXISTS all_channels boolean NOT NULL DEFAULT true;
ALTER TABLE news_collector.broadcast_chats ALTER COLUMN all_channels SET DEFAULT false;
ALTER TABLE news_collector.broadcast_chats ADD COLUMN IF NOT EXISTS subscription_moderator_id bigint NOT NULL DEFAULT 0;
ALTER TABLE news_collector.broadcast_chats ADD COLUMN IF NOT EXISTS blacklisted_at timestamptz;
ALTER TABLE news_collector.broadcast_chats ADD COLUMN IF NOT EXISTS blacklist_reason text NOT NULL DEFAULT '';
ALTER TABLE news_collector.broadcast_chats ADD COLUMN IF NOT EXISTS rules_url text NOT NULL DEFAULT '';
ALTER TABLE news_collector.broadcast_chats ADD COLUMN IF NOT EXISTS telegram_id bigint;
CREATE UNIQUE INDEX IF NOT EXISTS news_broadcast_chats_telegram_id ON news_collector.broadcast_chats(telegram_id);
ALTER TABLE news_collector.broadcast_runs ADD COLUMN IF NOT EXISTS channel_id bigint REFERENCES news_collector.channels(id) ON DELETE SET NULL;
ALTER TABLE news_collector.broadcast_sends
 ADD COLUMN IF NOT EXISTS first_message_id bigint,
 ADD COLUMN IF NOT EXISTS subscription_channel_id bigint,
 ADD COLUMN IF NOT EXISTS subscription_state text NOT NULL DEFAULT '',
 ADD COLUMN IF NOT EXISTS subscription_note text NOT NULL DEFAULT '',
 ADD COLUMN IF NOT EXISTS subscription_account_id bigint,
 ADD COLUMN IF NOT EXISTS subscription_reserved_at timestamptz,
 ADD COLUMN IF NOT EXISTS subscription_retried boolean NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS uncertain boolean NOT NULL DEFAULT false;
DO $$ BEGIN
 IF NOT EXISTS (SELECT FROM information_schema.columns WHERE table_schema='news_collector'
 AND table_name='broadcast_sends' AND column_name='membership_denied') THEN
  ALTER TABLE news_collector.broadcast_sends ADD COLUMN membership_denied boolean NOT NULL DEFAULT false;
  UPDATE news_collector.broadcast_sends SET membership_denied=true
  WHERE status='failed' AND (strpos(error,'USER_BANNED_IN_CHANNEL')>0 OR
   rtrim(error,'.')='Telegram запретил отправку сообщения в этот чат');
  UPDATE news_collector.broadcast_chats SET blacklisted_at=NULL,blacklist_reason=''
  WHERE blacklisted_at IS NOT NULL AND (strpos(blacklist_reason,'USER_BANNED_IN_CHANNEL')>0 OR
   rtrim(blacklist_reason,'.')='Telegram запретил отправку сообщения в этот чат');
 END IF;
END $$;
CREATE INDEX IF NOT EXISTS broadcast_denied_pair ON news_collector.broadcast_sends(chat_id,userbot_id) WHERE membership_denied;
CREATE INDEX IF NOT EXISTS news_broadcast_sends_chat ON news_collector.broadcast_sends(chat_id);
CREATE TABLE IF NOT EXISTS news_collector.broadcast_chat_channels(
 chat_id bigint NOT NULL REFERENCES news_collector.broadcast_chats(id) ON DELETE CASCADE,
 channel_id bigint NOT NULL REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 PRIMARY KEY(chat_id,channel_id));
CREATE TABLE IF NOT EXISTS news_collector.chat_search_profiles(
 channel_id bigint PRIMARY KEY REFERENCES news_collector.channels(id) ON DELETE CASCADE,
 phrases text[] NOT NULL, language text NOT NULL, enabled boolean NOT NULL, interval_days integer NOT NULL,
 next_at timestamptz);
CREATE TABLE IF NOT EXISTS news_collector.chat_search_jobs(
 id bigserial PRIMARY KEY, channel_id bigint NOT NULL REFERENCES news_collector.chat_search_profiles(channel_id) ON DELETE CASCADE,
 status text NOT NULL DEFAULT 'queued', provider text NOT NULL DEFAULT '', requested_at timestamptz NOT NULL,
 started_at timestamptz, finished_at timestamptz, requests integer NOT NULL DEFAULT 0,
 added integer NOT NULL DEFAULT 0, error text NOT NULL DEFAULT '');
CREATE UNIQUE INDEX IF NOT EXISTS news_chat_search_one_job ON news_collector.chat_search_jobs(channel_id)
 WHERE status IN ('queued','running');
CREATE TABLE IF NOT EXISTS news_collector.chat_search_targets(
 id bigserial PRIMARY KEY, ref text NOT NULL UNIQUE, telegram_id bigint UNIQUE, title text NOT NULL DEFAULT '');
ALTER TABLE news_collector.chat_search_targets ADD COLUMN IF NOT EXISTS member_count bigint CHECK (member_count > 0);
CREATE TABLE IF NOT EXISTS news_collector.chat_search_findings(
 target_id bigint NOT NULL REFERENCES news_collector.chat_search_targets(id) ON DELETE CASCADE,
 channel_id bigint NOT NULL REFERENCES news_collector.channels(id) ON DELETE CASCADE, source text NOT NULL,
 source_url text NOT NULL DEFAULT '', phrases text[] NOT NULL DEFAULT '{}', found_at timestamptz NOT NULL,
 status text NOT NULL DEFAULT 'pending', rules text NOT NULL DEFAULT '', rules_url text NOT NULL DEFAULT '',
 PRIMARY KEY(target_id,channel_id));
ALTER TABLE news_collector.chat_search_findings ADD COLUMN IF NOT EXISTS reviewed_at timestamptz;
CREATE INDEX IF NOT EXISTS news_finding_approved_at ON news_collector.chat_search_findings(channel_id,reviewed_at)
 WHERE status='approved';
CREATE TABLE IF NOT EXISTS news_collector.chat_search_cooldowns(
 provider text PRIMARY KEY, until_at timestamptz NOT NULL);
`

func (s *Store) CanSendBroadcast(ctx context.Context, id int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT ((r.status='running' AND r.campaign_channel_id IS NULL) OR (r.status='campaign' AND r.campaign_channel_id IS NOT NULL)) AND s.status='sending' AND c.enabled AND c.blacklisted_at IS NULL AND a.status<>'revoked'
 AND (r.channel_id IS NULL OR r.channel_id=a.channel_id)
 AND ((r.campaign_channel_id IS NULL AND (c.all_channels OR EXISTS(SELECT FROM news_collector.broadcast_chat_channels
 WHERE chat_id=c.id AND channel_id=a.channel_id))) OR (r.campaign_channel_id=a.channel_id AND `+campaignSendAllowed+`))
 AND NOT EXISTS(SELECT FROM news_collector.broadcast_sends previous
 WHERE previous.chat_id=c.id AND previous.id<>s.id AND previous.status='sent'
 AND previous.sent_at>now()-make_interval(hours=>c.cooldown_hours))
 FROM news_collector.broadcast_sends s JOIN news_collector.broadcast_runs r ON r.id=s.run_id
 JOIN news_collector.broadcast_chats c ON c.id=s.chat_id JOIN news_collector.ad_posts a ON a.id=s.ad_post_id
 WHERE s.id=$1`, id).Scan(&ok)
	return ok, mapErr(err)
}

func (s *Store) RecordFirstBroadcastReceipt(ctx context.Context, id int64, messageID int) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET first_message_id=$2 WHERE id=$1 AND status='sending'`, id, messageID)
	return err
}

func (s *Store) ReserveSubscription(ctx context.Context, id, accountID, channelID, moderator int64, already bool) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('news-subscription:'||$1::bigint::text,0))`, accountID); err != nil {
		return false, err
	}
	if !already {
		var n int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM news_collector.broadcast_sends
 WHERE subscription_account_id=$1 AND subscription_reserved_at>now()-interval '24 hours'`, accountID).Scan(&n); err != nil {
			return false, err
		}
		if n >= 3 {
			return false, nil
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE news_collector.broadcast_sends s
 SET subscription_state='joining',subscription_channel_id=NULLIF($2::bigint,0),subscription_account_id=$3,
 subscription_reserved_at=CASE WHEN NOT $4 THEN now() END
 FROM news_collector.broadcast_runs r,news_collector.broadcast_chats c,news_collector.ad_posts a
 WHERE s.id=$1 AND s.status='sending' AND s.userbot_id=$3
 AND s.subscription_channel_id IS NULL AND s.subscription_account_id IS NULL
 AND r.id=s.run_id AND r.status='running' AND c.id=s.chat_id AND c.enabled AND c.blacklisted_at IS NULL AND c.subscription_moderator_id=$5
 AND a.id=s.ad_post_id AND a.status<>'revoked' AND (r.channel_id IS NULL OR r.channel_id=a.channel_id)
 AND (c.all_channels OR EXISTS(SELECT FROM news_collector.broadcast_chat_channels WHERE chat_id=c.id AND channel_id=a.channel_id))`, id, channelID, accountID, already, moderator)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, tx.Commit(ctx)
}

func (s *Store) ConfirmSubscription(ctx context.Context, id, accountID, channelID int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends
 SET subscription_channel_id=$3,subscription_state='subscribed',subscription_note=''
 WHERE id=$1 AND subscription_account_id=$2 AND userbot_id=$2 AND subscription_state='joining'
 AND $3::bigint>0 AND (subscription_channel_id IS NULL OR subscription_channel_id=$3)`, id, accountID, channelID)
	return tag.RowsAffected() == 1, err
}

func (s *Store) MarkModeratorChecked(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET moderator_checked=true WHERE id=$1`, id)
	return err
}

func (s *Store) SetSubscriptionState(ctx context.Context, id int64, state, note string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends
 SET subscription_state=CASE WHEN subscription_state='subscribed' AND $2='manual' THEN subscription_state ELSE $2 END,
 subscription_note=$3 WHERE id=$1`, id, state, note)
	return err
}

func (s *Store) ReserveSubscriptionRetry(ctx context.Context, id, moderator int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends s SET subscription_retried=true
 FROM news_collector.broadcast_runs r,news_collector.broadcast_chats c,news_collector.ad_posts a
 WHERE s.id=$1 AND s.status='sending' AND s.subscription_state='subscribed' AND s.subscription_channel_id IS NOT NULL AND NOT s.subscription_retried
 AND r.id=s.run_id AND r.status='running' AND c.id=s.chat_id AND c.enabled AND c.blacklisted_at IS NULL AND c.subscription_moderator_id=$2
 AND a.id=s.ad_post_id AND a.status<>'revoked' AND (r.channel_id IS NULL OR r.channel_id=a.channel_id)
 AND (c.all_channels OR EXISTS(SELECT FROM news_collector.broadcast_chat_channels WHERE chat_id=c.id AND channel_id=a.channel_id))`, id, moderator)
	return tag.RowsAffected() == 1, err
}

func (s *Store) MarkBroadcastUncertain(ctx context.Context, id int64, reason string) error {
	_, err := s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET uncertain=true,status='failed',error=$2,processed_at=now() WHERE id=$1 AND status='sending'`, id, reason)
	return err
}

func lockChatRef(ctx context.Context, tx pgx.Tx, ref string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(
 'news-broadcast:' || CASE WHEN left($1,1)='@' THEN lower($1) ELSE $1 END,0))`, ref)
	return err
}

const catalogRef = `CASE WHEN left(c.ref,1)='@' THEN lower(c.ref)
 ELSE regexp_replace(c.ref, '^https?://(?:t|telegram)\.me/(?:joinchat/|\+)', 'https://t.me/+', 'i') END`

func chatIDByRef(ctx context.Context, tx pgx.Tx, ref string, telegramID *int64) (int64, error) {
	var id int64
	// Already-existing case variants remain visible, but further approvals cannot create duplicates.
	err := tx.QueryRow(ctx, `SELECT id FROM news_collector.broadcast_chats c WHERE
 (`+catalogRef+`=$1) OR c.telegram_id=$2 ORDER BY (`+catalogRef+`=$1) DESC,id LIMIT 1`, ref, telegramID).Scan(&id)
	return id, err
}

func addChatChannels(ctx context.Context, tx pgx.Tx, id int64, channels []int64) error {
	if len(channels) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO news_collector.broadcast_chat_channels(chat_id,channel_id)
 SELECT $1,id FROM unnest($2::bigint[]) AS x(id) ON CONFLICT DO NOTHING`, id, channels)
	return mapErr(err)
}

type ChatBulk struct {
	ChatIDs        []int64 `json:"chat_ids"`
	Enabled        *bool   `json:"enabled"`
	AllChannels    *bool   `json:"all_channels"`
	AddChannels    []int64 `json:"add_channel_ids"`
	RemoveChannels []int64 `json:"remove_channel_ids"`
}

func (s *Store) UpdateChats(ctx context.Context, in ChatBulk) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE news_collector.broadcast_chats SET enabled=COALESCE($2,enabled),
 all_channels=COALESCE($3,all_channels) WHERE id=ANY($1::bigint[])`, in.ChatIDs, in.Enabled, in.AllChannels)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() != int64(len(in.ChatIDs)) {
		return 0, domain.ErrNotFound
	}
	if _, err = tx.Exec(ctx, `DELETE FROM news_collector.broadcast_chat_channels
 WHERE chat_id=ANY($1::bigint[]) AND channel_id=ANY($2::bigint[])`, in.ChatIDs, in.RemoveChannels); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO news_collector.broadcast_chat_channels(chat_id,channel_id)
 SELECT c,k FROM unnest($1::bigint[]) c CROSS JOIN unnest($2::bigint[]) k ON CONFLICT DO NOTHING`, in.ChatIDs, in.AddChannels); err != nil {
		return 0, mapErr(err)
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

type SearchProfile struct {
	ChannelID    int64      `json:"channel_id"`
	Phrases      []string   `json:"phrases"`
	Language     string     `json:"language"`
	Enabled      bool       `json:"enabled"`
	IntervalDays int        `json:"interval_days"`
	NextAt       *time.Time `json:"next_at"`
	Latest       *SearchJob `json:"latest"`
}

type SearchJob struct {
	ID          int64      `json:"id"`
	ChannelID   int64      `json:"channel_id"`
	Status      string     `json:"status"`
	Provider    string     `json:"provider"`
	RequestedAt time.Time  `json:"requested_at"`
	StartedAt   *time.Time `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	Requests    int        `json:"requests"`
	Added       int        `json:"added"`
	Error       string     `json:"error"`
}

const searchJobCols = `id,channel_id,status,provider,requested_at,started_at,finished_at,requests,added,error`

func scanSearchJob(r pgx.Row) (SearchJob, error) {
	var j SearchJob
	err := r.Scan(&j.ID, &j.ChannelID, &j.Status, &j.Provider, &j.RequestedAt, &j.StartedAt, &j.FinishedAt, &j.Requests, &j.Added, &j.Error)
	return j, err
}

func (s *Store) SearchProfile(ctx context.Context, id int64) (SearchProfile, error) {
	p := SearchProfile{ChannelID: id, Phrases: []string{}, Language: "ru", IntervalDays: 7}
	err := s.pool.QueryRow(ctx, `SELECT phrases,language,enabled,interval_days,next_at FROM news_collector.chat_search_profiles WHERE channel_id=$1`, id).
		Scan(&p.Phrases, &p.Language, &p.Enabled, &p.IntervalDays, &p.NextAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = s.Channel(ctx, id)
		return p, err
	}
	if err != nil {
		return p, err
	}
	j, err := scanSearchJob(s.pool.QueryRow(ctx, `SELECT `+searchJobCols+` FROM news_collector.chat_search_jobs WHERE channel_id=$1 ORDER BY id DESC LIMIT 1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	if err == nil {
		p.Latest = &j
	}
	return p, err
}

func (s *Store) SaveSearchProfile(ctx context.Context, p SearchProfile) (SearchProfile, error) {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.chat_search_profiles(channel_id,phrases,language,enabled,interval_days,next_at)
 VALUES($1,$2,$3,$4,$5,CASE WHEN $4 THEN now()+make_interval(days=>$5) END)
 ON CONFLICT(channel_id) DO UPDATE SET phrases=$2,language=$3,enabled=$4,interval_days=$5,
 next_at=CASE WHEN NOT $4 THEN NULL
 WHEN NOT chat_search_profiles.enabled OR chat_search_profiles.interval_days<>$5 THEN now()+make_interval(days=>$5)
 ELSE chat_search_profiles.next_at END`, p.ChannelID, p.Phrases, p.Language, p.Enabled, p.IntervalDays)
	if err != nil {
		return p, mapErr(err)
	}
	return s.SearchProfile(ctx, p.ChannelID)
}

func (s *Store) QueueSearch(ctx context.Context, id int64, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `INSERT INTO news_collector.chat_search_jobs(channel_id,requested_at)
 SELECT channel_id,$2 FROM news_collector.chat_search_profiles WHERE channel_id=$1 AND cardinality(phrases)>0
 ON CONFLICT DO NOTHING`, id, now)
	if err == nil && tag.RowsAffected() == 0 {
		var active bool
		err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM news_collector.chat_search_jobs WHERE channel_id=$1 AND status IN ('queued','running'))`, id).Scan(&active)
		if err == nil && !active {
			return fmt.Errorf("%w: save search phrases first", domain.ErrInvalid)
		}
	}
	return err
}

func (s *Store) ClaimSearch(ctx context.Context, provider string, now time.Time) (SearchJob, SearchProfile, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SearchJob{}, SearchProfile{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE news_collector.chat_search_jobs SET status='failed',finished_at=$1,error='search interrupted'
 WHERE status='running' AND started_at<$1::timestamptz-interval '3 minutes'`, now); err != nil {
		return SearchJob{}, SearchProfile{}, err
	}
	if _, err = tx.Exec(ctx, `WITH due AS (
 SELECT channel_id FROM news_collector.chat_search_profiles
 WHERE enabled AND next_at<=$1 AND NOT EXISTS(
 SELECT FROM news_collector.chat_search_jobs j WHERE j.channel_id=chat_search_profiles.channel_id AND j.status IN ('queued','running'))
 ORDER BY next_at LIMIT 1 FOR UPDATE SKIP LOCKED), advanced AS (
 UPDATE news_collector.chat_search_profiles p SET next_at=$1::timestamptz+make_interval(days=>p.interval_days)
 FROM due WHERE p.channel_id=due.channel_id RETURNING p.channel_id)
 INSERT INTO news_collector.chat_search_jobs(channel_id,requested_at) SELECT channel_id,$1 FROM advanced ON CONFLICT DO NOTHING`, now); err != nil {
		return SearchJob{}, SearchProfile{}, err
	}
	j, err := scanSearchJob(tx.QueryRow(ctx, `UPDATE news_collector.chat_search_jobs SET status='running',provider=$2,started_at=$1
 WHERE id=(SELECT id FROM news_collector.chat_search_jobs WHERE status='queued' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING `+searchJobCols, now, provider))
	if errors.Is(err, pgx.ErrNoRows) {
		return SearchJob{}, SearchProfile{}, tx.Commit(ctx)
	}
	if err != nil {
		return j, SearchProfile{}, err
	}
	p := SearchProfile{ChannelID: j.ChannelID}
	err = tx.QueryRow(ctx, `SELECT phrases,language FROM news_collector.chat_search_profiles WHERE channel_id=$1`, j.ChannelID).Scan(&p.Phrases, &p.Language)
	if err != nil {
		return j, p, err
	}
	return j, p, tx.Commit(ctx)
}

func (s *Store) SearchCooldown(ctx context.Context, provider string, now time.Time) (time.Time, error) {
	var until time.Time
	err := s.pool.QueryRow(ctx, `SELECT until_at FROM news_collector.chat_search_cooldowns WHERE provider=$1 AND until_at>$2`, provider, now).Scan(&until)
	if err == nil {
		return until, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return time.Time{}, err
}

func (s *Store) CooldownSearch(ctx context.Context, provider string, until time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.chat_search_cooldowns VALUES($1,$2)
 ON CONFLICT(provider) DO UPDATE SET until_at=greatest(chat_search_cooldowns.until_at,$2)`, provider, until)
	return err
}

type Finding struct {
	ID             int64     `json:"id"`
	Ref            string    `json:"ref"`
	Title          string    `json:"title"`
	TelegramID     *int64    `json:"telegram_id"`
	MemberCount    *int64    `json:"member_count"`
	ChannelID      int64     `json:"channel_id"`
	Source         string    `json:"source"`
	SourceURL      string    `json:"source_url"`
	Phrases        []string  `json:"phrases"`
	FoundAt        time.Time `json:"found_at"`
	Status         string    `json:"status"`
	Rules          string    `json:"rules"`
	RulesURL       string    `json:"rules_url"`
	ChatID         *int64    `json:"chat_id"`
	ChatChannelIDs []int64   `json:"chat_channel_ids"`
	ChatIsCommon   bool      `json:"chat_is_common"`
}

func saveFinding(ctx context.Context, tx pgx.Tx, f Finding) (bool, error) {
	var id int64
	if err := lockChatRef(ctx, tx, f.Ref); err != nil {
		return false, err
	}
	err := tx.QueryRow(ctx, `SELECT id FROM news_collector.chat_search_targets
 WHERE ref=$1 OR ($2::bigint IS NOT NULL AND telegram_id=$2) ORDER BY (ref=$1) DESC LIMIT 1`, f.Ref, f.TelegramID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO news_collector.chat_search_targets(ref,telegram_id,title) VALUES($1,$2,$3)
 ON CONFLICT DO NOTHING RETURNING id`, f.Ref, f.TelegramID, f.Title).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM news_collector.chat_search_targets WHERE ref=$1 OR telegram_id=$2
 ORDER BY (ref=$1) DESC LIMIT 1`, f.Ref, f.TelegramID).Scan(&id)
		}
	}
	if err != nil {
		return false, err
	}
	if f.MemberCount != nil {
		_, err = tx.Exec(ctx, `UPDATE news_collector.chat_search_targets SET member_count=$2
 WHERE id=$1 AND member_count IS DISTINCT FROM $2`, id, f.MemberCount)
		if err != nil {
			return false, err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO news_collector.chat_search_findings(target_id,channel_id,source,source_url,phrases,found_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, id, f.ChannelID, f.Source, f.SourceURL, f.Phrases, f.FoundAt)
	if err != nil {
		return false, mapErr(err)
	}
	if tag.RowsAffected() > 0 {
		return true, nil
	}
	_, err = tx.Exec(ctx, `UPDATE news_collector.chat_search_findings
 SET phrases=ARRAY(SELECT DISTINCT v FROM unnest(phrases||$3::text[]) v ORDER BY v LIMIT 30)
 WHERE target_id=$1 AND channel_id=$2 AND status='pending'`, id, f.ChannelID, f.Phrases)
	return false, err
}

func (s *Store) ImportFindings(ctx context.Context, findings []Finding) (int, error) {
	return s.finishSearch(ctx, 0, 0, "", findings)
}

func (s *Store) FinishSearch(ctx context.Context, id int64, requests int, problem string, findings []Finding) error {
	_, err := s.finishSearch(ctx, id, requests, problem, findings)
	return err
}

func (s *Store) finishSearch(ctx context.Context, id int64, requests int, problem string, findings []Finding) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if id != 0 {
		var reserved int64
		if err = tx.QueryRow(ctx, `SELECT id FROM news_collector.chat_search_jobs WHERE id=$1 AND status='running' FOR UPDATE`, id).Scan(&reserved); err != nil {
			return 0, err
		}
	}
	// Serialize overlapping imports in a stable reference order.
	sort.SliceStable(findings, func(i, j int) bool { return findings[i].Ref < findings[j].Ref })
	added := 0
	for _, f := range findings {
		ok, err := saveFinding(ctx, tx, f)
		if err != nil {
			return 0, err
		}
		if ok {
			added++
		}
	}
	if id != 0 {
		status := "done"
		if problem != "" {
			status = "failed"
		}
		if _, err = tx.Exec(ctx, `UPDATE news_collector.chat_search_jobs SET status=$2,finished_at=now(),requests=$3,added=$4,error=$5 WHERE id=$1`, id, status, requests, added, problem); err != nil {
			return 0, err
		}
	}
	return added, tx.Commit(ctx)
}

func (s *Store) Findings(ctx context.Context, channelID int64, offset int) ([]Finding, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.id,t.ref,t.title,t.telegram_id,t.member_count,f.channel_id,f.source,f.source_url,f.phrases,f.found_at,f.status,f.rules,f.rules_url,c.id,
 ARRAY(SELECT channel_id FROM news_collector.broadcast_chat_channels WHERE chat_id=c.id ORDER BY channel_id),COALESCE(c.all_channels,false)
 FROM news_collector.chat_search_findings f JOIN news_collector.chat_search_targets t ON t.id=f.target_id
 LEFT JOIN LATERAL (SELECT c.id,c.all_channels FROM news_collector.broadcast_chats c WHERE
 (`+catalogRef+`=t.ref) OR c.telegram_id=t.telegram_id ORDER BY (`+catalogRef+`=t.ref) DESC,c.id LIMIT 1) c ON true
 WHERE f.channel_id=$1 AND f.status='pending'
 ORDER BY t.member_count DESC NULLS LAST,f.found_at DESC,t.id DESC LIMIT 51 OFFSET $2`, channelID, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Finding{}
	for rows.Next() {
		var f Finding
		if err = rows.Scan(&f.ID, &f.Ref, &f.Title, &f.TelegramID, &f.MemberCount, &f.ChannelID, &f.Source, &f.SourceURL, &f.Phrases, &f.FoundAt, &f.Status, &f.Rules, &f.RulesURL, &f.ChatID, &f.ChatChannelIDs, &f.ChatIsCommon); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

type FindingReview struct {
	IDs         []int64 `json:"ids"`
	Approve     bool    `json:"approve"`
	ChannelIDs  []int64 `json:"channel_ids"`
	AllChannels bool    `json:"all_channels"`
	Rules       string  `json:"rules"`
	RulesURL    string  `json:"rules_url"`
}

func (s *Store) ReviewFindings(ctx context.Context, sourceChannel int64, in FindingReview) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, id := range in.IDs {
		var ref, title string
		var telegramID *int64
		err = tx.QueryRow(ctx, `SELECT t.ref,t.title,t.telegram_id FROM news_collector.chat_search_targets t JOIN news_collector.chat_search_findings f ON f.target_id=t.id
 WHERE t.id=$1 AND f.channel_id=$2 AND f.status='pending' FOR UPDATE OF f`, id, sourceChannel).Scan(&ref, &title, &telegramID)
		if err != nil {
			return mapErr(err)
		}
		status := "rejected"
		if in.Approve {
			status = "approved"
			if err = lockChatRef(ctx, tx, ref); err != nil {
				return err
			}
			chatID, lookup := chatIDByRef(ctx, tx, ref, telegramID)
			if errors.Is(lookup, pgx.ErrNoRows) {
				lookup = tx.QueryRow(ctx, `INSERT INTO news_collector.broadcast_chats(ref,title,note,enabled,all_channels,rules_url,subscription_moderator_id)
 SELECT $1,$2,$3,true,$4,$5,$6 WHERE (SELECT count(*) FROM news_collector.broadcast_chats)<2000 RETURNING id`,
					ref, title, in.Rules, in.AllChannels, in.RulesURL, domain.DefaultBroadcastModeratorID).Scan(&chatID)
				if errors.Is(lookup, pgx.ErrNoRows) {
					return fmt.Errorf("%w: chat catalog is full", domain.ErrConflict)
				}
			} else if lookup == nil {
				_, lookup = tx.Exec(ctx, `UPDATE news_collector.broadcast_chats SET all_channels=all_channels OR $2,
 note=CASE WHEN note='' THEN $3 ELSE note END,
 rules_url=CASE WHEN rules_url='' THEN $4 ELSE rules_url END WHERE id=$1`, chatID, in.AllChannels, in.Rules, in.RulesURL)
			}
			if lookup != nil {
				return mapErr(lookup)
			}
			if err = addChatChannels(ctx, tx, chatID, in.ChannelIDs); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE news_collector.chat_search_findings SET status=$3,rules=$4,rules_url=$5,reviewed_at=now()
 WHERE target_id=$1 AND channel_id=$2`, id, sourceChannel, status, in.Rules, in.RulesURL); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
