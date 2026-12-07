package service

import (
	"context"
	"errors"
	"strings"
	"sync"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/telegram"
)

// ChannelMembership is one channel of the network and whether the asked user is in it.
type ChannelMembership struct {
	Title  string `json:"title"`
	Link   string `json:"link,omitempty"` // t.me link for public channels
	Joined bool   `json:"joined"`
}

// Membership says whether a Telegram user is subscribed to every working channel of the network.
// Uncertain means Telegram could not answer for some channel (flood control, outage): the caller must not
// cache a negative result then.
type Membership struct {
	All       bool                `json:"all"`
	Total     int                 `json:"total"`
	Joined    int                 `json:"joined"`
	Uncertain bool                `json:"uncertain"`
	Channels  []ChannelMembership `json:"channels"`
}

func channelLink(chatID string) string {
	if name, ok := strings.CutPrefix(chatID, "@"); ok && name != "" {
		return "https://t.me/" + name
	}
	return ""
}

// checkMembership asks `member` about every channel concurrently. Channels that are not "ok" (bot removed,
// token revoked) are skipped: nobody can be required to join a channel the bot can no longer check.
// A Telegram 400/403 for a channel means "not a member" (unknown user); any other failure is uncertain.
func checkMembership(channels []domain.Channel, member func(domain.Channel) (bool, error)) Membership {
	var live []domain.Channel
	for _, ch := range channels {
		if ch.Status == "ok" {
			live = append(live, ch)
		}
	}
	out := Membership{Total: len(live), Channels: make([]ChannelMembership, len(live))}
	uncertain := make([]bool, len(live))
	var wg sync.WaitGroup
	for i, ch := range live {
		wg.Add(1)
		go func() {
			defer wg.Done()
			joined, err := member(ch)
			var tgErr *telegram.Error
			if err != nil && !(errors.As(err, &tgErr) && tgErr.Permanent()) {
				uncertain[i] = true
			}
			out.Channels[i] = ChannelMembership{Title: ch.Title, Link: channelLink(ch.ChatID), Joined: err == nil && joined}
		}()
	}
	wg.Wait()
	for i, c := range out.Channels {
		if c.Joined {
			out.Joined++
		}
		out.Uncertain = out.Uncertain || uncertain[i]
	}
	out.All = out.Total > 0 && out.Joined == out.Total
	return out
}

// Membership checks one Telegram account against all working channels with each channel's own bot.
func (s *Service) Membership(ctx context.Context, telegramID int64) (Membership, error) {
	channels, err := s.store.Channels(ctx)
	if err != nil {
		return Membership{}, err
	}
	return checkMembership(channels, func(ch domain.Channel) (bool, error) {
		token, err := s.channelToken(ch)
		if err != nil {
			return false, err
		}
		m, err := s.tg.GetMember(ctx, token, ch.ChatID, telegramID)
		return m.Joined(), err
	}), nil
}
