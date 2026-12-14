package domain

import "time"

const DefaultBroadcastModeratorID int64 = 6212219963 // @pr_gramapp
const DefaultBroadcastCooldownHours = 3

// Broadcast run statuses. A run is one "advertising pass": a set of adverts posted into a set of chats.
const (
	RunRunning   = "running"
	RunPaused    = "paused"
	RunDone      = "done"
	RunCancelled = "cancelled"
)

// Broadcast send statuses (one advert into one chat).
const (
	SendQueued       = "queued"
	SendAwaitingJoin = "awaiting_join"
	SendSending      = "sending"
	SendSent         = "sent"
	SendFailed       = "failed"
	SendSkipped      = "skipped"
)

// BroadcastChat is a chat the userbot posts adverts into. Keywords are words the chat's moderation
// requires in a message: those missing from the advert are appended, so it is not deleted at once.
type BroadcastChat struct {
	TelegramID         *int64     `json:"-"`
	ID                 int64      `json:"id"`
	Ref                string     `json:"ref"` // @name, t.me/name or a t.me/+invite link, as the userbot resolves it
	Title              string     `json:"title"`
	Keywords           []string   `json:"keywords"`
	Note               string     `json:"note"`
	RulesURL           string     `json:"rules_url"`
	Enabled            bool       `json:"enabled"`
	AllChannels        bool       `json:"all_channels"`
	ChannelIDs         []int64    `json:"channel_ids"`
	ModeratorID        int64      `json:"subscription_moderator_id"` // zero disables subscription handling
	BlacklistedAt      *time.Time `json:"blacklisted_at"`
	RestrictedAccounts int        `json:"restricted_accounts"`
	BlacklistReason    string     `json:"blacklist_reason"`
	CooldownHours      int        `json:"cooldown_hours"` // minimum pause between two adverts in this chat
	JoinedAt           *time.Time `json:"joined_at"`
	LastError          string     `json:"last_error"`
	Sent               int        `json:"sent"`
	Survived           int        `json:"survived"` // sent adverts still in the chat at the last check
	Deleted            int        `json:"deleted"`  // sent adverts that were removed
	Joins              int        `json:"joins"`    // people who joined our channel through this chat's links
	LastSentAt         *time.Time `json:"last_sent_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

// BroadcastRun is an advertising pass.
type BroadcastRun struct {
	ID              int64      `json:"id"`
	ChannelID       *int64     `json:"channel_id"` // legacy runs can contain ads from multiple channels
	IncludeNewChats bool       `json:"include_new_chats"`
	RepeatHours     int        `json:"repeat_hours"`
	RepeatAt        *time.Time `json:"repeat_at"`
	RepeatParentID  *int64     `json:"repeat_parent_id"`
	Name            string     `json:"name"`
	Status          string     `json:"status"`
	DelayMin        int        `json:"delay_min"` // seconds between two sends
	DelayMax        int        `json:"delay_max"`
	NextAt          *time.Time `json:"next_at"`
	StartedAt       *time.Time `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	CreatedAt       time.Time  `json:"created_at"`
	Ads             []RunAd    `json:"ads"`
	Total           int        `json:"total"`
	Queued          int        `json:"queued"`
	Sent            int        `json:"sent"`
	Failed          int        `json:"failed"`
	Skipped         int        `json:"skipped"`
	AwaitingJoin    int        `json:"awaiting_join"`
	Survived        int        `json:"survived"`
	Deleted         int        `json:"deleted"`
	Joins           int        `json:"joins"`
	Active          int        `json:"active"` // of the joins, still subscribed

	CampaignChannelID *int64 `json:"campaign_channel_id,omitempty"`
}

// RunAd is an advert taking part in a run, with the channel it promotes.
type RunAd struct {
	ID           int64  `json:"id"`
	ChannelID    int64  `json:"channel_id"`
	Title        string `json:"title"`
	ChannelTitle string `json:"channel_title"`
	Sends        int    `json:"sends"`
	Joins        int    `json:"joins"`
}

// BroadcastSend is one advert posted (or to be posted) into one chat, with its own invite link.
type BroadcastSend struct {
	ID                    int64      `json:"id"`
	RunID                 int64      `json:"run_id"`
	ChatID                int64      `json:"chat_id"`
	ChatRef               string     `json:"chat_ref"`
	ChatTitle             string     `json:"chat_title"`
	AdPostID              int64      `json:"ad_post_id"`
	AdTitle               string     `json:"ad_title"`
	Status                string     `json:"status"`
	Error                 string     `json:"error"`
	InviteLink            string     `json:"invite_link"`
	MessageID             *int64     `json:"message_id"`
	FirstMessageID        *int64     `json:"first_message_id"`
	SubscriptionChannelID *int64     `json:"subscription_channel_id"`
	SubscriptionState     string     `json:"subscription_state"`
	SubscriptionNote      string     `json:"subscription_note"`
	SubscriptionRetried   bool       `json:"subscription_retried"`
	MembershipDenied      bool       `json:"membership_denied"`
	Retryable             bool       `json:"retryable"`
	Uncertain             bool       `json:"uncertain"`
	UserbotID             *int64     `json:"userbot_id"`
	ProcessedAt           *time.Time `json:"processed_at,omitempty"`
	ModeratorChecked      bool       `json:"moderator_checked"`
	Survived              *bool      `json:"survived"`
	Checks                int        `json:"checks"`
	CheckedAt             *time.Time `json:"checked_at"`
	SentAt                *time.Time `json:"sent_at"`
	Joins                 int        `json:"joins"`
	CreatedAt             time.Time  `json:"created_at"`
}

func (c BroadcastChat) Eligible(channelID int64) bool {
	if !c.Enabled || c.BlacklistedAt != nil {
		return false
	}
	if c.AllChannels {
		return true
	}
	for _, id := range c.ChannelIDs {
		if id == channelID {
			return true
		}
	}
	return false
}
