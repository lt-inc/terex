// Package engine runs the story farm: it keeps flows fed with topics and walks each story through
// article → script → fact-check → pictures → render → submit to terex.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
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

// maxAttempts is how many times a story may be interrupted by a crash before it is given up.
const maxAttempts = 3

const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusRendered  = "rendered"  // video is ready, nothing was submitted to terex
	StatusSubmitted = "submitted" // terex has a job for it
	StatusSkipped   = "skipped"   // the topic does not make a trustworthy video
	StatusFailed    = "failed"
)

// Flow is one niche: where topics come from and where the videos go.
type Flow struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Language string   `json:"language"` // wiki and voice language, "ru"
	Category string   `json:"category,omitempty"`
	Topics   []string `json:"topics,omitempty"` // explicit article titles, used before the category
	Voice    string   `json:"voice,omitempty"`
	Rate     string   `json:"rate,omitempty"`
	Extra    string   `json:"extra,omitempty"` // niche instructions for the writer
	Accounts []string `json:"accounts,omitempty"`
	// DailyLimit is how many stories the flow starts per UTC day. Enabled=false never starts any
	// on its own (stories can still be requested through the API).
	DailyLimit  int    `json:"daily_limit"`
	ApproveMode string `json:"approve_mode,omitempty"`
	Enabled     bool   `json:"enabled"`
	// PublishDelayHours spaces publications: story n of a day goes out n*delay hours after creation.
	PublishDelayHours int `json:"publish_delay_hours,omitempty"`
}

type Story struct {
	ID        string            `json:"id"`
	FlowID    string            `json:"flow_id"`
	Topic     string            `json:"topic"`
	Lang      string            `json:"lang"`
	Status    string            `json:"status"`
	Stage     string            `json:"stage,omitempty"`
	Error     string            `json:"error,omitempty"`
	CostUSD   float64           `json:"cost_usd"`
	Draft     *pipeline.Draft   `json:"draft,omitempty"` // written script before the fact-check; a retry resumes from it
	Script    *script.Script    `json:"script,omitempty"`
	Pictures  []commons.Image   `json:"pictures,omitempty"`
	Dropped   []string          `json:"dropped,omitempty"`
	WikiURL   string            `json:"wiki_url,omitempty"`
	VideoKey  string            `json:"video_key,omitempty"`
	CreditKey string            `json:"credits_key,omitempty"`
	Seconds   float64           `json:"seconds,omitempty"`
	JobID     string            `json:"terex_job_id,omitempty"`
	Attempts  int               `json:"attempts"`
	PublishAt *time.Time        `json:"publish_at,omitempty"`
	Created   time.Time         `json:"created"`
	Updated   time.Time         `json:"updated"`
	Extra     map[string]string `json:"extra,omitempty"`
}

type Models struct {
	Writer  string
	Checker string // empty = only the deterministic quote check
	Vision  string // empty = no vision check
}

type Wikipedia interface {
	Fetch(ctx context.Context, title string) (wiki.Article, error)
	CategoryMembers(ctx context.Context, category string, limit int) ([]string, error)
}

type Renderer interface {
	Render(ctx context.Context, sc *script.Script, pics []commons.Image, out string) (produce.Result, error)
}

type Submitter interface {
	CreateJob(ctx context.Context, s terex.Submission) (string, error)
}

type Engine struct {
	Store   store.Store
	LLM     *llm.Client
	Wiki    func(lang string) Wikipedia
	Picker  *pipeline.Picker
	Render  Renderer
	Terex   Submitter // nil = stop at "rendered"
	Models  Models
	Flows   []Flow
	WorkDir string
	// KeepOutput, when set, is a directory the finished video and credits are copied to.
	KeepOutput string
	Now        func() time.Time

	mu      sync.Mutex
	stories map[string]*Story
	busy    sync.Mutex // one story at a time: the node has little RAM
}

// New prepares an Engine built as a struct literal.
func New(e *Engine) *Engine {
	if e.Now == nil {
		e.Now = time.Now
	}
	e.stories = map[string]*Story{}
	return e
}

func key(id string) string { return "stories/" + id + "/story.json" }

