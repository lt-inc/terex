package domain

import "time"

type CatalogEntry struct {
	Ref, Title, Description, Language, Kind, SourceURL string
	TelegramID, Members                                int64
}

type CatalogPermission struct {
	TelegramID, ChannelID int64
	Ref, RulesURL         string
	AllowText, AllowPhoto bool
	RepeatHours, TopicID  int
	ValidFrom, ExpiresAt  time.Time
}

// A campaign is a persistent policy. Each scheduled placement belongs to a finite broadcast run.
type BroadcastCampaign struct {
	ChannelID     int64  `json:"channel_id"`
	AdPostID      int64  `json:"ad_post_id"`
	Mode          string `json:"mode"`
	IntervalHours int    `json:"interval_hours"`
}

type CampaignPlacement struct {
	Ref       string     `json:"ref"`
	Title     string     `json:"title"`
	RulesURL  string     `json:"rules_url"`
	TopicID   int        `json:"topic_id"`
	Status    string     `json:"status"`
	NextAt    *time.Time `json:"next_at"`
	LastRunID *int64     `json:"last_run_id"`
	SearchURL string     `json:"source_url"`
}

type CatalogSourceStats struct {
	URL           string     `json:"url"`
	UpdatedAt     *time.Time `json:"updated_at"`
	Entries       int        `json:"entries"`
	Approved      int        `json:"approved"`
	LastError     string     `json:"last_error"`
	GitHubLicense string     `json:"github_license,omitempty"`
}

type CampaignOverview struct {
	BroadcastCampaign
	DeliveryEnabled bool                 `json:"delivery_enabled"`
	Sources         []CatalogSourceStats `json:"sources"`
	Placements      []CampaignPlacement  `json:"placements"`
}
