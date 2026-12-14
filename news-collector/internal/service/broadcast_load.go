package service

import (
	"context"
	"math"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/postgres"
	"terex/news-collector/internal/repository/userbot"
)

type BroadcastAccountLoad struct {
	Paused      bool       `json:"paused"`
	Slot        int        `json:"slot,omitempty"`
	UserID      int64      `json:"user_id,omitempty"`
	Name        string     `json:"name,omitempty"`
	State       string     `json:"state"`
	Processed   int        `json:"processed"`
	Sent        int        `json:"sent"`
	PauseUntil  *time.Time `json:"pause_until,omitempty"`
	PauseReason string     `json:"pause_reason,omitempty"`
	ActiveRunID *int64     `json:"active_run_id,omitempty"`
	ActiveChat  string     `json:"active_chat,omitempty"`
}

func (s *Service) broadcastAccountLoad(ctx context.Context, sends []domain.BroadcastSend) ([]BroadcastAccountLoad, error) {
	activities, err := s.store.BroadcastActivities(ctx, s.now())
	if err != nil {
		return nil, err
	}
	active := make(map[int64]postgres.BroadcastActivity, len(activities))
	for _, a := range activities {
		active[a.UserID] = a
	}

	load := make([]BroadcastAccountLoad, 0)
	byID := make(map[int64]int)
	for slot, bot := range s.userbots.snapshot() {
		st := bot.Status()
		a := active[st.UserID]
		if st.UserID > 0 {
			if _, exists := byID[st.UserID]; exists {
				continue
			}
			byID[st.UserID] = len(load)
		}
		load = append(load, BroadcastAccountLoad{Paused: st.Paused, Slot: slot + 1, UserID: st.UserID, Name: firstNonEmpty(st.Name, st.Username), State: st.State,
			PauseUntil: a.PauseUntil, PauseReason: a.PauseReason, ActiveRunID: a.RunID, ActiveChat: a.Chat})
	}
	for _, send := range sends {
		if send.UserbotID == nil {
			continue
		}
		id := *send.UserbotID
		i, ok := byID[id]
		if !ok {
			i = len(load)
			byID[id] = i
			load = append(load, BroadcastAccountLoad{UserID: id, State: "offline"})
		}
		switch send.Status {
		case domain.SendSent:
			load[i].Sent++
			load[i].Processed++
		case domain.SendFailed, domain.SendSkipped:
			load[i].Processed++
		}
	}
	return load, nil
}

// Use recent completions from this pass, including terminal failures that advance the queue.
func estimateBroadcastETA(now time.Time, run domain.BroadcastRun, sends []domain.BroadcastSend, accounts []BroadcastAccountLoad) *int {
	if run.Status != domain.RunRunning || run.StartedAt == nil || run.Queued == 0 {
		return nil
	}
	var earliest time.Time
	ready := make(map[int64]bool, len(accounts))
	for _, account := range accounts {
		if account.Paused || account.State != userbot.StateReady {
			continue
		}
		ready[account.UserID] = true
		available := now
		if account.PauseUntil != nil && account.PauseUntil.After(now) {
			available = *account.PauseUntil
		}
		if earliest.IsZero() || available.Before(earliest) {
			earliest = available
		}
	}
	if earliest.IsZero() {
		return nil
	}

	since := now.Add(-15 * time.Minute)
	if run.StartedAt.After(since) {
		since = *run.StartedAt
	}
	completed := 0
	for _, send := range sends {
		if send.Status == domain.SendQueued && send.UserbotID != nil && !ready[*send.UserbotID] {
			return nil
		}
		if send.ProcessedAt != nil && send.ProcessedAt.After(since) && !send.Uncertain {
			completed++
		}
	}
	if completed < 3 || now.Sub(since) < 10*time.Second {
		return nil
	}
	remaining := int(math.Ceil(earliest.Sub(now).Seconds() + now.Sub(since).Seconds()*float64(run.Queued)/float64(completed)))
	return &remaining
}

type AccountOverview struct {
	Slot int `json:"slot"`
	userbot.Status
	Stats       postgres.AccountStats `json:"stats"`
	PauseUntil  *time.Time            `json:"pause_until,omitempty"`
	PauseReason string                `json:"pause_reason,omitempty"`
	ActiveRunID *int64                `json:"active_run_id,omitempty"`
}

func (s *Service) UserbotOverview(ctx context.Context) ([]AccountOverview, error) {
	now := s.now()
	stats, err := s.store.BroadcastStats(ctx, now.Add(-7*24*time.Hour))
	if err != nil {
		return nil, err
	}
	activities, err := s.store.BroadcastActivities(ctx, now)
	if err != nil {
		return nil, err
	}
	active := map[int64]postgres.BroadcastActivity{}
	for _, a := range activities {
		active[a.UserID] = a
	}
	out := []AccountOverview{}
	for i, bot := range s.userbots.snapshot() {
		st := bot.Status()
		st.Phone = ""
		a := active[st.UserID]
		out = append(out, AccountOverview{Slot: i + 1, Status: st, Stats: stats[st.UserID], PauseUntil: a.PauseUntil, PauseReason: a.PauseReason, ActiveRunID: a.RunID})
	}
	return out, nil
}
