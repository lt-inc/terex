// Package llm is the control plane of the runtime LLM switch for clips (gpu-be): the provider/model the
// panel chose, the usage gpu-be reports and the OpenRouter model list for the panel's suggestions.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"terex/main-be/internal/domain"
	"terex/proto/llmctl"
	"terex/proto/workflow"
)

const (
	usageRetention = 400 * 24 * time.Hour
	modelsTTL      = time.Hour
	maxBatch       = 1000
)

type Repo interface {
	LLMSettings(ctx context.Context, scope string) (*llmctl.Settings, error)
	SaveLLMSettings(ctx context.Context, scope string, v llmctl.Settings) error
	InsertLLMUsage(ctx context.Context, records []llmctl.Usage) error
	LLMUsage(ctx context.Context, since time.Time) ([]llmctl.UsageRow, error)
	CleanupLLMUsage(ctx context.Context, before time.Time) error
}

type Service struct {
	Repo    Repo
	Gateway workflow.LLMGateway // gpu-be: keys, env defaults, OpenRouter key spend
	HTTP    *http.Client
	// ModelsURL is OpenRouter's public model list (no key needed).
	ModelsURL string

	mu       sync.Mutex
	models   []Model
	modelsAt time.Time
}

// ---- gRPC (gpu-be) ----

func (s *Service) LLMSettings(ctx context.Context, q *workflow.LLMSettingsRequest) (*workflow.LLMSettingsResponse, error) {
	v, err := s.Repo.LLMSettings(ctx, q.Scope)
	if err != nil {
		return nil, err
	}
	return &workflow.LLMSettingsResponse{Settings: v}, nil
}

func (s *Service) RecordLLMUsage(ctx context.Context, b *workflow.LLMUsageBatch) (*workflow.Result, error) {
	records := b.Records
	if len(records) > maxBatch {
		records = records[:maxBatch]
	}
	now := time.Now().UTC()
	for i := range records {
		u := &records[i]
		if u.At.IsZero() || u.At.After(now.Add(time.Hour)) {
			u.At = now
		}
		u.Service, u.Operation, u.Provider, u.Model = clip(u.Service), clip(u.Operation), clip(u.Provider), clip(u.Model)
		u.InputTokens, u.OutputTokens = max(0, u.InputTokens), max(0, u.OutputTokens)
	}
	if len(records) > 0 {
		if err := s.Repo.InsertLLMUsage(ctx, records); err != nil {
			return nil, err
		}
	}
	return &workflow.Result{Accepted: true}, nil
}

func clip(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 200 {
		v = v[:200]
	}
	return v
}

// ---- panel ----

// Overview is the clips scope as the panel shows it. gpu-be being down is not an error: the stored choice
// is still shown and can be changed.
func (s *Service) Overview(ctx context.Context) (*llmctl.Overview, error) {
	v, err := s.Repo.LLMSettings(ctx, llmctl.ScopeClips)
	if err != nil {
		return nil, err
	}
	out := &llmctl.Overview{Scope: llmctl.ScopeClips, Settings: v}
	sctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	st, err := s.Gateway.LLMStatus(sctx, &workflow.LLMStatusRequest{})
	if err != nil {
		out.Error = "gpu-be is unavailable: provider keys and defaults are unknown"
	} else {
		out.Status = st
	}
	if v != nil {
		out.Effective = *v
	}
	if st != nil {
		out.Effective = out.Effective.Merge(st.Defaults)
	}
	return out, nil
}

func (s *Service) Save(ctx context.Context, in llmctl.Settings) (*llmctl.Overview, error) {
	v, err := in.Normalize()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
	}
	sctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if st, err := s.Gateway.LLMStatus(sctx, &workflow.LLMStatusRequest{}); err == nil && !st.Providers[v.Provider] {
		return nil, fmt.Errorf("%w: gpu-be has no API key for %s", domain.ErrInvalid, v.Provider)
	}
	if err := s.Repo.SaveLLMSettings(ctx, llmctl.ScopeClips, v); err != nil {
		return nil, err
	}
	return s.Overview(ctx)
}

func (s *Service) Usage(ctx context.Context, days int) (*llmctl.UsageReport, error) {
	days = min(max(days, 1), 365)
	now := time.Now().UTC()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1-days)
	rows, err := s.Repo.LLMUsage(ctx, since)
	if err != nil {
		return nil, err
	}
	return &llmctl.UsageReport{Since: since, Rows: rows}, nil
}

// Tick drops usage rows older than the retention.
func (s *Service) Tick(ctx context.Context) error {
	return s.Repo.CleanupLLMUsage(ctx, time.Now().Add(-usageRetention))
}

// Model is an OpenRouter model with its list price in USD per million tokens.
type Model struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	ContextLength  int      `json:"context_length"`
	PromptPerM     *float64 `json:"prompt_per_m"`
	CompletionPerM *float64 `json:"completion_per_m"`
}

type Models struct {
	OpenRouter []Model   `json:"openrouter"`
	Anthropic  []string  `json:"anthropic"`
	Error      string    `json:"error,omitempty"`
	FetchedAt  time.Time `json:"fetched_at"`
}

// Models returns suggestions for the model inputs; the OpenRouter list is cached for an hour.
func (s *Service) Models(ctx context.Context) *Models {
	out := &Models{Anthropic: llmctl.AnthropicModels()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.models == nil || time.Since(s.modelsAt) > modelsTTL {
		m, err := s.fetchModels(ctx)
		if err != nil && s.models == nil {
			out.Error = err.Error()
			out.OpenRouter = []Model{}
			return out
		}
		if err == nil {
			s.models, s.modelsAt = m, time.Now()
		}
	}
	out.OpenRouter, out.FetchedAt = s.models, s.modelsAt
	return out
}

func (s *Service) fetchModels(ctx context.Context) ([]Model, error) {
	url := s.ModelsURL
	if url == "" {
		url = "https://openrouter.ai/api/v1/models"
	}
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("openrouter model list is unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openrouter model list: HTTP %d", res.StatusCode)
	}
	var raw struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
			Pricing       struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		return nil, errors.New("openrouter model list is not valid JSON")
	}
	out := make([]Model, 0, len(raw.Data))
	for _, m := range raw.Data {
		out = append(out, Model{ID: m.ID, Name: m.Name, ContextLength: m.ContextLength, PromptPerM: perMillion(m.Pricing.Prompt), CompletionPerM: perMillion(m.Pricing.Completion)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// perMillion converts OpenRouter's USD-per-token string; negative values mean "variable" (routers).
func perMillion(v string) *float64 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return nil
	}
	f *= 1e6
	return &f
}
