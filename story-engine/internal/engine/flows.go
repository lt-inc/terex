package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ErrInvalid marks a request the caller has to fix (HTTP 400); ErrNotFound a missing flow or story.
var (
	ErrInvalid  = errors.New("invalid request")
	ErrNotFound = errors.New("not found")
)

// Voices are the Silero speakers terex-tts serves.
var Voices = []string{"aidar", "baya", "eugene", "kseniya", "xenia"}

var flowID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func flowKey(id string) string { return "flows/" + id + ".json" }

// LoadFlows reads the flows from the store. The first start (nothing stored yet) saves the seed
// flows from the flows file, so the file only bootstraps the panel and is not read again.
func (e *Engine) LoadFlows(ctx context.Context) error {
	keys, err := e.Store.List(ctx, "flows/")
	if err != nil {
		return err
	}
	var stored []Flow
	for _, k := range keys {
		if !strings.HasSuffix(k, ".json") {
			continue
		}
		var f Flow
		if err := e.Store.GetJSON(ctx, k, &f); err != nil {
			return fmt.Errorf("flow %s: %w", k, err)
		}
		stored = append(stored, f)
	}
	if len(stored) == 0 {
		for _, f := range e.ListFlows() {
			if err := e.Store.PutJSON(ctx, flowKey(f.ID), f); err != nil {
				return err
			}
		}
		return nil
	}
	sort.Slice(stored, func(a, b int) bool { return stored[a].Name < stored[b].Name })
	e.mu.Lock()
	e.Flows = stored
	e.mu.Unlock()
	return nil
}

// ListFlows returns a copy of the flows.
func (e *Engine) ListFlows() []Flow {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Flow(nil), e.Flows...)
}

// SaveFlow creates (empty ID) or replaces a flow and returns it as stored.
func (e *Engine) SaveFlow(ctx context.Context, f Flow) (Flow, error) {
	f, err := normalizeFlow(f)
	if err != nil {
		return f, err
	}
	if f.ID == "" {
		b := make([]byte, 3)
		_, _ = rand.Read(b)
		f.ID = "flow-" + hex.EncodeToString(b)
	} else if _, ok := e.Flow(f.ID); !ok {
		return f, fmt.Errorf("%w: flow %q", ErrNotFound, f.ID)
	}
	now := e.Now().UTC()
	f.Updated = &now
	if err := e.Store.PutJSON(ctx, flowKey(f.ID), f); err != nil {
		return f, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.Flows {
		if e.Flows[i].ID == f.ID {
			e.Flows[i] = f
			return f, nil
		}
	}
	e.Flows = append(e.Flows, f)
	return f, nil
}

// DeleteFlow removes a flow that has no story in the queue or in work; its finished stories stay.
func (e *Engine) DeleteFlow(ctx context.Context, id string) error {
	if _, ok := e.Flow(id); !ok {
		return fmt.Errorf("%w: flow %q", ErrNotFound, id)
	}
	for _, s := range e.List() {
		if s.FlowID == id && (s.Status == StatusQueued || s.Status == StatusRunning) {
			return fmt.Errorf("%w: the flow has stories in work; wait for them or switch the flow off", ErrInvalid)
		}
	}
	if err := e.Store.Delete(ctx, flowKey(id)); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.Flows[:0]
	for _, f := range e.Flows {
		if f.ID != id {
			out = append(out, f)
		}
	}
	e.Flows = out
	return nil
}

func normalizeFlow(f Flow) (Flow, error) {
	bad := func(format string, a ...any) (Flow, error) {
		return f, fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
	f.ID = strings.TrimSpace(f.ID)
	f.Name = strings.TrimSpace(f.Name)
	f.Language = strings.ToLower(strings.TrimSpace(f.Language))
	f.Category = strings.TrimSpace(f.Category)
	f.Theme = strings.TrimSpace(f.Theme)
	f.Extra = strings.TrimSpace(f.Extra)
	f.Voice = strings.TrimSpace(f.Voice)
	if f.ID != "" && !flowID.MatchString(f.ID) {
		return bad("flow id must be lowercase latin letters, digits and dashes")
	}
	if f.Name == "" || len([]rune(f.Name)) > 80 {
		return bad("name is required (up to 80 characters)")
	}
	if f.Language == "" {
		f.Language = "ru"
	}
	if len(f.Language) != 2 {
		return bad("language is a two-letter Wikipedia code (ru, en)")
	}
	var topics []string
	seen := map[string]bool{}
	for _, t := range f.Topics {
		if t = strings.TrimSpace(t); t != "" && !seen[strings.ToLower(t)] {
			seen[strings.ToLower(t)] = true
			topics = append(topics, t)
		}
	}
	f.Topics = topics
	if len(f.Topics) > 500 || len([]rune(f.Theme)) > 500 || len([]rune(f.Extra)) > 2000 {
		return bad("too many topics or too long a theme / instructions")
	}
	if f.Voice != "" && !contains(Voices, f.Voice) {
		return bad("unknown voice %q", f.Voice)
	}
	switch f.Rate {
	case "", "x-slow", "slow", "medium", "fast", "x-fast":
	default:
		return bad("unknown speech rate %q", f.Rate)
	}
	switch f.ApproveMode {
	case "":
		f.ApproveMode = "by_approve"
	case "by_approve", "auto_approve":
	default:
		return bad("approve_mode is by_approve or auto_approve")
	}
	ids, err := normalizeAccounts(f.AccountIDs)
	if err != nil {
		return f, err
	}
	f.AccountIDs = ids
	if f.DailyLimit < 0 || f.DailyLimit > 24 {
		return bad("daily_limit is 0..24")
	}
	if f.PublishDelayHours < 0 || f.PublishDelayHours > 72 {
		return bad("publish_delay_hours is 0..72")
	}
	if f.Enabled && f.DailyLimit == 0 {
		return bad("an enabled flow needs a daily limit above zero")
	}
	if f.Enabled && f.Category == "" && len(f.Topics) == 0 && f.Theme == "" {
		return bad("an enabled flow needs topics, a category or a theme")
	}
	return f, nil
}

func normalizeAccounts(ids []int64) ([]int64, error) {
	var out []int64
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 {
			return nil, fmt.Errorf("%w: account ids are positive numbers", ErrInvalid)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) > 20 {
		return nil, fmt.Errorf("%w: at most 20 accounts", ErrInvalid)
	}
	return out, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
