// Package llmctl is the shared contract of the runtime LLM switch: which provider/model a scope uses,
// the per-request usage records the services write, and the provider facts the panel shows.
package llmctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	ProviderOpenRouter = "openrouter"
	ProviderAnthropic  = "anthropic"

	ScopeClips = "clips" // gpu-be: highlights + subtitle translation (stored by main-be)
	ScopeNews  = "news"  // news-collector: posts and site articles (stored by news-collector)
	// ScopeStories is story-engine: scripts, fact-check and picture choice (stored by main-be).
	ScopeStories = "stories"
	// ScopeQuedula is the Quedula AI video editor (naeb-be): the settings are stored by Quedula itself.
	ScopeQuedula = "quedula"
)

var ErrInvalid = errors.New("invalid llm settings")

// Settings choose the chat provider of a scope. Each provider keeps its own model, so switching back and
// forth does not lose the choice. Empty fields mean "the service default" (env).
type Settings struct {
	Provider        string     `json:"provider"`
	OpenRouterModel string     `json:"openrouter_model"`
	AnthropicModel  string     `json:"anthropic_model"`
	Effort          string     `json:"effort"` // low|medium|high|xhigh|max, empty = do not send
	UpdatedAt       *time.Time `json:"updated_at,omitempty"`
}

// Model is the model of the selected provider.
func (s Settings) Model() string {
	if s.Provider == ProviderAnthropic {
		return s.AnthropicModel
	}
	return s.OpenRouterModel
}

// Merge fills the empty fields from the defaults.
func (s Settings) Merge(d Settings) Settings {
	if s.Provider == "" {
		s.Provider = d.Provider
	}
	if s.OpenRouterModel == "" {
		s.OpenRouterModel = d.OpenRouterModel
	}
	if s.AnthropicModel == "" {
		s.AnthropicModel = d.AnthropicModel
	}
	if s.Effort == "" {
		s.Effort = d.Effort
	}
	return s
}

// Normalize trims the values and checks them.
func (s Settings) Normalize() (Settings, error) {
	s.Provider = strings.ToLower(strings.TrimSpace(s.Provider))
	s.OpenRouterModel = strings.TrimSpace(s.OpenRouterModel)
	s.AnthropicModel = strings.TrimSpace(s.AnthropicModel)
	s.Effort = strings.ToLower(strings.TrimSpace(s.Effort))
	if s.Provider != ProviderOpenRouter && s.Provider != ProviderAnthropic {
		return s, fmt.Errorf("%w: provider must be openrouter or anthropic", ErrInvalid)
	}
	for _, m := range []string{s.OpenRouterModel, s.AnthropicModel} {
		if len(m) > 200 || strings.ContainsAny(m, " \t\r\n") {
			return s, fmt.Errorf("%w: model id must be a single token up to 200 characters", ErrInvalid)
		}
	}
	if strings.Contains(s.AnthropicModel, "/") {
		return s, fmt.Errorf("%w: Anthropic model ids look like claude-opus-5-5 (vendor/model is an OpenRouter id)", ErrInvalid)
	}
	switch s.Effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		return s, fmt.Errorf("%w: effort must be low, medium, high, xhigh or max", ErrInvalid)
	}
	return s, nil
}

// Usage is one LLM request as seen by the caller.
type Usage struct {
	At           time.Time `json:"at"`
	Service      string    `json:"service"`   // gpu-be | news-collector
	Operation    string    `json:"operation"` // highlights | translation | chat | embedding
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	CostUSD      *float64  `json:"cost_usd,omitempty"` // provider-reported (OpenRouter) or computed from the price list
	OK           bool      `json:"ok"`
}

// UsageRow is the usage of one day × service × operation × provider × model.
type UsageRow struct {
	Day            string  `json:"day"` // YYYY-MM-DD, UTC
	Service        string  `json:"service"`
	Operation      string  `json:"operation"`
	Provider       string  `json:"provider"`
	Model          string  `json:"model"`
	Requests       int64   `json:"requests"`
	Failed         int64   `json:"failed"`
	InputTokens    int64   `json:"input_tokens"`
	OutputTokens   int64   `json:"output_tokens"`
	CostUSD        float64 `json:"cost_usd"`
	PricedRequests int64   `json:"priced_requests"` // requests whose cost is known
}

