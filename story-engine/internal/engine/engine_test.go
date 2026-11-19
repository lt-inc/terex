package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/llm"
	"terex/story-engine/internal/pipeline"
	"terex/story-engine/internal/produce"
	"terex/story-engine/internal/script"
	"terex/story-engine/internal/store"
	"terex/story-engine/internal/terex"
	"terex/story-engine/internal/wiki"
)

const sentenceText = "Событие номер %d произошло в известном городе при участии многих людей и техники"

func articleText() string {
	var b strings.Builder
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&b, sentenceText+". ", i)
	}
	return b.String()
}

type fakeWiki struct {
	members []string
	search  map[string][]string // query -> titles
}

func (f fakeWiki) Fetch(_ context.Context, title string) (wiki.Article, error) {
	if title == "Нет такой" {
		return wiki.Article{}, fmt.Errorf("not found")
	}
	if strings.HasPrefix(title, "битва под") {
		return wiki.Article{}, fmt.Errorf("%w: %q", wiki.ErrNotFound, title)
	}
	return wiki.Article{Title: title, URL: "https://ru.wikipedia.org/wiki/" + title, Extract: articleText()}, nil
}
func (f fakeWiki) CategoryMembers(context.Context, string, int) ([]string, error) {
	return f.members, nil
}
func (f fakeWiki) Search(_ context.Context, q string, _ int) ([]string, error) {
	return f.search[q], nil
}
func (f fakeWiki) Resolve(_ context.Context, titles []string) ([]string, error) {
	var out []string
	for _, t := range titles {
		if !strings.HasPrefix(t, "Выдумка") {
			out = append(out, t)
		}
	}
	return out, nil
}

type fakeCommons struct{}

func (fakeCommons) Search(_ context.Context, q string, _ int) ([]commons.Image, error) {
	return []commons.Image{{Title: "File:" + q + ".jpg", URL: "http://x/" + q, License: "Public domain"}}, nil
}
func (fakeCommons) ByTitles(context.Context, []string, int) ([]commons.Image, error) { return nil, nil }

type fakeRender struct{ calls int32 }

func (f *fakeRender) Render(_ context.Context, sc *script.Script, pics []commons.Image, out string) (produce.Result, error) {
	atomic.AddInt32(&f.calls, 1)
	if len(pics) != len(sc.Sentences) {
		return produce.Result{}, fmt.Errorf("pictures %d != sentences %d", len(pics), len(sc.Sentences))
	}
	os.MkdirAll(filepath.Dir(out), 0o755)
	os.WriteFile(out, []byte("mp4"), 0o644)
	os.WriteFile(strings.TrimSuffix(out, ".mp4")+".credits.txt", []byte("credits"), 0o644)
	return produce.Result{Video: out, Seconds: 70}, nil
}

type fakeTerex struct {
	got []terex.Submission
	err error
}

func (f *fakeTerex) CreateJob(_ context.Context, s terex.Submission) (string, error) {
	f.got = append(f.got, s)
	return "job-1", f.err
}

// llmServer answers the writer with a script quoting the fake article; evidenceOK=false makes the
// quotes up.
func llmServer(t *testing.T, evidenceOK bool, writerCalls *int32) *llm.Client {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content any } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) > 0 && strings.Contains(fmt.Sprint(req.Messages[0].Content), "редактор образовательного канала") {
			answer := `{"titles":["Выдумка 1","A","Курская битва"]}`
			json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": answer}}}})
			return
		}
		var sents []map[string]any
		for i := 1; i <= 10; i++ {
			ev := fmt.Sprintf(sentenceText, i)
			if !evidenceOK {
				ev = fmt.Sprintf("совершенно выдуманная цитата номер %d которой нет в статье", i)
			}
			sents = append(sents, map[string]any{"text": fmt.Sprintf("Текст %d", i), "tts_text": fmt.Sprintf("текст номер %d словами", i), "evidence": ev, "image_queries": []string{fmt.Sprintf("q%d", i), "other"}})
		}
		for i := range sents { // tts_text must not contain digits
			sents[i]["tts_text"] = "текст номер словами"
		}
		atomic.AddInt32(writerCalls, 1)
		answer, _ := json.Marshal(map[string]any{"title": "Заголовок", "kicker": "История", "description": "Описание", "hashtags": []string{"#a"}, "sentences": sents})
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": string(answer)}}}, "usage": map[string]any{"cost": 0.01}})
	}))
	t.Cleanup(s.Close)
	return llm.New(s.URL, "k")
}

func newEngine(t *testing.T, evidenceOK bool, flows ...Flow) (*Engine, *fakeRender, *fakeTerex, *int32) {
	var calls int32
	r, tx := &fakeRender{}, &fakeTerex{}
	c := llmServer(t, evidenceOK, &calls)
	e := New(&Engine{
		Store: store.Dir{Root: t.TempDir()}, LLM: c, Wiki: func(string) Wikipedia {
			return fakeWiki{members: []string{"A", "B"}, search: map[string][]string{"битва под москвой": {"Нет такой", "Битва за Москву"}}}
		},
		Picker: &pipeline.Picker{Commons: fakeCommons{}, LLM: c}, Render: r, Terex: tx,
		Models: Models{Writer: "w"}, Flows: flows, WorkDir: t.TempDir(),
		Now: func() time.Time { return time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC) },
	})
	return e, r, tx, &calls
}

var flow = Flow{ID: "ww2", Name: "WW2", Language: "ru", AccountIDs: []int64{7}, DailyLimit: 2, Enabled: true, Category: "Cat"}

