// Package llmcontrol connects story-engine's LLM client to main-be (coordinator gRPC, the same
// LLMControl service gpu-be uses): the provider/model chosen in the panel for scope "stories" (cached
// briefly, the last known value survives a main-be outage) and the per-request usage records.
package llmcontrol

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"terex/proto/llmctl"
	"terex/proto/workflow"
)

const (
	settingsTTL   = 30 * time.Second
	flushEvery    = 10 * time.Second
	flushBatch    = 50
	queueCapacity = 1000
)

type Client struct {
	API   workflow.LLMControl
	Scope string

	mu      sync.Mutex
	cached  *llmctl.Settings
	fetched time.Time

	queue chan llmctl.Usage
}

func New(api workflow.LLMControl, scope string) *Client {
	return &Client{API: api, Scope: scope, queue: make(chan llmctl.Usage, queueCapacity)}
}

// Settings returns the panel's choice for the scope, nil when it was never set. Refreshed at most every
// settingsTTL; when main-be does not answer the previous value is kept (nil = env defaults).
func (c *Client) Settings(ctx context.Context) *llmctl.Settings {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fetched.IsZero() && time.Since(c.fetched) < settingsTTL {
		return c.cached
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := c.API.LLMSettings(rctx, &workflow.LLMSettingsRequest{Scope: c.Scope})
	c.fetched = time.Now()
	if err != nil {
		slog.WarnContext(ctx, "llm settings unavailable; keeping the previous choice", "scope", c.Scope, "err", err)
		return c.cached
	}
	c.cached = r.Settings
	return c.cached
}

// Record queues one usage record; a full queue drops it (usage is statistics, never a reason to stop a story).
func (c *Client) Record(_ context.Context, u llmctl.Usage) {
	select {
	case c.queue <- u:
	default:
		slog.Warn("llm usage queue is full; record dropped", "model", u.Model)
	}
}

// Run sends queued records in batches until ctx ends, then flushes what is left.
func (c *Client) Run(ctx context.Context) {
	t := time.NewTicker(flushEvery)
	defer t.Stop()
	var batch []llmctl.Usage
	send := func() {
		if len(batch) == 0 {
			return
		}
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, err := c.API.RecordLLMUsage(sctx, &workflow.LLMUsageBatch{Records: batch}); err != nil {
			if len(batch) < queueCapacity {
				slog.Warn("llm usage not delivered; retrying later", "records", len(batch), "err", err)
				return
			}
			slog.Warn("llm usage dropped", "records", len(batch), "err", err)
		}
		batch = nil
	}
	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case u := <-c.queue:
					batch = append(batch, u)
				default:
					send()
					return
				}
			}
		case u := <-c.queue:
			if batch = append(batch, u); len(batch) >= flushBatch {
				send()
			}
		case <-t.C:
			send()
		}
	}
}
