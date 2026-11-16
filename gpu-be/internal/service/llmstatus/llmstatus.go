// Package llmstatus tells main-be which LLM keys gpu-be has, its env defaults and the OpenRouter key's spend.
package llmstatus

import (
	"context"
	"net/http"
	"time"

	"terex/proto/llmctl"
	"terex/proto/workflow"
)

type Service struct {
	Keys     map[string]string
	Defaults llmctl.Settings
	HTTP     *http.Client
}

func (s *Service) LLMStatus(ctx context.Context, _ *workflow.LLMStatusRequest) (*llmctl.Status, error) {
	st := &llmctl.Status{Providers: map[string]bool{}, Defaults: s.Defaults}
	for _, p := range []string{llmctl.ProviderOpenRouter, llmctl.ProviderAnthropic} {
		st.Providers[p] = s.Keys[p] != ""
	}
	if key := s.Keys[llmctl.ProviderOpenRouter]; key != "" {
		kctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		info, err := llmctl.OpenRouterKeyInfo(kctx, s.HTTP, key)
		if err != nil {
			st.KeyError = err.Error()
		}
		st.OpenRouterKey = info
	}
	return st, nil
}
