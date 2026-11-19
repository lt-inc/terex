package telegram

import (
	"context"
	"strings"
)

// User is the sender of a message or the subject of a membership change.
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

// UpdateChat is the chat an update happened in.
type UpdateChat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Username string `json:"username"`
}

type Message struct {
	MessageID int64      `json:"message_id"`
	From      *User      `json:"from"`
	Chat      UpdateChat `json:"chat"`
	Date      int64      `json:"date"`
	Text      string     `json:"text"`
}

// MemberState is one side of a membership change.
type MemberState struct {
	Status   string `json:"status"` // creator | administrator | member | restricted | left | kicked
	User     User   `json:"user"`
	IsMember *bool  `json:"is_member"` // restricted members only
}

// InviteLink as Telegram returns it. Links created by the bot itself come back in full.
type InviteLink struct {
	InviteLink string `json:"invite_link"`
	Name       string `json:"name"`
	IsRevoked  bool   `json:"is_revoked"`
}

type ChatMemberUpdated struct {
	Chat          UpdateChat  `json:"chat"`
	From          User        `json:"from"`
	Date          int64       `json:"date"`
	OldChatMember MemberState `json:"old_chat_member"`
	NewChatMember MemberState `json:"new_chat_member"`
	InviteLink    *InviteLink `json:"invite_link"`
}

type Update struct {
	UpdateID   int64              `json:"update_id"`
	Message    *Message           `json:"message"`
	ChatMember *ChatMemberUpdated `json:"chat_member"`
}

// PollTimeout is the long-poll wait in seconds; it stays below the client's HTTP timeout.
const PollTimeout = 20

// GetUpdates long-polls for updates starting at offset. Telegram only sends chat_member updates
// when they are listed in allowed, and it remembers the list for later calls.
func (c *Client) GetUpdates(ctx context.Context, token string, offset int64, allowed []string) ([]Update, error) {
	var out []Update
	err := c.call(ctx, token, "getUpdates", map[string]any{"offset": offset, "timeout": PollTimeout, "allowed_updates": allowed, "limit": 100}, &out)
	return out, err
}

// CreateInviteLink makes a named invite link for the chat (the name is at most 32 characters).
// The bot needs the can_invite_users right.
func (c *Client) CreateInviteLink(ctx context.Context, token, chatID, name string) (InviteLink, error) {
	var out InviteLink
	err := c.call(ctx, token, "createChatInviteLink", map[string]any{"chat_id": ChatParam(chatID), "name": truncateRunes(name, 32)}, &out)
	return out, err
}

// RevokeInviteLink stops the link from admitting anyone; people who already joined stay.
func (c *Client) RevokeInviteLink(ctx context.Context, token, chatID, link string) error {
	return c.call(ctx, token, "revokeChatInviteLink", map[string]any{"chat_id": ChatParam(chatID), "invite_link": link}, nil)
}

// BotID is the numeric bot id, the part of the token before the colon.
func BotID(token string) string {
	id, _, _ := strings.Cut(token, ":")
	return id
}

func truncateRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n]))
}
