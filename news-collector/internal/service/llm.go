package service

import (
	"context"
	"fmt"
	"time"

	"terex/news-collector/internal/domain"
	"terex/proto/llmctl"
)

const llmUsageRetention = 400 * 24 * time.Hour

// loadLLMSettings applies the panel's provider/model choice; every tick re-reads it, so a change saved on
// another replica arrives within a tick.
func (s *Service) loadLLMSettings(ctx context.Context) {
	if s.llm == nil {
		return
	}
	v, err := s.store.LLMSettings(ctx)
	if err != nil {
		s.log.Warn("llm settings unavailable; keeping the current choice", "err", err)
		return
	}
	s.llm.SetSettings(v)
}

// recordLLMUsage stores one request; usage is statistics, so a failure is only logged.
func (s *Service) recordLLMUsage(ctx context.Context, u llmctl.Usage) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.InsertLLMUsage(rctx, u); err != nil {
		s.log.Warn("llm usage not recorded", "err", err)
	}
}

func (s *Service) LLMOverview(ctx context.Context) (*llmctl.Overview, error) {
	v, err := s.store.LLMSettings(ctx)
	if err != nil {
		return nil, err
	}
	s.llm.SetSettings(v)
	st := &llmctl.Status{Providers: s.llm.Keys(), Defaults: s.llm.Defaults()}
	if s.llm.APIKey != "" {
		kctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if st.OpenRouterKey, err = llmctl.OpenRouterKeyInfo(kctx, nil, s.llm.APIKey); err != nil {
			st.KeyError = err.Error()
		}
	}
	return &llmctl.Overview{Scope: llmctl.ScopeNews, Settings: v, Effective: s.llm.Current(), Status: st}, nil
}

func (s *Service) SaveLLMSettings(ctx context.Context, in llmctl.Settings) (*llmctl.Overview, error) {
	v, err := in.Normalize()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
	}
	if !s.llm.Keys()[v.Provider] {
		return nil, fmt.Errorf("%w: news-collector has no API key for %s", domain.ErrInvalid, v.Provider)
	}
	if err := s.store.SaveLLMSettings(ctx, v); err != nil {
		return nil, err
	}
	return s.LLMOverview(ctx)
}

func (s *Service) LLMUsage(ctx context.Context, days int) (*llmctl.UsageReport, error) {
	days = min(max(days, 1), 365)
	now := s.now().UTC()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1-days)
	rows, err := s.store.LLMUsage(ctx, since)
	if err != nil {
		return nil, err
	}
	return &llmctl.UsageReport{Since: since, Rows: rows}, nil
}
