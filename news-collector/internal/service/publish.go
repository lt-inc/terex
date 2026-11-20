package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/metrics"
	"terex/news-collector/internal/repository/telegram"
)

// publishDue sends approved posts whose time has come.
func (s *Service) publishDue(ctx context.Context) error {
	s.pubMu.Lock()
	defer s.pubMu.Unlock()
	posts, err := s.store.DuePosts(ctx, s.now(), 10)
	if err != nil {
		return err
	}
	for _, p := range posts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		claimed, err := s.store.ClaimPost(ctx, p.ID)
		if err != nil {
			return err
		}
		if !claimed {
			continue
		}
		s.send(ctx, p)
	}
	return nil
}

func (s *Service) send(ctx context.Context, p domain.Post) {
	fail := func(msg string, retry *time.Time) {
		outcome := "failed"
		if retry != nil {
			outcome = "retry"
		}
		metrics.PostSendFailures.WithLabelValues(flowLabel(p.FlowID), outcome).Inc()
		if err := s.store.MarkSendFailed(ctx, p.ID, msg, retry); err != nil {
			s.log.Error("post state update failed", "post", p.ID, "err", err)
		}
		s.log.Warn("post not published", "post", p.ID, "reason", msg, "retry", retry != nil)
	}
	flow, err := s.store.Flow(ctx, p.FlowID)
	if err != nil || flow.ChannelID == nil {
		fail("the flow has no Telegram channel", nil)
		return
	}
	ch, err := s.store.Channel(ctx, *flow.ChannelID)
	if err != nil {
		fail("Telegram channel not found", nil)
		return
	}
	token, err := s.channelToken(ch)
	if err != nil {
		fail(err.Error(), nil)
		return
	}
	id, err := s.deliver(ctx, token, ch.ChatID, p, flow)
	if err == nil {
		if err = s.store.MarkPublished(ctx, p.ID, id); err != nil {
			s.log.Error("published post could not be marked", "post", p.ID, "message", id, "err", err)
		}
		metrics.PostsPublished.WithLabelValues(flowLabel(p.FlowID)).Inc()
		metrics.PostPublishDelay.Observe(s.now().Sub(p.CreatedAt).Seconds())
		s.log.Info("post published", "post", p.ID, "flow", p.FlowID, "message", id)
		return
	}
	var tgErr *telegram.Error
	if errors.As(err, &tgErr) {
		if tgErr.Code == 401 || tgErr.Code == 403 {
			_ = s.store.SetChannelVerification(ctx, ch.ID, "error", ch.BotUsername, ch.ChatTitle, tgErr.Message)
		}
		if tgErr.RetryAfter > 0 {
			at := s.now().Add(tgErr.RetryAfter + time.Second)
			fail(tgErr.Error(), &at)
			return
		}
		if tgErr.Permanent() {
			fail(tgErr.Error(), nil)
			return
		}
	}
	if p.Attempts < 2 {
		at := s.now().Add(time.Duration(1<<p.Attempts) * time.Minute)
		fail(err.Error(), &at)
		return
	}
	fail(err.Error(), nil)
}

func (s *Service) channelToken(ch domain.Channel) (string, error) {
	if len(ch.TokenEnc) == 0 {
		if s.defaultBot != "" {
			return s.defaultBot, nil
		}
		return "", fmt.Errorf("%w: the channel has no bot token and TELEGRAM_BOT_TOKEN is not set", domain.ErrInvalid)
	}
	stored, err := s.sealer.Open(ch.TokenEnc)
	if s.defaultBot != "" && (err != nil || telegram.BotID(stored) == telegram.BotID(s.defaultBot)) {
		// the shared bot (possibly with a rotated token), or a token we can no longer decrypt
		return s.defaultBot, nil
	}
	return stored, err
}

// deliver sends the post: a photo with the text as caption when it fits (1024 characters), otherwise
// the text with the picture shown above it. A picture Telegram cannot fetch never blocks the post.
func (s *Service) deliver(ctx context.Context, token, chatID string, p domain.Post, flow domain.Flow) (int64, error) {
	text := RenderHTML(p, RenderOptions{Lang: flow.Language, Footer: flow.Footer})
	if p.ImageURL == "" {
		id, err := s.tg.SendMessage(ctx, token, chatID, text, false)
		if err == nil {
			metrics.PostImages.WithLabelValues("none").Inc()
		}
		return id, err
	}
	var id int64
	var err error
	if plainLength(text) <= captionLimit {
		// Upload the bytes ourselves: Telegram never has to fetch the URL, so hotlink protection
		// or bot blocking on the image host cannot stop the post.
		sent := false
		if s.checker != nil {
			data, ct, derr := s.checker.Download(ctx, p.ImageURL)
			if derr == nil {
				id, err = s.tg.SendPhotoUpload(ctx, token, chatID, "image"+imageExt(ct), data, text)
				sent = err == nil
				if err != nil {
					var tgErr *telegram.Error
					if !errors.As(err, &tgErr) || tgErr.Code != 400 {
						return 0, err // network, flood control, kicked bot: the usual retry rules apply
					}
					s.log.Warn("photo rejected, sending the text with a preview", "post", p.ID, "err", err)
				}
			} else {
				s.log.Warn("image download failed, sending the text with a preview", "post", p.ID, "err", derr)
			}
		} else if id, err = s.tg.SendPhoto(ctx, token, chatID, p.ImageURL, text); err == nil {
			sent = true
		}
		if sent {
			metrics.PostImages.WithLabelValues("photo").Inc()
			return id, nil
		}
	}
	id, err = s.tg.SendWithImagePreview(ctx, token, chatID, text, p.ImageURL)
	if err == nil {
		metrics.PostImages.WithLabelValues("preview").Inc()
	}
	return id, err
}

func imageExt(contentType string) string {
	switch contentType {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ".jpg"
}
