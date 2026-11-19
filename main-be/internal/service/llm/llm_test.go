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
