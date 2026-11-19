package domain

import "time"

// Ad post statuses. An archived post is only hidden in the panel: its invite link keeps working,
// because the advert is already placed in someone else's channel. A revoked link no longer admits anyone.
const (
	AdActive   = "active"
	AdArchived = "archived"
	AdRevoked  = "revoked"
)

// AdTemplate is the layout of an advertising post for one of our channels. Body is Telegram HTML
// with placeholders: {{invite}}, {{channel}} and a {{#news}}…{{/news}} block repeated per news item
// with {{n}}, {{num}}, {{url}} and {{text}} inside.
type AdTemplate struct {
	ID           int64     `json:"id"`
	ChannelID    int64     `json:"channel_id"`
	ChannelTitle string    `json:"channel_title,omitempty"`
	Name         string    `json:"name"`
	Body         string    `json:"body"`
	ImageID      *int64    `json:"image_id"`
	NewsCount    int       `json:"news_count"`
	TeaserPrompt string    `json:"teaser_prompt"`
	Posts        int       `json:"posts"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// AdItem is one news line of an ad post: a link to a published post of the promoted channel and
// its teaser (inline Telegram HTML: the post title by default, or an LLM / hand-written hook).
type AdItem struct {
	PostID int64  `json:"post_id"`
	URL    string `json:"url"`
	Text   string `json:"text"`
}

// AdPost is one generated advert with its own invite link; joins through that link are counted.
type AdPost struct {
	ID           int64      `json:"id"`
	TemplateID   *int64     `json:"template_id"`
	TemplateName string     `json:"template_name"`
	ChannelID    int64      `json:"channel_id"`
	ChannelTitle string     `json:"channel_title"`
	Title        string     `json:"title"`
	Items        []AdItem   `json:"items"`
	HTML         string     `json:"html"`
	ImageID      *int64     `json:"image_id"`
	InviteLink   string     `json:"invite_link"`
	Status       string     `json:"status"`
	Joins        int        `json:"joins"`  // people who joined through the link
	Active       int        `json:"active"` // of them, still subscribed
	LastJoinAt   *time.Time `json:"last_join_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// AdNews is a published post of a channel that an ad can link to.
type AdNews struct {
	PostID      int64     `json:"post_id"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"published_at"`
	MessageID   int64     `json:"-"`
	Text        string    `json:"-"`
}

// AdRecipient is a person who started the bot in a private chat; finished adverts are sent to them.
type AdRecipient struct {
	UserID    int64     `json:"user_id"`
	BotID     int64     `json:"bot_id"`
	Username  string    `json:"username"`
	FirstName string    `json:"first_name"`
	CreatedAt time.Time `json:"created_at"`
}

type AdImage struct {
	ID          int64
	ContentType string
	Data        []byte
}

// BotPollState is the join tracker's progress for one bot.
type BotPollState struct {
	BotID       int64      `json:"bot_id"`
	BotUsername string     `json:"bot_username"`
	LastOKAt    *time.Time `json:"last_ok_at"`
	LastError   string     `json:"last_error"`
}