func TestHappyPathRendersUploadsAndSubmits(t *testing.T) {
	e, r, tx, _ := newEngine(t, true, flow)
	s, err := e.Enqueue(context.Background(), "ww2", "Тема")
	if err != nil {
		t.Fatal(err)
	}
	e.RunQueued(context.Background())
	got, _ := e.Get(s.ID)
	if got.Status != StatusSubmitted || got.JobID != "job-1" || got.Error != "" {
		t.Fatalf("%+v", got)
	}
	if got.CostUSD <= 0 || got.Seconds != 70 || len(got.Pictures) != 10 {
		t.Fatalf("cost %v seconds %v pictures %d", got.CostUSD, got.Seconds, len(got.Pictures))
	}
	if r.calls != 1 || len(tx.got) != 1 || tx.got[0].AccountIDs[0] != 7 || tx.got[0].Title != "Заголовок" || !strings.Contains(tx.got[0].Description, "Изображения") {
		t.Fatalf("render %d submit %+v", r.calls, tx.got)
	}
	if _, err := e.Store.PresignGet(context.Background(), got.VideoKey, time.Hour); err != nil {
		t.Fatal(err)
	}
	var persisted Story
	if err := e.Store.GetJSON(context.Background(), key(s.ID), &persisted); err != nil || persisted.Status != StatusSubmitted {
		t.Fatalf("state not persisted: %v %+v", err, persisted)
	}
}

func TestInventedEvidenceSkipsTheStory(t *testing.T) {
	e, r, tx, calls := newEngine(t, false, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	e.RunQueued(context.Background())
	got, _ := e.Get(s.ID)
	if got.Status != StatusSkipped || r.calls != 0 || len(tx.got) != 0 {
		t.Fatalf("%+v render %d", got, r.calls)
	}
	if *calls != 2 {
		t.Fatalf("writer must get one retry with feedback, got %d calls", *calls)
	}
}

func TestMissingArticleFailsAndRetryRequeues(t *testing.T) {
	e, _, _, _ := newEngine(t, true, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "Нет такой")
	e.RunQueued(context.Background())
	got, _ := e.Get(s.ID)
	if got.Status != StatusFailed || got.Error == "" {
		t.Fatalf("%+v", got)
	}
	if err := e.Retry(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.Get(s.ID); again.Status != StatusQueued || again.Error != "" {
		t.Fatalf("%+v", again)
	}
	if err := e.Retry(context.Background(), "nope"); err == nil {
		t.Fatal("unknown story")
	}
}

func TestTerexFailureKeepsTheRenderedVideoAndRetryDoesNotRerender(t *testing.T) {
	e, r, tx, _ := newEngine(t, true, flow)
	tx.err = fmt.Errorf("terex down")
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	e.RunQueued(context.Background())
	got, _ := e.Get(s.ID)
	if got.Status != StatusFailed || got.VideoKey == "" || got.Script == nil {
		t.Fatalf("a failed submit must keep video and script for a retry: %+v", got)
	}
	tx.err = nil
	if err := e.Retry(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	e.RunQueued(context.Background())
	again, _ := e.Get(s.ID)
	if again.Status != StatusSubmitted || again.JobID != "job-1" {
		t.Fatalf("%+v", again)
	}
	if r.calls != 1 {
		t.Fatalf("the video must not be rendered twice, rendered %d times", r.calls)
	}
}

func TestTickRespectsLimitEnabledAndUsedTopics(t *testing.T) {
	off := flow
	off.ID, off.Enabled = "off", false
	e, _, _, _ := newEngine(t, true, flow, off)
	for i := 0; i < 5; i++ {
		e.Tick(context.Background())
	}
	var n int
	topics := map[string]bool{}
	for _, s := range e.List() {
		if s.FlowID == "off" {
			t.Fatal("disabled flow must not start stories")
		}
		n++
		topics[s.Topic] = true
	}
	// Daily limit is 2 and the category has two topics: both used, once each.
	if n != 2 || len(topics) != 2 {
		t.Fatalf("stories %d topics %v", n, topics)
	}
}

func TestLoadRequeuesInterruptedStories(t *testing.T) {
	e, _, _, _ := newEngine(t, true, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	stuck := s
	stuck.Status = StatusRunning
	if err := e.Store.PutJSON(context.Background(), key(s.ID), &stuck); err != nil {
		t.Fatal(err)
	}
	fresh := New(&Engine{Store: e.Store, Flows: e.Flows})
	if err := fresh.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := fresh.Get(s.ID); got.Status != StatusQueued {
		t.Fatalf("a story that was running when the process died must restart: %s", got.Status)
	}
}

func TestLoadGivesUpOnAStoryThatKeepsKillingTheProcess(t *testing.T) {
	e, _, _, _ := newEngine(t, true, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	stuck := s
	stuck.Status, stuck.Attempts = StatusRunning, 3
	if err := e.Store.PutJSON(context.Background(), key(s.ID), &stuck); err != nil {
		t.Fatal(err)
	}
	fresh := New(&Engine{Store: e.Store, Flows: e.Flows})
	if err := fresh.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := fresh.Get(s.ID); got.Status != StatusFailed || got.Error == "" {
		t.Fatalf("a story interrupted three times must be failed, not retried forever: %+v", got)
	}
}

func TestPublishDelaySpacesStories(t *testing.T) {
	f := flow
	f.PublishDelayHours = 5
	f.DailyLimit = 3
	e, _, _, _ := newEngine(t, true, f)
	a, _ := e.Enqueue(context.Background(), "ww2", "A")
	b, _ := e.Enqueue(context.Background(), "ww2", "B")
	if b.PublishAt.Sub(*a.PublishAt) != 5*time.Hour {
		t.Fatalf("%v %v", a.PublishAt, b.PublishAt)
	}
}
