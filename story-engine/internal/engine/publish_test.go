package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"terex/proto/publicationmetadata"
	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/script"
)

func TestPanelPublishesToChosenAccountsOncePerAccount(t *testing.T) {
	manual := flow
	manual.AccountIDs = nil
	e, _, tx, _ := newEngine(t, true, manual)
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	if _, err := e.Publish(context.Background(), s.ID, PublishRequest{AccountIDs: []int64{3}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a story without a video cannot be published: %v", err)
	}
	e.RunQueued(context.Background())
	if got, _ := e.Get(s.ID); got.Status != StatusRendered || len(tx.got) != 0 {
		t.Fatalf("a flow without accounts must stop at rendered: %+v", got)
	}
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	got, err := e.Publish(context.Background(), s.ID, PublishRequest{AccountIDs: []int64{3, 4, 3}, ApproveMode: "auto_approve", StartAt: &at})
	if err != nil || got.Status != StatusSubmitted || len(got.Published) != 1 || got.Published[0].By != "panel" {
		t.Fatalf("%v %+v", err, got)
	}
	if sub := tx.got[0]; len(sub.AccountIDs) != 2 || sub.ApproveMode != "auto_approve" || !sub.StartAt.Equal(at) {
		t.Fatalf("submission %+v", sub)
	}
	if _, err := e.Publish(context.Background(), s.ID, PublishRequest{AccountIDs: []int64{4}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the same account twice must be refused: %v", err)
	}
	if got, err = e.Publish(context.Background(), s.ID, PublishRequest{AccountIDs: []int64{5}}); err != nil || len(got.Published) != 2 {
		t.Fatalf("another account is fine: %v %+v", err, got.Published)
	}
	var persisted Story
	if err := e.Store.GetJSON(context.Background(), key(s.ID), &persisted); err != nil || len(persisted.Published) != 2 {
		t.Fatalf("publications not persisted: %v %+v", err, persisted.Published)
	}
}

func TestFlowSubmitsOnceEvenWhenRetried(t *testing.T) {
	e, _, tx, _ := newEngine(t, true, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	e.RunQueued(context.Background())
	st, _ := e.Get(s.ID)
	st.Status = StatusFailed // e.g. an operator marked it after a later problem
	_ = e.save(context.Background(), &st)
	_ = e.Retry(context.Background(), s.ID)
	e.RunQueued(context.Background())
	if len(tx.got) != 1 {
		t.Fatalf("the flow must publish a story once, got %d jobs", len(tx.got))
	}
}

func TestFreeFormTopicIsResolvedBySearch(t *testing.T) {
	e, _, _, _ := newEngine(t, true, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "битва под москвой")
	e.RunQueued(context.Background())
	got, _ := e.Get(s.ID)
	if got.Topic != "Битва за Москву" || got.Query != "битва под москвой" || got.Status != StatusSubmitted {
		t.Fatalf("%+v", got)
	}
}

func TestThemeProposesExistingUnusedArticles(t *testing.T) {
	themed := Flow{ID: "th", Name: "Theme", Language: "ru", Theme: "сражения", DailyLimit: 3, Enabled: true}
	e, _, _, _ := newEngine(t, true, themed)
	if _, err := e.Enqueue(context.Background(), "th", "A"); err != nil {
		t.Fatal(err)
	}
	s, err := e.Enqueue(context.Background(), "th", "")
	if err != nil || s.Topic != "Курская битва" {
		t.Fatalf("invented and used titles must be skipped: %v %q", err, s.Topic)
	}
}

func TestFlowsAreStoredAndSeedOnlyBootstraps(t *testing.T) {
	e, _, _, _ := newEngine(t, true, flow)
	if err := e.LoadFlows(context.Background()); err != nil {
		t.Fatal(err)
	}
	created, err := e.SaveFlow(context.Background(), Flow{Name: " Космос ", Theme: "космонавтика", DailyLimit: 1, Enabled: true, AccountIDs: []int64{2, 2}, Voice: "eugene"})
	if err != nil || !strings.HasPrefix(created.ID, "flow-") || created.Name != "Космос" || len(created.AccountIDs) != 1 || created.ApproveMode != "by_approve" {
		t.Fatalf("%v %+v", err, created)
	}
	if _, err := e.SaveFlow(context.Background(), Flow{ID: "missing", Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("updating an unknown flow: %v", err)
	}
	for _, bad := range []Flow{{Name: ""}, {Name: "x", Voice: "robot"}, {Name: "x", Enabled: true, DailyLimit: 1}, {Name: "x", ApproveMode: "now"}} {
		if _, err := e.SaveFlow(context.Background(), bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v must be refused: %v", bad, err)
		}
	}
	// A fresh process with a different seed reads what the panel saved.
	fresh := New(&Engine{Store: e.Store, Flows: []Flow{{ID: "seed", Name: "Seed"}}})
	if err := fresh.LoadFlows(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := fresh.Flow("seed"); ok {
		t.Fatal("the seed must not come back once flows are stored")
	}
	if f, ok := fresh.Flow(created.ID); !ok || f.Theme != "космонавтика" {
		t.Fatalf("stored flow lost: %+v", f)
	}
	s, _ := fresh.Enqueue(context.Background(), created.ID, "Восток-1")
	if err := fresh.DeleteFlow(context.Background(), created.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a flow with queued stories must not be deleted: %v", err)
	}
	st, _ := fresh.Get(s.ID)
	st.Status = StatusRendered
	_ = fresh.save(context.Background(), &st)
	if err := fresh.DeleteFlow(context.Background(), created.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := fresh.Flow(created.ID); ok {
		t.Fatal("deleted flow still listed")
	}
}

func TestMetadataFitsYouTubeLimits(t *testing.T) {
	s := &Story{Script: &script.Script{Title: "Битва <за> Москву", Description: "Коротко.", Hashtags: []string{"#история", "СССР"},
		Sources: []string{"Битва за Москву — https://ru.wikipedia.org/wiki/x"}}}
	for i := 0; i < 80; i++ {
		s.Pictures = append(s.Pictures, commons.Image{Title: fmt.Sprintf("File:Очень длинное название фотографии номер %d.jpg", i),
			Author: "Неизвестный фотограф военного времени", License: "Public domain", PageURL: fmt.Sprintf("https://commons.wikimedia.org/wiki/File:%d", i)})
	}
	title, desc, tags := Metadata(s)
	if strings.ContainsAny(title, "<>") || len(tags) != 2 || tags[0] != "история" {
		t.Fatalf("%q %v", title, tags)
	}
	if err := publicationmetadata.Validate(title, publicationmetadata.Compose(desc, tags)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(desc, "Изображения") || !strings.HasSuffix(desc, "Ролик создан с помощью ИИ.") || !strings.Contains(desc, "• …") {
		t.Fatalf("attribution must be cut from the end and keep the AI notice:\n%s", desc)
	}
}
