package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"terex/news-collector/internal/domain"
)

func TestBroadcastDiscovery(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// On a fresh test database this row predates the discovery migration.
	_, err = s.pool.Exec(ctx, strings.TrimSuffix(migration, discoveryMigration))
	must(err)
	ref := "@legacy_" + time.Now().Format("150405.000000")
	ref = strings.ReplaceAll(ref, ".", "_")
	var legacy, first, second int64
	var preMigration bool
	must(s.pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM information_schema.columns
 WHERE table_schema='news_collector' AND table_name='broadcast_chats' AND column_name='all_channels')`).Scan(&preMigration))
	if preMigration {
		must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.broadcast_chats(ref,enabled) VALUES($1,false) RETURNING id`, ref).Scan(&legacy))
	}
	must(s.Migrate(ctx))
	if preMigration {
		chat, err := s.BroadcastChat(ctx, legacy)
		must(err)
		if !chat.AllChannels || chat.Enabled {
			t.Fatalf("legacy scope must become common and retain its disabled flag: %+v", chat)
		}
	}
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.channels(title,chat_id) VALUES('Discovery A',$1) RETURNING id`, ref+"_a").Scan(&first))
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.channels(title,chat_id) VALUES('Discovery B',$1) RETURNING id`, ref+"_b").Scan(&second))
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.broadcast_chats WHERE ref=ANY($1::text[])`, []string{ref, ref + "_group"})
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.channels WHERE id=ANY($1::bigint[])`, []int64{first, second})
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.chat_search_targets WHERE ref=ANY($1::text[])`, []string{ref, ref + "_group", ref + "_smaller"})
	})
	now := time.Now().UTC()
	_, err = s.SaveSearchProfile(ctx, SearchProfile{ChannelID: first, Phrases: []string{"нейросети"}, Language: "ru", IntervalDays: 7, Enabled: true})
	must(err)
	must(s.QueueSearch(ctx, first, now))
	must(s.QueueSearch(ctx, first, now))
	job, _, err := s.ClaimSearch(ctx, ref, now)
	must(err)
	if job.ID == 0 || job.ChannelID != first {
		t.Fatalf("manual job was not claimed: %+v", job)
	}
	idle, _, err := s.ClaimSearch(ctx, ref, now)
	must(err)
	if idle.ID != 0 {
		t.Fatal("the same profile cannot run two concurrent jobs")
	}
	until, err := s.SearchCooldown(ctx, ref, now)
	must(err)
	if !until.IsZero() {
		t.Fatal("search should start without a provider cooldown")
	}
	must(s.CooldownSearch(ctx, ref, now.Add(time.Hour)))
	until, err = s.SearchCooldown(ctx, ref, now)
	must(err)
	if !until.After(now) {
		t.Fatal("the provider cooldown must be respected")
	}
	large, small := int64(850), int64(100)
	smaller := Finding{Ref: ref + "_smaller", ChannelID: first, Source: ref, Phrases: []string{"нейросети"}, FoundAt: now, MemberCount: &small}
	findings := []Finding{
		{Ref: ref, ChannelID: first, Source: "manual", Phrases: []string{}, FoundAt: now},
		{Ref: ref + "_group", ChannelID: first, Source: ref, Phrases: []string{"нейросети"}, FoundAt: now.Add(-time.Minute), MemberCount: &large},
		smaller,
	}
	must(s.FinishSearch(ctx, job.ID, 1, "", findings))
	tail, err := s.Findings(ctx, first, 1)
	must(err)
	if len(tail) != 2 || tail[0].Ref != smaller.Ref || tail[0].MemberCount == nil || *tail[0].MemberCount != 100 || tail[1].MemberCount != nil {
		t.Fatal("apply audience sorting before offset; unknown count must come last")
	}
	small = 1200
	added, err := s.ImportFindings(ctx, []Finding{smaller})
	must(err)
	rows, err := s.Findings(ctx, first, 0)
	must(err)
	if added != 0 || len(rows) != 3 || rows[0].Ref != smaller.Ref || rows[0].MemberCount == nil || *rows[0].MemberCount != 1200 {
		t.Fatal("a repeated discovery must refresh the count and reorder the existing result")
	}
	for _, f := range rows {
		must(s.ReviewFindings(ctx, first, FindingReview{IDs: []int64{f.ID}, Approve: f.Ref == ref+"_group", ChannelIDs: []int64{first, second}}))
	}
	added, err = s.ImportFindings(ctx, findings)
	must(err)
	if added != 0 {
		t.Fatal("repeated sightings must preserve review decisions")
	}
	must(s.Migrate(ctx))
	chats, err := s.BroadcastChats(ctx)
	must(err)
	var recipient domain.BroadcastChat
	for _, c := range chats {
		if c.Ref == ref+"_group" {
			recipient = c
		}
	}
	if recipient.AllChannels || !recipient.Eligible(first) || !recipient.Eligible(second) || recipient.Eligible(0) {
		t.Fatalf("approval must enable just the chosen channels, including after restart: %+v", recipient)
	}
	if recipient.ModeratorID != domain.DefaultBroadcastModeratorID {
		t.Fatalf("newly approved chat moderator = %d", recipient.ModeratorID)
	}
	job, _, err = s.ClaimSearch(ctx, ref, now.AddDate(0, 0, 8))
	must(err)
	if job.ID == 0 || job.ChannelID != first {
		t.Fatalf("scheduled job was not claimed: %+v", job)
	}
}

// Runs against a real database: TEST_DATABASE_URL=postgres://… go test ./internal/repository/postgres -run Broadcast
func TestBroadcastLifecycle(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 2; i++ { // the migration must be idempotent
		if err = s.Migrate(ctx); err != nil {
			t.Fatalf("migrate #%d: %v", i+1, err)
		}
	}
	var chID, adID int64
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.channels(title,chat_id) VALUES('Our channel','@ours') RETURNING id`).Scan(&chID))
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.ad_posts(channel_id,title,html,invite_link) VALUES($1,'Ad A','<b>hi</b>','https://t.me/+ADVERT') RETURNING id`, chID).Scan(&adID))

	c1, err := s.SaveBroadcastChat(ctx, domain.BroadcastChat{Ref: "@chat_one", Keywords: []string{"#реклама"}, Enabled: true, CooldownHours: 24, AllChannels: true, ModeratorID: 1234})
	must(err)
	c2, err := s.SaveBroadcastChat(ctx, domain.BroadcastChat{Ref: "@chat_two", Enabled: true, ChannelIDs: []int64{chID}})
	must(err)
	if _, err = s.SaveBroadcastChat(ctx, domain.BroadcastChat{Ref: "@chat_one", Enabled: true}); err == nil {
		t.Fatal("a duplicate chat must be refused")
	}
	if len(c1.Keywords) != 1 || c1.Keywords[0] != "#реклама" || c2.Keywords == nil {
		t.Fatalf("keywords not stored: %+v %+v", c1.Keywords, c2.Keywords)
	}

	runID, err := s.CreateBroadcastRun(ctx, domain.BroadcastRun{Name: "pass", ChannelID: &chID, Status: domain.RunRunning, DelayMin: 5, DelayMax: 10, RepeatHours: 3},
		[]SendPlan{{c1.ID, adID}, {c2.ID, adID}})
	must(err)

	now := time.Now()
	send, run, ok, err := s.ClaimBroadcastSend(ctx, now, 1000)
	must(err)
	if !ok || send.ChatID != c1.ID || send.Status != domain.SendSending || run.ID != runID {
		t.Fatalf("claim: ok=%v send=%+v run=%+v", ok, send, run)
	}
	if allowed, err := s.CanSendBroadcast(ctx, send.ID); err != nil || !allowed {
		t.Fatalf("global recipient must be eligible: %v %v", allowed, err)
	}
	overlap, err := s.CreateBroadcastRun(ctx, domain.BroadcastRun{Name: "overlap", ChannelID: &chID, Status: domain.RunRunning, DelayMin: 5, DelayMax: 10},
		[]SendPlan{{c1.ID, adID}})
	must(err)
	type result struct {
		send domain.BroadcastSend
		ok   bool
		err  error
	}
	claims := make(chan result, 2)
	for _, account := range []int64{1001, 1002} {
		go func(account int64) {
			send, _, ok, err := s.ClaimBroadcastSend(ctx, now, account)
			claims <- result{send, ok, err}
		}(account)
	}
	var second domain.BroadcastSend
	for range 2 {
		claim := <-claims
		must(claim.err)
		if claim.ok {
			if second.ID != 0 || claim.send.ChatID != c2.ID || claim.send.UserbotID == nil {
				t.Fatalf("workers must claim distinct chats across runs: %+v", claim.send)
			}
			second = claim.send
		}
	}
	if second.ID == 0 {
		t.Fatal("another account must claim the second chat while the first account is active")
	}
	secondID := *second.UserbotID
	_, err = s.pool.Exec(ctx, `DELETE FROM news_collector.broadcast_runs WHERE id=$1`, overlap)
	must(err)
	must(s.MarkModeratorChecked(ctx, send.ID))
	must(s.RecordFirstBroadcastReceipt(ctx, send.ID, 76))
	reserved, err := s.ReserveSubscription(ctx, send.ID, 1000, 0, c1.ModeratorID, false)
	must(err)
	if !reserved {
		t.Fatal("the opted-in send must reserve its subscription before a private channel ID is available")
	}
	reserved, err = s.ReserveSubscription(ctx, send.ID, 1000, 0, c1.ModeratorID, false)
	must(err)
	if reserved {
		t.Fatal("an unresolved channel ID must not allow another subscription reservation")
	}
	reserved, err = s.ReserveSubscriptionRetry(ctx, send.ID, c1.ModeratorID)
	must(err)
	if reserved {
		t.Fatal("retry must wait for confirmation of a channel ID")
	}
	confirmed, err := s.ConfirmSubscription(ctx, send.ID, 1000, 3000000000)
	must(err)
	if !confirmed {
		t.Fatal("Telegram's confirmed channel ID must be saved on the reservation")
	}
	reserved, err = s.ReserveSubscriptionRetry(ctx, send.ID, c1.ModeratorID)
	must(err)
	if !reserved {
		t.Fatal("the confirmed subscription may reserve one retry")
	}
	reserved, err = s.ReserveSubscriptionRetry(ctx, send.ID, c1.ModeratorID)
	must(err)
	if reserved {
		t.Fatal("the retry reservation must be consumed exactly once")
	}
	must(s.SetSendLink(ctx, send.ID, "https://t.me/+SEND1"))
	must(s.MarkSendSent(ctx, send.ID, 77, "https://t.me/+SEND1"))
	must(s.DelayUserbot(ctx, secondID, now.Add(3*time.Hour), "telegram"))
	must(s.RequeueSend(ctx, second.ID, "Telegram requested a delay"))
	if _, _, ok, err = s.ClaimBroadcastSend(ctx, now.Add(2*time.Hour), secondID); err != nil || ok {
		t.Fatalf("the delayed userbot must wait: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err = s.ClaimBroadcastSend(ctx, now.Add(4*time.Hour), 1000); err != nil || ok {
		t.Fatalf("the other account cannot take over a retry: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err = s.ClaimBroadcastSend(ctx, now.Add(4*time.Hour), secondID); err != nil || !ok {
		t.Fatalf("the same account can retry: ok=%v err=%v", ok, err)
	}

	// joins through the send's link count for the send, the chat, the run and the advert
	seen, err := s.RecordAdJoin(ctx, "https://t.me/+SEND1", 1001, now)
	must(err)
	if !seen {
		t.Fatal("the send's link must be recognised")
	}
	if seen, err = s.RecordAdJoin(ctx, "https://t.me/+ADVERT", 1002, now); err != nil || !seen {
		t.Fatalf("the advert's own link must still count: %v %v", seen, err)
	}
	if seen, err = s.RecordAdJoin(ctx, "https://t.me/+UNKNOWN", 1003, now); err != nil || seen {
		t.Fatalf("a foreign link must not count: %v %v", seen, err)
	}
	ad, err := s.AdPost(ctx, adID)
	must(err)
	if ad.Joins != 2 {
		t.Fatalf("advert joins = %d, want 2", ad.Joins)
	}
	chat, err := s.BroadcastChat(ctx, c1.ID)
	must(err)
	if chat.Sent != 1 || chat.Joins != 1 || chat.LastSentAt == nil {
		t.Fatalf("chat stats: %+v", chat)
	}
	_, err = s.RecordAdLeave(ctx, chID, 1001, now)
	must(err)

	// the "was it deleted" checks: first after 90 s, second after an hour
	due, err := s.SendsToCheck(ctx, time.Second, time.Hour, 10, []int64{1000}, false)
	must(err)
	if len(due) != 0 {
		t.Fatalf("nothing is due yet, got %d", len(due))
	}
	_, err = s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET sent_at=now()-interval '2 minutes' WHERE id=$1`, send.ID)
	must(err)
	if due, err = s.SendsToCheck(ctx, 90*time.Second, time.Hour, 10, []int64{1000}, false); err != nil || len(due) != 1 {
		t.Fatalf("one check due: %d %v", len(due), err)
	}
	must(s.SaveSendCheck(ctx, send.ID, false))
	if due, err = s.SendsToCheck(ctx, 90*time.Second, time.Hour, 10, []int64{1000}, false); err != nil || len(due) != 0 {
		t.Fatalf("a deleted advert is not checked again: %d %v", len(due), err)
	}

	got, err := s.BroadcastRun(ctx, runID)
	must(err)
	if got.Total != 2 || got.Sent != 1 || got.Deleted != 1 || got.Joins != 1 || got.Active != 0 || len(got.Ads) != 1 || got.Ads[0].Sends != 2 || got.Ads[0].Joins != 1 {
		t.Fatalf("run stats: %+v", got)
	}
	runs, err := s.BroadcastRuns(ctx, 10)
	must(err)
	if len(runs) == 0 || len(runs[0].Ads) != 1 {
		t.Fatalf("runs list: %+v", runs)
	}
	sends, err := s.BroadcastSends(ctx, runID)
	must(err)
	if len(sends) != 2 || sends[0].Survived == nil || *sends[0].Survived || sends[0].Joins != 1 || sends[0].InviteLink != "https://t.me/+SEND1" {
		t.Fatalf("sends: %+v", sends)
	}

	// finishing, failing, retrying
	must(s.BlacklistRejectedSend(ctx, sends[1].ID, "Telegram refused to write"))
	excluded, err := s.BroadcastChat(ctx, c2.ID)
	must(err)
	if excluded.BlacklistedAt == nil || excluded.Eligible(chID) || excluded.BlacklistReason == "" {
		t.Fatalf("Telegram rejection must exclude the chat: %+v", excluded)
	}
	if n, err := s.RetryBroadcastSends(ctx, runID); err != nil || n != 0 {
		t.Fatalf("a blacklisted chat must not be retried: %d %v", n, err)
	}
	if _, err = s.CreateBroadcastRun(ctx, domain.BroadcastRun{Name: "blocked", ChannelID: &chID, Status: domain.RunPaused, DelayMin: 5, DelayMax: 10},
		[]SendPlan{{c2.ID, adID}}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a blacklisted chat must not be a recipient: %v", err)
	}
	must(s.RestoreBlacklistedChat(ctx, c2.ID))
	if done, err := s.FinishRunIfDone(ctx, runID); err != nil || !done {
		t.Fatalf("finish: %v %v", done, err)
	}
	if n, err := s.RetryBroadcastSends(ctx, runID); err != nil || n != 1 {
		t.Fatalf("retry: %d %v", n, err)
	}
	if n, err := s.RecoverBroadcastSends(ctx); err != nil || n != 0 {
		t.Fatalf("recover: %d %v", n, err)
	}
	must(s.SetBroadcastRunStatus(ctx, runID, domain.RunRunning))
	must(s.MarkSendEnded(ctx, second.ID, domain.SendFailed, "retry finished"))
	if done, err := s.FinishRunIfDone(ctx, runID); err != nil || !done {
		t.Fatalf("finish after retry: %v %v", done, err)
	}
	must(s.SetBroadcastAutoAdd(ctx, runID, true))
	_, err = s.ImportFindings(ctx, []Finding{
		{Ref: "@approved_auto", ChannelID: chID, Source: "manual", FoundAt: now, Phrases: []string{}},
		{Ref: "@approved_blocked", ChannelID: chID, Source: "manual", FoundAt: now, Phrases: []string{}},
		{Ref: "@pending_auto", ChannelID: chID, Source: "manual", FoundAt: now, Phrases: []string{}},
	})
	must(err)
	found, err := s.Findings(ctx, chID, 0)
	must(err)
	for _, f := range found {
		if f.Ref == "@approved_auto" || f.Ref == "@approved_blocked" {
			must(s.ReviewFindings(ctx, chID, FindingReview{IDs: []int64{f.ID}, Approve: true, AllChannels: true}))
		}
	}
	_, err = s.pool.Exec(ctx, `UPDATE news_collector.broadcast_chats SET blacklisted_at=now() WHERE ref='@approved_blocked'`)
	must(err)
	at := now.Add(4 * time.Hour)
	must(s.QueueRepeatedBroadcast(ctx, at))
	must(s.QueueRepeatedBroadcast(ctx, at))
	runs, err = s.BroadcastRuns(ctx, 10)
	must(err)
	if len(runs) != 2 || runs[0].RepeatParentID == nil || *runs[0].RepeatParentID != runID || runs[0].Total != 2 {
		t.Fatalf("expected one repeat for the chat outside cooldown: %+v", runs)
	}
	repeated, err := s.BroadcastSends(ctx, runs[0].ID)
	must(err)
	if len(repeated) != 2 || repeated[0].ChatID != c2.ID || repeated[0].UserbotID != nil ||
		repeated[1].ChatRef != "@approved_auto" || repeated[1].AdPostID != adID {
		t.Fatalf("incorrect repeated recipient: %+v", repeated)
	}
	must(s.StopBroadcastRepeat(ctx, runID))
	got, err = s.BroadcastRun(ctx, runID)
	must(err)
	if got.RepeatAt != nil || got.RepeatHours != 0 || got.IncludeNewChats {
		t.Fatalf("repeat remains active: %+v", got)
	}

	// An eligible small pass gets the next turn before the earlier pass finishes its queue.
	var otherChannel, otherAd int64
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.channels(title,chat_id) VALUES('Other channel','@ours_other') RETURNING id`).Scan(&otherChannel))
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.ad_posts(channel_id,title,html,invite_link)
 VALUES($1,'Ad B','hi','https://t.me/+ADVERTB') RETURNING id`, otherChannel).Scan(&otherAd))
	otherRun, err := s.CreateBroadcastRun(ctx, domain.BroadcastRun{Name: "small pass", ChannelID: &otherChannel,
		Status: domain.RunRunning, DelayMin: 5, DelayMax: 10}, []SendPlan{{c1.ID, otherAd}})
	must(err)
	firstSend, firstTurn, ok, err := s.ClaimBroadcastSend(ctx, at, 2001)
	must(err)
	if !ok || firstTurn.ID != runs[0].ID {
		t.Fatalf("the earlier repeated pass must receive the first turn: %+v", firstTurn)
	}
	_, nextTurn, ok, err := s.ClaimBroadcastSend(ctx, at, 2002)
	must(err)
	if !ok || nextTurn.ID != otherRun {
		t.Fatalf("the other channel must receive the next turn: %+v", nextTurn)
	}

	must(s.DelayUserbot(ctx, 2003, at.Add(time.Minute), "bot_api"))
	activity, err := s.BroadcastActivities(ctx, at)
	must(err)
	activeRuns := map[int64]int64{}
	sharedWait := false
	for _, a := range activity {
		if a.RunID != nil {
			activeRuns[a.UserID] = *a.RunID
		}
		if a.UserID == 2003 && a.PauseReason == "bot_api" && a.PauseUntil != nil {
			sharedWait = true
		}
	}
	if activeRuns[2001] != firstTurn.ID || activeRuns[2002] != otherRun || !sharedWait {
		t.Fatal("activity panel must show both active passes and the shared Bot API wait")
	}

	// A join request belongs to a chat and account. A retry or another
	// account's approval must not release the deferred send.
	otherSends, err := s.BroadcastSends(ctx, otherRun)
	must(err)
	joinSend := otherSends[0]
	must(s.WaitForBroadcastJoin(ctx, joinSend.ID, at.Add(24*time.Hour), at.Add(10*time.Minute)))
	waiting, err := s.BroadcastRun(ctx, otherRun)
	must(err)
	if waiting.AwaitingJoin != 1 || waiting.Failed != 0 || waiting.Queued != 0 {
		t.Fatalf("join must be separate from both errors and the ready queue: %+v", waiting)
	}
	if done, err := s.FinishRunIfDone(ctx, otherRun); err != nil || done {
		t.Fatalf("run must wait for entry approval: ended=%v err=%v", done, err)
	}
	if n, err := s.RetryBroadcastSends(ctx, otherRun); err != nil || n != 0 {
		t.Fatalf("bulk retry must skip join requests: n=%d err=%v", n, err)
	}
	must(s.ConfirmBroadcastJoin(ctx, joinSend.ChatID, 3000, at))
	stillWaiting, err := s.BroadcastSend(ctx, joinSend.ID)
	must(err)
	if stillWaiting.Status != domain.SendAwaitingJoin {
		t.Fatal("a different account cannot release a pending send")
	}
	chatID, _, err := s.TakeBroadcastJoinCheck(ctx, 2002, at.Add(10*time.Minute), at.Add(20*time.Minute))
	must(err)
	if chatID != joinSend.ChatID {
		t.Fatal("membership check must target the assigned account and chat")
	}
	must(s.ConfirmBroadcastJoin(ctx, chatID, 2002, at.Add(11*time.Minute)))
	released, err := s.BroadcastSend(ctx, joinSend.ID)
	must(err)
	if released.Status != domain.SendQueued || released.UserbotID == nil || *released.UserbotID != 2002 {
		t.Fatal("confirmed membership must resume the original send on the approved account")
	}
	reclaimed, _, ok, err := s.ClaimBroadcastSend(ctx, at.Add(12*time.Minute), 2002)
	must(err)
	if !ok || reclaimed.ID != joinSend.ID {
		t.Fatal("the approved account must be able to claim the resumed send")
	}
	must(s.WaitForBroadcastJoin(ctx, reclaimed.ID, at.Add(24*time.Hour), at.Add(20*time.Minute)))
	expired, err := s.ExpireBroadcastJoinWaits(ctx, at.Add(25*time.Hour))
	must(err)
	if len(expired) != 1 || expired[0] != otherRun {
		t.Fatalf("the run must be eligible to close after the join window expires: %v", expired)
	}
	if pending, err := s.BroadcastJoinPending(ctx, joinSend.ChatID, 2002); err != nil || !pending {
		t.Fatalf("a later pass must remember the outstanding request: pending=%v err=%v", pending, err)
	}

	// A membership rejection is terminal for the send, never a global ban.
	must(s.MarkMembershipDenied(ctx, firstSend.ID))
	denied, err := s.BroadcastSend(ctx, firstSend.ID)
	must(err)
	dest, err := s.BroadcastChat(ctx, firstSend.ChatID)
	must(err)
	stats, err := s.BroadcastStats(ctx, time.Now().Add(-time.Hour))
	must(err)
	if !denied.MembershipDenied || denied.Retryable || dest.BlacklistedAt != nil || !dest.Enabled || dest.RestrictedAccounts != 1 || stats[2001].Denied != 1 {
		t.Fatal("incorrect scope of membership denial")
	}
	if n, err := s.RetryBroadcastSends(ctx, firstTurn.ID); err != nil || n != 0 {
		t.Fatal("membership denial was retried")
	}
	if _, err := s.PauseAllBroadcastRuns(ctx); err != nil {
		t.Fatal(err)
	}
	stopped, err := s.BroadcastRun(ctx, otherRun)
	must(err)
	if stopped.Status != domain.RunPaused {
		t.Fatal("bulk pause missed a running pass")
	}

	// An existing chat remains bound to its history.
	must(s.MarkChatJoined(ctx, c2.ID, "Chat Two", 3000000001))
	c2.Ref = "@chat_three"
	if _, err = s.SaveBroadcastChat(ctx, c2); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("replacing a chat must retain its history: %v", err)
	}

	must(s.SaveUserbotSession(ctx, 1, []byte("sealed")))
	must(s.SaveUserbotSession(ctx, 1, []byte("sealed2")))
	must(s.SaveUserbotSession(ctx, 2, []byte("another account")))
	if data, err := s.UserbotSession(ctx, 1); err != nil || string(data) != "sealed2" {
		t.Fatalf("session: %q %v", data, err)
	}
	must(s.DeleteUserbotSession(ctx, 1))
	if data, err := s.UserbotSession(ctx, 2); err != nil || string(data) != "another account" {
		t.Fatalf("second session was changed: %q %v", data, err)
	}
	if count, err := s.InitUserbotSlots(ctx, 1); err != nil || count != 2 {
		t.Fatalf("slot initialization did not preserve existing account: %d %v", count, err)
	}
	_, err = s.InitUserbotSlots(ctx, 12)
	must(err)
	if slot, err := s.AllocateUserbotSlot(ctx, nil, nil, false); err != nil || slot != 13 {
		t.Fatalf("could not allocate slot beyond former limit: %d %v", slot, err)
	}
	slot, err := s.AllocateUserbotSlot(ctx, []byte("sealed import"), []byte("sealed proxy"), true)
	must(err)
	if data, err := s.UserbotSession(ctx, slot); err != nil || string(data) != "sealed import" {
		t.Fatalf("import and slot were not persisted together: %v", err)
	}
	if proxy, paused, err := s.UserbotSettings(ctx, slot); err != nil || !paused || string(proxy) != "sealed proxy" {
		t.Fatal("missing slot settings")
	}
	must(s.SetUserbotProxy(ctx, slot, nil))
	if proxy, paused, err := s.UserbotSettings(ctx, slot); err != nil || !paused || proxy != nil {
		t.Fatal("removing a proxy must preserve the pause")
	}
	if count, err := s.InitUserbotSlots(ctx, 3); err != nil || count != slot {
		t.Fatalf("the expanded pool did not survive initialization: %d %v", count, err)
	}
	if _, err := s.UserbotSession(ctx, 1); err == nil {
		t.Fatal("the session must be gone")
	}
	if err = s.DeleteBroadcastChat(ctx, c1.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("deleting a chat with history must be refused: %v", err)
	}
}
