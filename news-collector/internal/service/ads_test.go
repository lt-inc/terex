package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/extract"
	"terex/news-collector/internal/repository/feed"
	"terex/news-collector/internal/repository/llm"
	"terex/news-collector/internal/repository/postgres"
	"terex/news-collector/internal/repository/safehttp"
	"terex/news-collector/internal/repository/telegram"
)

// Needs a disposable PostgreSQL: it drops the news_collector schema. Never point it at production.
func TestAdLifecycle(t *testing.T) {
	dsn := os.Getenv("NEWS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NEWS_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	store, err := postgres.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	_ = store.Exec(ctx, `DROP SCHEMA IF EXISTS news_collector CASCADE`)
	for range 2 {
		if err = store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var calls []string
	var sentCaption string
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		mu.Lock()
		calls = append(calls, method)
		mu.Unlock()
		switch method {
		case "createChatInviteLink":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"invite_link":"https://t.me/+joinme","name":"x"}}`))
		case "sendPhoto":
			_ = r.ParseMultipartForm(1 << 20)
			mu.Lock()
			sentCaption = r.FormValue("caption")
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":9}}`))
		case "revokeChatInviteLink":
			_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123456789,"username":"news_bot","type":"channel","title":"My News","status":"administrator","can_post_messages":true}}`))
		}
	}))
	defer tg.Close()
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	sealer, _ := NewSealer(key)
	svc := New(DefaultConfig(), store, &feed.Client{HTTP: safehttp.New(time.Second, true)}, &extract.Client{HTTP: safehttp.New(time.Second, true)},
		llm.New("", "", ""), telegram.New(tg.URL), sealer, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ch, err := svc.SaveChannel(ctx, domain.Channel{Title: "My News", ChatID: "@my_news", BotToken: goodToken})
	if err != nil {
		t.Fatal(err)
	}
	src, _ := svc.CreateSource(ctx, domain.Source{Name: "s", Kind: domain.SourceGNews, Query: "x", Enabled: true})
	flow, err := svc.SaveFlow(ctx, domain.Flow{Name: "F", ChannelID: &ch.ID, SourceIDs: []int64{src.ID}})
	if err != nil {
		t.Fatal(err)
	}
	var postIDs []int64
	for i, title := range []string{"Old & news", "Middle", "Newest"} {
		id, err := store.CreatePost(ctx, domain.Post{FlowID: flow.ID, Title: title, Text: "body", Links: []domain.Link{}, Status: domain.PostPending})
		if err != nil {
			t.Fatal(err)
		}
		if err = store.Exec(ctx, `UPDATE news_collector.posts SET status='published', message_id=$2, published_at=now()-make_interval(hours=>$3) WHERE id=$1`, id, 100+i, 10-i); err != nil {
			t.Fatal(err)
		}
		postIDs = append(postIDs, id)
	}

	img, err := svc.SaveAdImage(ctx, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveAdImage(ctx, []byte("<svg/>")); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("non-image uploads must be refused")
	}
	tpl, err := svc.SaveAdTemplate(ctx, domain.AdTemplate{ChannelID: ch.ID, Name: "Main", Body: sampleTemplate, NewsCount: 2, ImageID: &img})
	if err != nil {
		t.Fatal(err)
	}

	// default items: the two newest posts, newest first, titles escaped
	pre, err := svc.PreviewAd(ctx, AdInput{TemplateID: tpl.ID})
	if err != nil || len(pre.Items) != 2 || pre.Items[0].PostID != postIDs[2] || pre.Items[0].URL != "https://t.me/my_news/102" || pre.Limit != captionLimit {
		t.Fatalf("preview: %v %+v", err, pre)
	}
	if !strings.Contains(pre.HTML, previewInvite) {
		t.Fatal("the preview must use a stand-in link")
	}
	if _, err = svc.PreviewAd(ctx, AdInput{TemplateID: tpl.ID, Items: []domain.AdItem{{PostID: 999999}}}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("a post of another channel must be refused")
	}

	ad, err := svc.CreateAd(ctx, AdInput{TemplateID: tpl.ID, Title: "Канал Васи 20.11", Items: []domain.AdItem{{PostID: postIDs[0]}, {PostID: postIDs[1], Text: "Кто? <tg-spoiler>Он</tg-spoiler>"}}})
	if err != nil {
		t.Fatal(err)
	}
	if ad.InviteLink != "https://t.me/+joinme" || !strings.Contains(ad.HTML, `<a href="https://t.me/+joinme">`) || !strings.Contains(ad.HTML, "Old &amp; news") || ad.ImageID == nil {
		t.Fatalf("created ad: %+v", ad)
	}

	// joins through the link, a repeated join, an unrelated link and a leave
	bots := &adBots{channels: map[string]int64{"@my_news": ch.ID}}
	member := func(user int64, from, to, link string) telegram.Update {
		u := telegram.Update{ChatMember: &telegram.ChatMemberUpdated{Chat: telegram.UpdateChat{ID: -100500, Username: "my_news"}, Date: time.Now().Unix(),
			OldChatMember: telegram.MemberState{Status: from, User: telegram.User{ID: user}}, NewChatMember: telegram.MemberState{Status: to, User: telegram.User{ID: user}}}}
		if link != "" {
			u.ChatMember.InviteLink = &telegram.InviteLink{InviteLink: link}
		}
		return u
	}
	for _, u := range []telegram.Update{
		member(1, "left", "member", "https://t.me/+joinme"),
		member(2, "left", "member", "https://t.me/+joinme"),
		member(3, "left", "member", "https://t.me/+other"),
		member(2, "member", "left", ""),
		member(1, "member", "left", ""),
		member(1, "left", "member", "https://t.me/+joinme"),
		{Message: &telegram.Message{Chat: telegram.UpdateChat{ID: 42, Type: "private"}, From: &telegram.User{ID: 42, Username: "boss"}, Text: "/start"}},
	} {
		if err = svc.handleUpdate(ctx, bots, 123456789, u); err != nil {
			t.Fatal(err)
		}
	}
	ad, _ = svc.GetAd(ctx, ad.ID)
	if ad.Joins != 2 || ad.Active != 1 || ad.LastJoinAt == nil {
		t.Fatalf("joins=%d active=%d, want 2 and 1", ad.Joins, ad.Active)
	}

	// editing items re-renders with the same link; an over-long text is refused
	ad, err = svc.EditAd(ctx, ad.ID, AdPatch{Items: &[]domain.AdItem{{PostID: postIDs[2], Text: "Свежее"}}})
	if err != nil || len(ad.Items) != 1 || !strings.Contains(ad.HTML, "Свежее") || !strings.Contains(ad.HTML, "+joinme") {
		t.Fatalf("edit items: %v %+v", err, ad)
	}
	long := strings.Repeat("я", 1100)
	if _, err = svc.EditAd(ctx, ad.ID, AdPatch{HTML: &long}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("a caption over 1024 characters must be refused")
	}

	// sending needs a person who started the bot
	if err = svc.SendAd(ctx, ad.ID, 77); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown recipient: %v", err)
	}
	if err = svc.SendAd(ctx, ad.ID, 42); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if sentCaption != ad.HTML {
		t.Errorf("sent caption %q", sentCaption)
	}
	mu.Unlock()

	if ad, err = svc.ArchiveAd(ctx, ad.ID, true); err != nil || ad.Status != domain.AdArchived {
		t.Fatalf("archive: %v %s", err, ad.Status)
	}
	if list, _ := svc.ListAds(ctx, domain.AdActive, 10); len(list) != 0 {
		t.Fatal("an archived ad is not active")
	}
	if ad, err = svc.RevokeAd(ctx, ad.ID); err != nil || ad.Status != domain.AdRevoked || ad.Joins != 2 {
		t.Fatalf("revoke: %v %+v", err, ad)
	}

	// deleting the template keeps the advert and its text
	if err = svc.DeleteAdTemplate(ctx, tpl.ID); err != nil {
		t.Fatal(err)
	}
	if ad, err = svc.GetAd(ctx, ad.ID); err != nil || ad.TemplateID != nil || ad.HTML == "" {
		t.Fatalf("ad after template deletion: %v %+v", err, ad)
	}

	// the seed import is idempotent
	seeds := []AdSeed{{Channel: "@MY_NEWS", Name: "Seeded", Body: sampleTemplate, NewsCount: 3, ImageBase64: base64.StdEncoding.EncodeToString(append([]byte("\xff\xd8\xff\xe0"), make([]byte, 64)...))}}
	for i, want := range [][2]int{{1, 0}, {0, 1}} {
		created, skipped, err := svc.SeedAdTemplates(ctx, seeds)
		if err != nil || created != want[0] || skipped != want[1] {
			t.Fatalf("seed run %d: %v created=%d skipped=%d", i, err, created, skipped)
		}
	}
	raw, _ := json.Marshal(calls)
	if !strings.Contains(string(raw), "createChatInviteLink") || !strings.Contains(string(raw), "revokeChatInviteLink") {
		t.Errorf("telegram calls: %s", raw)
	}
}
