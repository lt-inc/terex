package service

import (
	"context"
	"fmt"

	"terex/news-collector/internal/domain"
)

func (s *Service) Campaign(ctx context.Context, channelID int64) (domain.CampaignOverview, error) {
	out, err := s.store.Campaign(ctx, channelID, s.now())
	if err != nil {
		return out, err
	}
	out.DeliveryEnabled = s.campaignDelivery
	out.Sources, err = s.store.CatalogSourceStats(ctx, channelID)
	return out, err
}

func (s *Service) SaveCampaign(ctx context.Context, c domain.BroadcastCampaign) (domain.CampaignOverview, error) {
	if c.ChannelID <= 0 || c.AdPostID <= 0 || c.IntervalHours < 3 || c.IntervalHours > 8760 {
		return domain.CampaignOverview{}, fmt.Errorf("%w: choose an advert and an interval of 3 to 8760 hours", domain.ErrInvalid)
	}
	switch c.Mode {
	case "preview", "paused":
	case "active":
		if !s.campaignDelivery {
			return domain.CampaignOverview{}, fmt.Errorf("%w: campaign delivery is disabled on this server", domain.ErrConflict)
		}
	default:
		return domain.CampaignOverview{}, fmt.Errorf("%w: unknown campaign mode", domain.ErrInvalid)
	}
	if err := s.store.SaveCampaign(ctx, c); err != nil {
		return domain.CampaignOverview{}, err
	}
	return s.Campaign(ctx, c.ChannelID)
}

func (s *Service) WithCampaignDelivery(enabled bool) {
	s.campaignDelivery = enabled
}