// Load reads every story from the store. Stories that were running when the process died go back
// to the queue.
func (e *Engine) Load(ctx context.Context) error {
	keys, err := e.Store.List(ctx, "stories/")
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, k := range keys {
		if !strings.HasSuffix(k, "/story.json") {
			continue
		}
		var s Story
		if err := e.Store.GetJSON(ctx, k, &s); err != nil {
			slog.WarnContext(ctx, "unreadable story", "key", k, "err", err)
			continue
		}
		if s.Status == StatusRunning {
			// The process died while this story was being made. After a few such attempts stop trying:
			// the usual cause is the render killing the pod (out of memory), and retrying forever
			// would keep the service in a restart loop.
			if s.Attempts >= maxAttempts {
				s.Status = StatusFailed
				s.Error = fmt.Sprintf("прервана %d раза: сервис падал во время работы (вероятно, не хватило памяти при сборке видео)", s.Attempts)
			} else {
				s.Status = StatusQueued
			}
		}
		e.stories[s.ID] = &s
	}
	return nil
}

func (e *Engine) save(ctx context.Context, s *Story) error {
	s.Updated = e.Now().UTC()
	e.mu.Lock()
	cp := *s
	e.stories[s.ID] = &cp
	e.mu.Unlock()
	return e.Store.PutJSON(ctx, key(s.ID), &cp)
}

func (e *Engine) Get(id string) (Story, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.stories[id]
	if !ok {
		return Story{}, false
	}
	return *s, true
}

// List returns stories, newest first.
func (e *Engine) List() []Story {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Story, 0, len(e.stories))
	for _, s := range e.stories {
		out = append(out, *s)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Created.After(out[b].Created) })
	return out
}

func (e *Engine) Flow(id string) (Flow, bool) {
	for _, f := range e.Flows {
		if f.ID == id {
			return f, true
		}
	}
	return Flow{}, false
}

func newID(now time.Time, flow string) string {
	b := make([]byte, 3)
	rand.Read(b)
	return now.UTC().Format("20060102-150405") + "-" + flow + "-" + hex.EncodeToString(b)
}

// Enqueue creates a story for a topic. An empty topic lets the flow pick one.
func (e *Engine) Enqueue(ctx context.Context, flowID, topic string) (Story, error) {
	f, ok := e.Flow(flowID)
	if !ok {
		return Story{}, fmt.Errorf("unknown flow %q", flowID)
	}
	if topic == "" {
		var err error
		if topic, err = e.pickTopic(ctx, f); err != nil {
			return Story{}, err
		}
	}
	now := e.Now().UTC()
	s := &Story{ID: newID(now, f.ID), FlowID: f.ID, Topic: topic, Lang: f.Language, Status: StatusQueued, Created: now}
	if f.PublishDelayHours > 0 {
		n := e.countToday(f.ID)
		at := now.Add(time.Duration(n*f.PublishDelayHours) * time.Hour)
		s.PublishAt = &at
	}
	return *s, e.save(ctx, s)
}

func (e *Engine) countToday(flow string) int {
	prefix := e.Now().UTC().Format("20060102")
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, s := range e.stories {
		if s.FlowID == flow && strings.HasPrefix(s.ID, prefix) {
			n++
		}
	}
	return n
}

func (e *Engine) usedTopics(flow string) map[string]bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	used := map[string]bool{}
	for _, s := range e.stories {
		if s.FlowID == flow {
			used[strings.ToLower(s.Topic)] = true
		}
	}
	return used
}

