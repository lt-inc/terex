package llm

import (
	"context"
	"errors"
	"testing"

	"terex/main-be/internal/domain"
	"terex/proto/llmctl"
	"terex/proto/workflow"
)

type memRepo struct {
	Repo
	saved map[string]llmctl.Settings
}

func (m *memRepo) LLMSettings(_ context.Context, scope string) (*llmctl.Settings, error) {
	if v, ok := m.saved[scope]; ok {
		return &v, nil
	}
	return nil, nil
}
func (m *memRepo) SaveLLMSettings(_ context.Context, scope string, v llmctl.Settings) error {
	m.saved[scope] = v
	return nil
}

type stories struct {
	st  *llmctl.Status
	err error
}

func (s stories) LLMStatus(context.Context) (*llmctl.Status, error) { return s.st, s.err }

type gateway struct{ workflow.LLMGateway }

func (gateway) LLMStatus(context.Context, *workflow.LLMStatusRequest) (*llmctl.Status, error) {
	return &llmctl.Status{Providers: map[string]bool{"openrouter": true, "anthropic": true}}, nil
}

func TestStoriesScopeUsesStoryEngineKeysAndItsOwnRow(t *testing.T) {
	repo := &memRepo{saved: map[string]llmctl.Settings{}}
	st := &llmctl.Status{Providers: map[string]bool{"openrouter": true}, Defaults: llmctl.Settings{Provider: "openrouter", OpenRouterModel: "deepseek/x", Effort: "medium"}}
	s := &Service{Repo: repo, Gateway: gateway{}, Stories: stories{st: st}}
	ctx := context.Background()

	if _, err := s.Save(ctx, llmctl.ScopeStories, llmctl.Settings{Provider: "anthropic", AnthropicModel: "claude-sonnet-5-5"}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("story-engine has no Anthropic key: %v", err)
	}
	out, err := s.Save(ctx, llmctl.ScopeStories, llmctl.Settings{Provider: "openrouter", OpenRouterModel: "google/y"})
	if err != nil || out.Scope != "stories" || out.Effective.OpenRouterModel != "google/y" || out.Effective.Effort != "medium" {
		t.Fatalf("%v %+v", err, out)
	}
	if _, ok := repo.saved[llmctl.ScopeClips]; ok {
		t.Fatal("the stories choice must not touch the clips scope")
	}
	if _, err := s.Overview(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown scope: %v", err)
	}

	s.Stories = stories{err: errors.New("down")}
	out, err = s.Overview(ctx, llmctl.ScopeStories)
	if err != nil || out.Error == "" || out.Settings == nil || out.Settings.OpenRouterModel != "google/y" {
		t.Fatalf("a down story-engine still shows the stored choice: %v %+v", err, out)
	}
}

type quedulaFake struct {
	overview *llmctl.Overview
	err      error
	saved    *llmctl.Settings
	days     int
}

func (q *quedulaFake) Overview(context.Context) (*llmctl.Overview, error) { return q.overview, q.err }
func (q *quedulaFake) Save(_ context.Context, in llmctl.Settings) (*llmctl.Overview, error) {
	q.saved = &in
	return q.overview, q.err
}
func (q *quedulaFake) Usage(_ context.Context, days int) (*llmctl.UsageReport, error) {
	q.days = days
	return &llmctl.UsageReport{}, q.err
}

func TestQuedulaScopeNotConfigured(t *testing.T) {
	s := &Service{Repo: &memRepo{saved: map[string]llmctl.Settings{}}, Gateway: gateway{}}
	ctx := context.Background()
	if _, err := s.QuedulaOverview(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("overview: %v", err)
	}
	if _, err := s.QuedulaSave(ctx, llmctl.Settings{Provider: "openrouter"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("save: %v", err)
	}
	if _, err := s.QuedulaUsage(ctx, 7); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("usage: %v", err)
	}
}

func TestQuedulaScopeProxiesAndValidatesBeforeCalling(t *testing.T) {
	q := &quedulaFake{overview: &llmctl.Overview{Scope: llmctl.ScopeQuedula}}
	s := &Service{Repo: &memRepo{saved: map[string]llmctl.Settings{}}, Gateway: gateway{}, Quedula: q}
	ctx := context.Background()

	if _, err := s.QuedulaSave(ctx, llmctl.Settings{Provider: "bing"}); !errors.Is(err, domain.ErrInvalid) || q.saved != nil {
		t.Fatalf("invalid settings must be rejected before reaching Quedula: %v %+v", err, q.saved)
	}
	out, err := s.QuedulaSave(ctx, llmctl.Settings{Provider: " OpenRouter ", OpenRouterModel: " google/y "})
	if err != nil || out.Scope != "quedula" || q.saved.Provider != "openrouter" || q.saved.OpenRouterModel != "google/y" {
		t.Fatalf("%v %+v", err, q.saved)
	}
	if _, err := s.QuedulaUsage(ctx, 9999); err != nil || q.days != 365 {
		t.Fatalf("days must be clamped: %v %d", err, q.days)
	}
	if _, err := s.QuedulaUsage(ctx, 0); err != nil || q.days != 1 {
		t.Fatalf("days must be at least 1: %v %d", err, q.days)
	}
	// the other scopes are stored in main-be and unaffected by Quedula
	if _, ok := s.Repo.(*memRepo).saved[llmctl.ScopeClips]; ok {
		t.Fatal("quedula must not touch the clips scope")
	}
}

func TestQuedulaDownFailsOnlyItsOwnScope(t *testing.T) {
	repo := &memRepo{saved: map[string]llmctl.Settings{}}
	st := &llmctl.Status{Providers: map[string]bool{"openrouter": true}}
	s := &Service{Repo: repo, Gateway: gateway{}, Stories: stories{st: st},
		Quedula: &quedulaFake{err: errors.New("quedula is unavailable")}}
	ctx := context.Background()
	if _, err := s.QuedulaOverview(ctx); err == nil || err.Error() != "quedula is unavailable" {
		t.Fatalf("quedula: %v", err)
	}
	if o, err := s.Overview(ctx, llmctl.ScopeStories); err != nil || o.Status == nil {
		t.Fatalf("stories must still work while quedula is down: %v %+v", err, o)
	}
	if o, err := s.Overview(ctx, llmctl.ScopeClips); err != nil || o.Status == nil {
		t.Fatalf("clips must still work while quedula is down: %v %+v", err, o)
	}
}