type UsageReport struct {
	Since time.Time  `json:"since"`
	Rows  []UsageRow `json:"rows"`
}

// Status is what a service knows about its providers: which keys are set, the env defaults and the
// OpenRouter key's spend/limit when the key exists.
type Status struct {
	Providers     map[string]bool `json:"providers"`
	Defaults      Settings        `json:"defaults"`
	OpenRouterKey *KeyInfo        `json:"openrouter_key,omitempty"`
	KeyError      string          `json:"key_error,omitempty"`
}

// Overview is the panel's view of one scope.
type Overview struct {
	Scope     string    `json:"scope"`
	Settings  *Settings `json:"settings"`  // nil = never changed in the panel, env defaults apply
	Effective Settings  `json:"effective"` // what the next request uses
	Status    *Status   `json:"status"`
	Error     string    `json:"error,omitempty"` // the service that owns the keys is unreachable
}

// KeyInfo is OpenRouter's GET /api/v1/key (+ /credits when the key may read it). USD.
type KeyInfo struct {
	Label          string   `json:"label"`
	Usage          float64  `json:"usage"`
	UsageDaily     float64  `json:"usage_daily"`
	UsageWeekly    float64  `json:"usage_weekly"`
	UsageMonthly   float64  `json:"usage_monthly"`
	Limit          *float64 `json:"limit"`
	LimitRemaining *float64 `json:"limit_remaining"`
	IsFreeTier     bool     `json:"is_free_tier"`
	TotalCredits   *float64 `json:"total_credits,omitempty"`
	TotalUsage     *float64 `json:"total_usage,omitempty"`
}

const openRouterAPI = "https://openrouter.ai/api/v1"

// OpenRouterKeyInfo reads the key's spend and limit. /credits is optional: some keys may not read it.
func OpenRouterKeyInfo(ctx context.Context, client *http.Client, key string) (*KeyInfo, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	get := func(path string, out any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, openRouterAPI+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("openrouter unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("openrouter %s: HTTP %d", path, res.StatusCode)
		}
		return json.NewDecoder(res.Body).Decode(out)
	}
	var k struct {
		Data KeyInfo `json:"data"`
	}
	if err := get("/key", &k); err != nil {
		return nil, err
	}
	var c struct {
		Data struct {
			TotalCredits float64 `json:"total_credits"`
			TotalUsage   float64 `json:"total_usage"`
		} `json:"data"`
	}
	if get("/credits", &c) == nil {
		k.Data.TotalCredits, k.Data.TotalUsage = &c.Data.TotalCredits, &c.Data.TotalUsage
	}
	return &k.Data, nil
}

// anthropicPrices are USD per million input/output tokens (Anthropic first-party list prices).
var anthropicPrices = map[string][2]float64{
	"claude-fable-5-1":  {10, 50},
	"claude-fable-5":    {10, 50},
	"claude-opus-5-5":   {4, 20},
	"claude-opus-5":     {5, 25},
	"claude-opus-4-8":   {5, 25},
	"claude-opus-4-7":   {5, 25},
	"claude-opus-4-6":   {5, 25},
	"claude-sonnet-5-5": {2, 10},
	"claude-sonnet-5":   {2, 10},
	"claude-sonnet-4-6": {3, 15},
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-haiku-4-5":  {1, 5},
}

// AnthropicCost prices a request; ok=false for a model missing from the list.
func AnthropicCost(model string, in, out int64) (float64, bool) {
	p, ok := anthropicPrices[model]
	if !ok {
		return 0, false
	}
	return (float64(in)*p[0] + float64(out)*p[1]) / 1e6, true
}

// AnthropicModels lists the priced models (panel suggestions).
func AnthropicModels() []string {
	return []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-1", "claude-opus-5", "claude-sonnet-5", "claude-opus-4-8", "claude-sonnet-4-6", "claude-haiku-4-5"}
}

// AnthropicFallbacks reports whether the model accepts the server-side refusal fallback ("default" form).
func AnthropicFallbacks(model string) bool {
	switch model {
	case "claude-fable-5-1", "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-5":
		return true
	}
	return false
}
