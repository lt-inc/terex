package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"terex/news-collector/internal/domain"
)

// AdSeed is one template in the import file read by `collector seed-ads`.
type AdSeed struct {
	Channel      string `json:"channel"` // chat id as stored for the channel, e.g. "@AI_in_work"
	Name         string `json:"name"`
	Body         string `json:"body"`
	NewsCount    int    `json:"news_count"`
	TeaserPrompt string `json:"teaser_prompt"`
	ImageBase64  string `json:"image_base64"`
}

// SeedAdTemplates creates the templates that do not exist yet (same channel and name) and skips the rest,
// so running the import twice changes nothing.
func (s *Service) SeedAdTemplates(ctx context.Context, seeds []AdSeed) (created, skipped int, err error) {
	chs, err := s.store.Channels(ctx)
	if err != nil {
		return 0, 0, err
	}
	byChat := map[string]domain.Channel{}
	for _, ch := range chs {
		byChat[strings.ToLower(ch.ChatID)] = ch
	}
	for _, seed := range seeds {
		ch, ok := byChat[strings.ToLower(strings.TrimSpace(seed.Channel))]
		if !ok {
			return created, skipped, fmt.Errorf("template %q: channel %s is not connected", seed.Name, seed.Channel)
		}
		if _, err := s.store.AdTemplateByName(ctx, ch.ID, strings.TrimSpace(seed.Name)); err == nil {
			skipped++
			continue
		} else if !errors.Is(err, domain.ErrNotFound) {
			return created, skipped, err
		}
		t := domain.AdTemplate{ChannelID: ch.ID, Name: seed.Name, Body: seed.Body, NewsCount: seed.NewsCount, TeaserPrompt: seed.TeaserPrompt}
		if seed.ImageBase64 != "" {
			data, err := base64.StdEncoding.DecodeString(seed.ImageBase64)
			if err != nil {
				return created, skipped, fmt.Errorf("template %q: picture is not valid base64", seed.Name)
			}
			id, err := s.SaveAdImage(ctx, data)
			if err != nil {
				return created, skipped, fmt.Errorf("template %q: %w", seed.Name, err)
			}
			t.ImageID = &id
		}
		if _, err := s.SaveAdTemplate(ctx, t); err != nil {
			return created, skipped, fmt.Errorf("template %q: %w", seed.Name, err)
		}
		created++
	}
	return created, skipped, nil
}