func (e *Engine) pickTopic(ctx context.Context, f Flow) (string, error) {
	used := e.usedTopics(f.ID)
	var pool []string
	for _, t := range f.Topics {
		if !used[strings.ToLower(t)] {
			pool = append(pool, t)
		}
	}
	if len(pool) == 0 && f.Category != "" {
		titles, err := e.Wiki(f.Language).CategoryMembers(ctx, f.Category, 200)
		if err != nil {
			return "", err
		}
		for _, t := range titles {
			if !used[strings.ToLower(t)] {
				pool = append(pool, t)
			}
		}
	}
	if len(pool) == 0 {
		return "", fmt.Errorf("flow %q has no unused topics", f.ID)
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
	if err != nil {
		return "", err
	}
	return pool[n.Int64()], nil
}

// Tick starts stories for enabled flows that are below their daily limit.
func (e *Engine) Tick(ctx context.Context) {
	for _, f := range e.Flows {
		if !f.Enabled || f.DailyLimit <= 0 {
			continue
		}
		if e.countToday(f.ID) >= f.DailyLimit {
			continue
		}
		if _, err := e.Enqueue(ctx, f.ID, ""); err != nil {
			slog.WarnContext(ctx, "cannot start a story", "flow", f.ID, "err", err)
		}
	}
}

// Next claims the oldest queued story, or reports none.
func (e *Engine) Next() (Story, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var best *Story
	for _, s := range e.stories {
		if s.Status == StatusQueued && (best == nil || s.Created.Before(best.Created)) {
			best = s
		}
	}
	if best == nil {
		return Story{}, false
	}
	return *best, true
}

// Retry puts a failed or skipped story back in the queue, keeping the script when there is one.
func (e *Engine) Retry(ctx context.Context, id string) error {
	s, ok := e.Get(id)
	if !ok {
		return fmt.Errorf("story %q not found", id)
	}
	if s.Status != StatusFailed && s.Status != StatusSkipped {
		return fmt.Errorf("story is %s, only failed or skipped stories can be retried", s.Status)
	}
	s.Status, s.Error = StatusQueued, ""
	return e.save(ctx, &s)
}

// RunQueued processes queued stories one by one until the queue is empty or ctx ends.
func (e *Engine) RunQueued(ctx context.Context) {
	for ctx.Err() == nil {
		s, ok := e.Next()
		if !ok {
			return
		}
		e.Process(ctx, s)
	}
}

// Process runs one story to the end (or to its failure) and persists every step.
func (e *Engine) Process(ctx context.Context, s Story) {
	e.busy.Lock()
	defer e.busy.Unlock()
	st := &s
	st.Status = StatusRunning
	st.Attempts++
	_ = e.save(ctx, st)
	err := e.run(ctx, st)
	switch {
	case err == nil:
	case errors.Is(err, errSkip):
		st.Status, st.Error = StatusSkipped, strings.TrimPrefix(err.Error(), errSkip.Error()+": ")
	default:
		st.Status, st.Error = StatusFailed, err.Error()
		slog.ErrorContext(ctx, "story failed", "id", st.ID, "stage", st.Stage, "err", err)
	}
	_ = e.save(ctx, st)
}

var errSkip = errors.New("skipped")

func skip(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errSkip, fmt.Sprintf(format, a...))
}

func (e *Engine) stage(ctx context.Context, s *Story, name string) {
	s.Stage = name
	_ = e.save(ctx, s)
	slog.InfoContext(ctx, "story stage", "id", s.ID, "stage", name, "topic", s.Topic)
}

func (e *Engine) spend(s *Story, u llm.Usage) { s.CostUSD += u.CostUSD }

func (e *Engine) run(ctx context.Context, s *Story) error {
	f, ok := e.Flow(s.FlowID)
	if !ok {
		return fmt.Errorf("flow %q no longer exists", s.FlowID)
	}
	w := e.Wiki(f.Language)

	e.stage(ctx, s, "article")
	art, err := w.Fetch(ctx, s.Topic)
	if err != nil {
		return err
	}
	s.WikiURL = art.URL

	if s.Script == nil {
		if err := e.writeScript(ctx, s, f, art); err != nil {
			return err
		}
	}
	if len(s.Pictures) != len(s.Script.Sentences) {
		e.stage(ctx, s, "pictures")
		// Pictures are chosen from the sentences that survived the check, in order.
		sents := make([]pipeline.Sentence, len(s.Script.Sentences))
		for i, x := range s.Script.Sentences {
			sents[i] = pipeline.Sentence{Text: x.Text, ImageQueries: strings.Split(x.Visual.Query, " | ")}
		}
		pics, u, err := e.Picker.Pick(ctx, art, sents)
		e.spend(s, u)
		if err != nil {
			return err
		}
		s.Pictures = pics
		if err := e.save(ctx, s); err != nil {
			return err
		}
	}

	// A retry after a failed submit reuses the video that is already in storage.
	if s.VideoKey == "" {
		e.stage(ctx, s, "render")
		out := filepath.Join(e.WorkDir, s.ID, "video.mp4")
		res, err := e.Render.Render(ctx, s.Script, s.Pictures, out)
		if err != nil {
			return err
		}
		s.Seconds = res.Seconds
		s.VideoKey = "stories/" + s.ID + "/video.mp4"
		s.CreditKey = "stories/" + s.ID + "/credits.txt"
		if err := e.Store.PutFile(ctx, s.VideoKey, out, "video/mp4"); err != nil {
			return fmt.Errorf("upload video: %w", err)
		}
		creditsPath := strings.TrimSuffix(out, ".mp4") + ".credits.txt"
		if err := e.Store.PutFile(ctx, s.CreditKey, creditsPath, "text/plain; charset=utf-8"); err != nil {
			return fmt.Errorf("upload credits: %w", err)
		}
		if e.KeepOutput != "" {
			if err := keep(out, e.KeepOutput, s.ID); err != nil {
				return err
			}
		}
		_ = os.RemoveAll(filepath.Dir(out))
		s.Status = StatusRendered
		if err := e.save(ctx, s); err != nil {
			return err
		}

	}

	if e.Terex != nil && len(f.Accounts) > 0 {
		e.stage(ctx, s, "submit")
		url, err := e.Store.PresignGet(ctx, s.VideoKey, 7*24*time.Hour)
		if err != nil {
			return err
		}
		job, err := e.Terex.CreateJob(ctx, terex.Submission{
			VideoURL: url, Accounts: f.Accounts, ApproveMode: f.ApproveMode, PublishAt: s.PublishAt,
			DurationLimit: int(s.Seconds) + 120,
		})
		if err != nil {
			return err
		}
		s.JobID, s.Status = job, StatusSubmitted
	}
	s.Stage = "done"
	return e.save(ctx, s)
}

