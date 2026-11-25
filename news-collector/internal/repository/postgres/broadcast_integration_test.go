package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"terex/news-collector/internal/domain"
)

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

	c1, err := s.SaveBroadcastChat(ctx, domain.BroadcastChat{Ref: "@chat_one", Keywords: []string{"#реклама"}, Enabled: true, CooldownHours: 24})
	must(err)
	c2, err := s.SaveBroadcastChat(ctx, domain.BroadcastChat{Ref: "@chat_two", Enabled: true})
	must(err)
	if _, err = s.SaveBroadcastChat(ctx, domain.BroadcastChat{Ref: "@chat_one", Enabled: true}); err == nil {
		t.Fatal("a duplicate chat must be refused")
	}
	if len(c1.Keywords) != 1 || c1.Keywords[0] != "#реклама" || c2.Keywords == nil {
		t.Fatalf("keywords not stored: %+v %+v", c1.Keywords, c2.Keywords)
	}

	runID, err := s.CreateBroadcastRun(ctx, domain.BroadcastRun{Name: "pass", Status: domain.RunRunning, DelayMin: 5, DelayMax: 10},
		[]SendPlan{{c1.ID, adID}, {c2.ID, adID}})
	must(err)

	now := time.Now()
	send, run, ok, err := s.ClaimBroadcastSend(ctx, now)
	must(err)
	if !ok || send.ChatID != c1.ID || send.Status != domain.SendSending || run.ID != runID || run.Queued != 2 {
		t.Fatalf("claim: ok=%v send=%+v run=%+v", ok, send, run)
	}
	must(s.SetSendLink(ctx, send.ID, "https://t.me/+SEND1"))
	must(s.MarkSendSent(ctx, send.ID, 77, "https://t.me/+SEND1"))
	must(s.SetBroadcastRunNext(ctx, runID, now.Add(time.Hour)))
	if _, _, ok, err = s.ClaimBroadcastSend(ctx, now); err != nil || ok {
		t.Fatalf("the pause must hold the next send back: ok=%v err=%v", ok, err)
	}
	_, _, ok, err = s.ClaimBroadcastSend(ctx, now.Add(2*time.Hour))
	must(err)
	if !ok {
		t.Fatal("the second send must be claimable after the pause")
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
	due, err := s.SendsToCheck(ctx, time.Second, time.Hour, 10)
	must(err)
	if len(due) != 0 {
		t.Fatalf("nothing is due yet, got %d", len(due))
	}
	_, err = s.pool.Exec(ctx, `UPDATE news_collector.broadcast_sends SET sent_at=now()-interval '2 minutes' WHERE id=$1`, send.ID)
	must(err)
	if due, err = s.SendsToCheck(ctx, 90*time.Second, time.Hour, 10); err != nil || len(due) != 1 {
		t.Fatalf("one check due: %d %v", len(due), err)
	}
	must(s.SaveSendCheck(ctx, send.ID, false))
	if due, err = s.SendsToCheck(ctx, 90*time.Second, time.Hour, 10); err != nil || len(due) != 0 {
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
	must(s.MarkSendEnded(ctx, sends[1].ID, domain.SendFailed, "boom"))
	if done, err := s.FinishRunIfDone(ctx, runID); err != nil || !done {
		t.Fatalf("finish: %v %v", done, err)
	}
	if n, err := s.RetryBroadcastSends(ctx, runID); err != nil || n != 1 {
		t.Fatalf("retry: %d %v", n, err)
	}
	if n, err := s.RecoverBroadcastSends(ctx); err != nil || n != 0 {
		t.Fatalf("recover: %d %v", n, err)
	}

	// a changed reference means another chat that is not joined yet
	must(s.MarkChatJoined(ctx, c2.ID, "Chat Two"))
	c2.Ref = "@chat_three"
	c2, err = s.SaveBroadcastChat(ctx, c2)
	must(err)
	if c2.JoinedAt != nil {
		t.Fatal("a new reference must reset the join")
	}

	must(s.SaveUserbotSession(ctx, []byte("sealed")))
	must(s.SaveUserbotSession(ctx, []byte("sealed2")))
	if data, err := s.UserbotSession(ctx); err != nil || string(data) != "sealed2" {
		t.Fatalf("session: %q %v", data, err)
	}
	must(s.DeleteUserbotSession(ctx))
	if _, err := s.UserbotSession(ctx); err == nil {
		t.Fatal("the session must be gone")
	}
	must(s.DeleteBroadcastChat(ctx, c1.ID))
	if _, err = s.BroadcastSend(ctx, send.ID); err == nil {
		t.Fatal("deleting a chat removes its sends")
	}
}
