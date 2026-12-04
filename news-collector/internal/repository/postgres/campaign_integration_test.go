package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"terex/news-collector/internal/domain"
)

func TestCampaignQueuesOnlyCurrentAuthorizedSlot(t *testing.T) {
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
	var db string
	must(s.pool.QueryRow(ctx, `SELECT current_database()`).Scan(&db))
	if !strings.HasSuffix(db, "_test") {
		t.Fatal("campaign integration needs a disposable *_test database")
	}
	must(s.Migrate(ctx))

	key := time.Now().UnixNano()
	ref := "@campaign_test"
	var channelID, adID int64
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.channels(title,chat_id) VALUES('Test campaign',$1::bigint::text) RETURNING id`, key).Scan(&channelID))
	must(s.pool.QueryRow(ctx, `INSERT INTO news_collector.ad_posts(channel_id,title,html,invite_link)
 VALUES($1,'Test creative','Hi','https://t.me/+test'||$2::bigint::text) RETURNING id`, channelID, key).Scan(&adID))
	const source = "https://campaign.example/placements.json"
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.broadcast_runs WHERE campaign_channel_id=$1`, channelID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.channels WHERE id=$1`, channelID)
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.broadcast_chats WHERE telegram_id=$1`, key)
		_, _ = s.pool.Exec(ctx, `DELETE FROM news_collector.chat_catalog_sources WHERE url=$1`, source)
	})

	rows := []domain.CatalogEntry{
		{Ref: ref, Title: "Нейросети и агенты", Kind: "group", Language: "ru", TelegramID: key, Members: 180, SourceURL: source},
		{Ref: "@campaign_unapproved", Title: "Нейросети без разрешения", Kind: "group", Language: "ru", TelegramID: key + 1, Members: 900, SourceURL: source},
	}
	now := time.Now().UTC()
	permission := domain.CatalogPermission{
		Ref: ref, TelegramID: key, ChannelID: channelID, RulesURL: "https://campaign.example/rules",
		AllowText: true, RepeatHours: 24, ValidFrom: now.Add(-time.Hour), ExpiresAt: now.Add(48 * time.Hour),
	}
	must(s.ReplaceCatalog(ctx, source, rows, []domain.CatalogPermission{permission}))
	must(s.ReplaceGitHubCatalog(ctx, source, "MIT", nil))
	found, err := s.SearchCatalog(ctx, "НЕЙРОСЕТИ", "ru")
	must(err)
	if len(found) != 2 || found[0].Members != 900 {
		t.Fatalf("catalog search failed to find and rank both candidates: %+v", found)
	}

	cfg := domain.BroadcastCampaign{ChannelID: channelID, AdPostID: adID, IntervalHours: 3, Mode: "preview"}
	must(s.SaveCampaign(ctx, cfg))
	tick := now.Add(time.Second)
	preview, err := s.Campaign(ctx, channelID, tick)
	must(err)
	if len(preview.Placements) != 1 || preview.Placements[0].Ref != ref || preview.Placements[0].Status != "ready" {
		t.Fatalf("unexpected campaign preview: %+v", preview.Placements)
	}
	must(s.QueueCampaigns(ctx, tick))
	count := func() int {
		t.Helper()
		var n int
		must(s.pool.QueryRow(ctx, `SELECT count(*) FROM news_collector.broadcast_campaign_slots WHERE channel_id=$1`, channelID).Scan(&n))
		return n
	}
	if count() != 0 {
		t.Fatal("preview materialized a send")
	}
	cfg.Mode = "active"
	must(s.SaveCampaign(ctx, cfg))
	must(s.QueueCampaigns(ctx, tick))
	must(s.QueueCampaigns(ctx, tick))
	if count() != 1 {
		t.Fatal("a duplicate or unapproved slot was materialized")
	}

	send, run, claimed, err := s.ClaimBroadcastSend(ctx, tick, 424242)
	must(err)
	if !claimed || run.CampaignChannelID == nil || *run.CampaignChannelID != channelID || send.ChatRef != ref {
		t.Fatalf("unexpected claim: %+v %+v", send, run)
	}
	allowed, err := s.CanSendBroadcast(ctx, send.ID)
	must(err)
	if !allowed {
		t.Fatal("current permission should authorize this slot")
	}

	changed := permission
	changed.TopicID = 29
	must(s.ReplaceCatalog(ctx, source, rows, []domain.CatalogPermission{changed}))
	allowed, err = s.CanSendBroadcast(ctx, send.ID)
	must(err)
	if allowed {
		t.Fatal("a new topic must not authorize the old slot")
	}

	must(s.ReplaceCatalog(ctx, source, rows, nil))
	allowed, err = s.CanSendBroadcast(ctx, send.ID)
	must(err)
	if allowed {
		t.Fatal("revocation must stop a send that was already claimed")
	}

	// Simulate an earlier confirmed send becoming due again and a fresh source.
	must(s.MarkSendSent(ctx, send.ID, 424242, "https://t.me/campaign_test/424242"))
	must(s.ReplaceCatalog(ctx, source, rows, []domain.CatalogPermission{permission}))
	must(s.QueueCampaigns(ctx, tick))
	if count() != 1 {
		t.Fatal("the successful placement was repeated before the allowed interval")
	}
	later := now.Add(25 * time.Hour)
	_, err = s.pool.Exec(ctx, `UPDATE news_collector.chat_catalog_sources SET refreshed_at=$1 WHERE url=$2`, later, source)
	must(err)
	must(s.QueueCampaigns(ctx, later))
	if count() != 2 {
		t.Fatal("an eligible placement did not repeat after the allowed interval")
	}
}
