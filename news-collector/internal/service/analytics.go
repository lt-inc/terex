package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/telegram"
	"terex/news-collector/internal/repository/userbot"
)

func (s *Service) ChannelStats(ctx context.Context, days int) ([]domain.ChannelStats, error) {
	return s.store.ChannelStats(ctx, days)
}

// Use existing connections only. Keep polling, publishing and LLM work independent.
func (s *Service) RunChannelStats(ctx context.Context) {
	if !sleepCtx(ctx, 15*time.Second) {
		return
	}
	var cooldown time.Time
	for ctx.Err() == nil {
		channels, err := s.store.Channels(ctx)
		if err != nil {
			s.log.Warn("channel stats: channels unavailable")
		}
		for _, ch := range channels {
			if ctx.Err() != nil {
				return
			}
			c, cancel := context.WithTimeout(ctx, 45*time.Second)
			s.sampleChannel(c, ch, &cooldown)
			cancel()
			if !sleepCtx(ctx, time.Second) {
				return
			}
		}
		if !sleepCtx(ctx, 15*time.Minute) {
			return
		}
	}
}

func (s *Service) sampleChannel(ctx context.Context, ch domain.Channel, cooldown *time.Time) {
	token, err := s.channelToken(ch)
	bot, _ := strconv.ParseInt(telegram.BotID(token), 10, 64)
	var members *int
	var history map[int]domain.ChannelReach
	issue := "bot"
	if err == nil {
		if n, e := s.tg.MemberCount(ctx, token, ch.ChatID); e == nil {
			members = &n
			issue = "account"
		}
		if s.now().Before(*cooldown) {
			issue = "wait"
		} else {
			for _, b := range s.userbots.snapshot() {
				manager, ok := b.(*userbot.Manager)
				if !ok || !manager.Ready() || manager.Status().Paused {
					continue
				}
				chat, e := s.tg.GetChat(ctx, token, ch.ChatID)
				if e != nil || chat.Type != "channel" {
					issue = "access"
					break
				}
				history, e = manager.ChannelHistory(ctx, chat.ID, chat.Username, s.now())
				issue = ""
				if e != nil {
					issue = "access"
					var flood *userbot.FloodError
					if errors.As(e, &flood) {
						*cooldown = s.now().Add(flood.Wait + time.Second)
						issue = "wait"
					}
				}
				break
			}
		}
	}
	if members == nil {
		issue = "bot"
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if e := s.store.SaveSample(save, ch, bot, members, history, issue); e != nil {
		s.log.Warn("channel stats: sample not stored", "channel", ch.ID, "err", e)
	}
}