func (e *Engine) writeScript(ctx context.Context, s *Story, f Flow, art wiki.Article) error {
	e.stage(ctx, s, "script")
	style := pipeline.Style{Language: f.Language, Extra: f.Extra}
	feedback := ""
	for attempt := 0; attempt < 2; attempt++ {
		var draft pipeline.Draft
		if s.Draft != nil && attempt == 0 {
			draft = *s.Draft // a retry after a failed fact-check: do not pay for the script again
		} else {
			d, u, err := pipeline.Write(ctx, e.LLM, e.Models.Writer, art, style, feedback)
			e.spend(s, u)
			if err != nil {
				feedback = err.Error()
				continue
			}
			draft = d
			s.Draft = &d
			if err := e.save(ctx, s); err != nil {
				return err
			}
		}
		e.stage(ctx, s, "fact-check")
		res, u, err := pipeline.Check(ctx, e.LLM, e.Models.Checker, art, draft)
		e.spend(s, u)
		if err != nil {
			return err
		}
		s.Dropped = res.Dropped
		if !res.Acceptable(len(draft.Sentences)) {
			s.Draft = nil // rejected: the next attempt writes a new script
			feedback = "после проверки отброшено слишком много предложений: " + strings.Join(res.Dropped, "; ")
			continue
		}
		s.Script = toScript(draft, res.Kept, f, art)
		return e.save(ctx, s)
	}
	return skip("статья не даёт надёжного сценария: %s", feedback)
}

func toScript(d pipeline.Draft, kept []pipeline.Sentence, f Flow, art wiki.Article) *script.Script {
	voice := f.Voice
	if voice == "" {
		voice = "xenia"
	}
	sc := &script.Script{
		Title: d.Title, Kicker: d.Kicker, Language: f.Language, Voice: voice, Rate: f.Rate,
		Description: d.Description, Hashtags: d.Hashtags,
		Sources: []string{fmt.Sprintf("%s — %s", art.Title, art.URL)},
	}
	for _, k := range kept {
		sc.Sentences = append(sc.Sentences, script.Sentence{
			Text: k.Text, TTSText: k.TTSText,
			// The queries travel in the script so a retry can pick pictures again.
			Visual: script.Visual{Query: strings.Join(k.ImageQueries, " | ")},
		})
	}
	return sc
}

func keep(video, dir, id string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range [][2]string{{video, id + ".mp4"}, {strings.TrimSuffix(video, ".mp4") + ".credits.txt", id + ".credits.txt"}} {
		b, err := os.ReadFile(f[0])
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, f[1]), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Links are short-lived browser links to the finished video and its credits.
type Links struct {
	Video   string `json:"video_url"`
	Credits string `json:"credits_url"`
}

// VideoLinks returns links for the panel's preview, or an error while the video does not exist yet.
func (e *Engine) VideoLinks(ctx context.Context, id string) (Links, error) {
	s, ok := e.Get(id)
	if !ok {
		return Links{}, fmt.Errorf("story %q not found", id)
	}
	if s.VideoKey == "" {
		return Links{}, fmt.Errorf("the video is not ready yet")
	}
	v, err := e.Store.PresignPublicGet(ctx, s.VideoKey, time.Hour)
	if err != nil {
		return Links{}, err
	}
	c, err := e.Store.PresignPublicGet(ctx, s.CreditKey, time.Hour)
	if err != nil {
		return Links{}, err
	}
	return Links{Video: v, Credits: c}, nil
}
