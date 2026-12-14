package userbot

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var ErrSubscriptionReview = errors.New("subscription requirement needs manual review")

// A restriction on one membership says nothing about other chats or the account as a whole.
func IsMembershipDenied(err error) bool {
	if err == nil {
		return false
	}
	if tgerr.Is(err, "USER_BANNED_IN_CHANNEL") {
		return true
	}
	reason := strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
	return reason == "USER_BANNED_IN_CHANNEL" || reason == "Telegram запретил отправку сообщения в этот чат"
}

func IsDefiniteWriteRejection(err error) bool {
	return IsMembershipDenied(err) || tgerr.Is(err, "CHAT_WRITE_FORBIDDEN", "CHAT_SEND_PLAIN_FORBIDDEN", "CHAT_SEND_MEDIA_FORBIDDEN",
		"CHAT_SEND_PHOTOS_FORBIDDEN")
}

var (
	gateMarker  = regexp.MustCompile(`(?is)чтобы\s+писать\s+в\s+чат\s*,?\s*необходимо\s+подписаться\s+на\s+канал\s*:`)
	gateAddress = regexp.MustCompile(`(?i)(?:https?://|tg://|(?:t|telegram)\.me/)[^\s<>]+|@[a-z0-9_]+`)
	publicName  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{3,31}$`)
	inviteToken = regexp.MustCompile(`^[a-zA-Z0-9_-]{10,128}$`)
)

const subscriptionWindow = 30 * time.Second

// SubscriptionWatch only retains updates from one configured moderator and deletion IDs while
// an opted-in send is active. It is dropped on reconnect and is not a general history reader.
type SubscriptionWatch struct {
	m                  *Manager
	h                  *handle
	account, moderator int64
	bound              int64
	started            time.Time
	messages           []*tg.Message
	deleted            []deletion
}

type deletion struct {
	peer int64
	ids  []int
}

func (m *Manager) WatchSubscription(id int64) *SubscriptionWatch {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != StateReady || m.h == nil || m.self == nil || id <= 0 || m.watch != nil {
		return nil
	}
	w := &SubscriptionWatch{m: m, h: m.h, account: m.self.ID, moderator: id, started: time.Now()}
	m.watch = w
	return w
}

func (w *SubscriptionWatch) Close() {
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	if w.m.watch == w {
		w.m.watch = nil
	}
}

func (m *Manager) gateUpdates(ctx context.Context, h *handle, u tg.UpdatesClass) error {
	m.mu.Lock()
	w := m.watch
	if w == nil || w.h != h {
		m.mu.Unlock()
		return nil
	}
	var updates []tg.UpdateClass
	var users []tg.UserClass
	switch u := u.(type) {
	case *tg.Updates:
		updates, users = u.Updates, u.Users
	case *tg.UpdatesCombined:
		updates, users = u.Updates, u.Users
	case *tg.UpdateShort:
		updates = []tg.UpdateClass{u.Update}
	}
	m.mu.Unlock()

	// Cache only the configured moderator so its access hash can be used to verify admin rights.
	for _, u := range users {
		if user, ok := u.(*tg.User); ok && user.ID == w.moderator {
			_ = h.peers.Apply(ctx, []tg.UserClass{u}, nil)
			break
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.watch != w {
		return nil
	}
	for _, u := range updates {
		switch event := u.(type) {
		case *tg.UpdateNewChannelMessage:
			msg, ok := event.Message.(*tg.Message)
			if !ok || msg.Out || int64(msg.Date) < w.started.Unix()-2 || !gateMarker.MatchString(msg.Message) {
				continue
			}
			from, isUser := msg.FromID.(*tg.PeerUser)
			to, isChat := msg.PeerID.(*tg.PeerChannel)
			if isUser && isChat && from.UserID == w.moderator && (w.bound == 0 || w.bound == to.ChannelID) && len(w.messages) < 20 {
				w.messages = append(w.messages, msg)
			}
		case *tg.UpdateDeleteChannelMessages:
			if (w.bound == 0 || w.bound == event.ChannelID) && len(w.deleted) < 32 && len(event.Messages) <= 100 {
				w.deleted = append(w.deleted, deletion{event.ChannelID, append([]int(nil), event.Messages...)})
			}
		}
	}
	return nil
}

type subscriptionTarget struct {
	username   string
	inviteHash string
}

func oneGateChannel(msg *tg.Message) (subscriptionTarget, bool) {
	idx := gateMarker.FindStringIndex(msg.Message)
	if idx == nil {
		return subscriptionTarget{}, false
	}
	// Telegram entity offsets count UTF-16 code units. A text URL replaces its
	// visible label, which can look like a different destination (e.g. @chat).
	start := len(utf16.Encode([]rune(msg.Message[:idx[1]])))
	text := utf16.Encode([]rune(msg.Message[idx[1]:]))
	var links []string
	for _, e := range msg.Entities {
		link, ok := e.(*tg.MessageEntityTextURL)
		if !ok || link.Offset+link.Length <= start {
			continue
		}
		offset := link.Offset - start
		if offset < 0 || offset > len(text) || link.Length <= 0 || link.Length > len(text)-offset {
			return subscriptionTarget{}, false
		}
		for n := offset; n < offset+link.Length; n++ {
			text[n] = ' '
		}
		links = append(links, link.URL)
	}
	links = append(links, gateAddress.FindAllString(string(utf16.Decode(text)), -1)...)
	if markup, ok := msg.ReplyMarkup.(*tg.ReplyInlineMarkup); ok {
		for _, row := range markup.Rows {
			for _, b := range row.Buttons {
				direct, ok := b.Type.(*tg.InlineButtonTypeURL)
				if !ok {
					return subscriptionTarget{}, false
				}
				links = append(links, direct.URL)
			}
		}
	}
	var target subscriptionTarget
	for _, link := range links {
		candidate := parseSubscriptionTarget(link)
		if candidate == (subscriptionTarget{}) || target != (subscriptionTarget{}) && target != candidate {
			return subscriptionTarget{}, false
		}
		target = candidate
	}
	return target, target != (subscriptionTarget{})
}

func parseSubscriptionTarget(link string) subscriptionTarget {
	link = strings.TrimRight(link, ".,);!")
	name, mention := strings.CutPrefix(link, "@")
	if !mention {
		if strings.HasPrefix(link, "t.me/") || strings.HasPrefix(link, "telegram.me/") {
			link = "https://" + link
		}
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || (u.Host != "t.me" && u.Host != "telegram.me") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
			return subscriptionTarget{}
		}
		name = strings.TrimPrefix(u.Path, "/")
		hash, invite := strings.CutPrefix(name, "+")
		if !invite {
			hash, invite = strings.CutPrefix(name, "joinchat/")
		}
		if invite && inviteToken.MatchString(hash) {
			return subscriptionTarget{inviteHash: hash}
		}
	}
	if publicName.MatchString(name) {
		return subscriptionTarget{username: strings.ToLower(name)}
	}
	return subscriptionTarget{}
}

func relatedNotice(msg *tg.Message, account int64, id int) bool {
	if r, ok := msg.ReplyTo.(*tg.MessageReplyHeader); ok {
		if p, explicit := r.GetReplyToPeerID(); explicit {
			target, sameKind := p.(*tg.PeerChannel)
			group, isGroup := msg.PeerID.(*tg.PeerChannel)
			if !sameKind || !isGroup || target.ChannelID != group.ChannelID {
				return false
			}
		}
		reply, has := r.GetReplyToMsgID()
		if has {
			return id > 0 && reply == id
		}
	}
	// A name mention identifies the account. For a sent message require a reply to the exact ID.
	if id > 0 {
		return false
	}
	for _, e := range msg.Entities {
		if named, ok := e.(*tg.MessageEntityMentionName); ok && named.UserID == account {
			return true
		}
	}
	return false
}

type SubscriptionGate struct {
	ChannelID, AccountID int64
	Joined               bool
	Deadline             time.Time
	channel              peers.Channel
	inviteHash           string
	w                    *SubscriptionWatch
}

// Find waits briefly for a correlated notice, and for the exact deletion update when Telegram
// acknowledged the first post. A time window or a missing history entry is not proof of deletion.
func (w *SubscriptionWatch) Find(ctx context.Context, chat Chat, id int, since time.Time, wait time.Duration) (*SubscriptionGate, error) {
	group, ok := chat.peer.(peers.Channel)
	if !ok || !group.IsSupergroup() || chat.h != w.h {
		return nil, nil
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		w.m.mu.Lock()
		if w.m.h != w.h || w.m.self == nil || w.m.self.ID != w.account {
			w.m.mu.Unlock()
			return nil, ErrSubscriptionReview
		}
		w.bound = chat.ID
		var notice *tg.Message
		found := false
		for _, msg := range w.messages {
			if msg.PeerID.(*tg.PeerChannel).ChannelID == chat.ID && int64(msg.Date) >= since.Unix() && relatedNotice(msg, w.account, id) {
				if notice != nil {
					w.m.mu.Unlock()
					return nil, ErrSubscriptionReview
				}
				notice = msg
			}
		}
		if id > 0 {
			for _, event := range w.deleted {
				if event.peer == chat.ID {
					for _, deleted := range event.ids {
						if deleted == id {
							found = true
						}
					}
				}
			}
		}
		w.m.mu.Unlock()
		if notice != nil && (id <= 0 || found) {
			return w.verify(ctx, group, notice, since)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			if notice != nil {
				return nil, ErrSubscriptionReview
			}
			return nil, nil
		case <-tick.C:
		}
	}
}

func (w *SubscriptionWatch) verify(ctx context.Context, group peers.Channel, notice *tg.Message, since time.Time) (*SubscriptionGate, error) {
	target, ok := oneGateChannel(notice)
	if !ok {
		return nil, ErrSubscriptionReview
	}
	expires := since.Add(subscriptionWindow)
	ctx, cancel := context.WithDeadline(ctx, expires)
	defer cancel()
	user, err := w.h.peers.ResolveUserID(ctx, w.moderator)
	if err != nil {
		return nil, wrapRPC(err)
	}
	if !user.Raw().Bot {
		return nil, ErrSubscriptionReview
	}
	rights, err := w.h.api.ChannelsGetParticipant(ctx, &tg.ChannelsGetParticipantRequest{Channel: group.InputChannel(), Participant: user.InputPeer()})
	if err != nil {
		return nil, wrapRPC(err)
	}
	switch rights.Participant.(type) {
	case *tg.ChannelParticipantAdmin, *tg.ChannelParticipantCreator:
	default:
		return nil, ErrSubscriptionReview
	}
	g := &SubscriptionGate{AccountID: w.account, Deadline: expires, w: w}
	if target.inviteHash != "" {
		return g, g.checkInvite(ctx, target.inviteHash)
	}
	peer, err := w.h.peers.Resolve(ctx, target.username)
	if err != nil {
		return nil, wrapRPC(err)
	}
	channel, ok := peer.(peers.Channel)
	if !ok || !channel.IsBroadcast() {
		return nil, ErrSubscriptionReview
	}
	if public, ok := channel.Username(); !ok || !strings.EqualFold(public, target.username) {
		return nil, ErrSubscriptionReview
	}
	g.channel, g.ChannelID = channel, channel.ID()
	g.Joined, err = g.isMember(ctx)
	return g, err
}

func (g *SubscriptionGate) checkInvite(ctx context.Context, hash string) error {
	invite, err := g.w.h.api.MessagesCheckChatInvite(ctx, hash)
	if err != nil {
		return wrapRPC(err)
	}
	g.inviteHash = hash
	switch info := invite.(type) {
	case *tg.ChatInvite:
		// Telegram reveals the channel ID only after joining through this kind of invite.
		if _, paid := info.GetSubscriptionPricing(); !info.Broadcast || info.Megagroup || info.RequestNeeded || paid {
			return ErrSubscriptionReview
		}
	case *tg.ChatInvitePeek:
		if channel, ok := info.Chat.(*tg.Channel); !ok || channel.JoinRequest {
			return ErrSubscriptionReview
		}
		if err := g.setInviteChannel(info.Chat); err != nil {
			return err
		}
	case *tg.ChatInviteAlready:
		if err := g.setInviteChannel(info.Chat); err != nil {
			return err
		}
		g.Joined, err = g.isMember(ctx)
		if err == nil && !g.Joined {
			return ErrSubscriptionReview
		}
		return err
	default:
		return ErrSubscriptionReview
	}
	return nil
}

func (g *SubscriptionGate) setInviteChannel(chat tg.ChatClass) error {
	channel, ok := chat.(*tg.Channel)
	if !ok || !channel.Broadcast || channel.Megagroup || channel.ID <= 0 || g.ChannelID != 0 && channel.ID != g.ChannelID {
		return ErrSubscriptionReview
	}
	g.channel, g.ChannelID = g.w.h.peers.Channel(channel), channel.ID
	return nil
}

func (g *SubscriptionGate) isMember(ctx context.Context) (bool, error) {
	p, err := g.w.h.api.ChannelsGetParticipant(ctx, &tg.ChannelsGetParticipantRequest{Channel: g.channel.InputChannel(), Participant: &tg.InputPeerSelf{}})
	if tgerr.Is(err, "USER_NOT_PARTICIPANT") {
		return false, nil
	}
	if err != nil {
		return false, wrapRPC(err)
	}
	switch p.Participant.(type) {
	case *tg.ChannelParticipantSelf, *tg.ChannelParticipant, *tg.ChannelParticipantAdmin, *tg.ChannelParticipantCreator:
		return true, nil
	case *tg.ChannelParticipantLeft:
		return false, nil
	default:
		return false, ErrSubscriptionReview
	}
}

func (g *SubscriptionGate) Subscribe(ctx context.Context) error {
	w := g.w
	w.m.mu.Lock()
	same := w.m.h == w.h && w.m.self != nil && w.m.self.ID == g.AccountID
	w.m.mu.Unlock()
	if !same {
		return ErrSubscriptionReview
	}
	if !g.Joined {
		if g.inviteHash != "" {
			if err := g.importInvite(ctx); err != nil {
				return err
			}
		} else if err := g.channel.Join(ctx); err != nil && !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			return wrapRPC(err)
		}
	}
	ok, err := g.isMember(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrSubscriptionReview
	}
	return nil
}

func (g *SubscriptionGate) importInvite(ctx context.Context) error {
	result, err := g.w.h.api.MessagesImportChatInvite(ctx, g.inviteHash)
	if tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
		if err := g.checkInvite(ctx, g.inviteHash); err != nil {
			return err
		}
		if g.Joined {
			return nil
		}
		return ErrSubscriptionReview
	}
	if err != nil {
		return wrapRPC(err)
	}
	joined, ok := result.(*tg.MessagesChatInviteJoinResultOk)
	if !ok {
		return ErrSubscriptionReview
	}
	updates, ok := joined.Updates.(interface{ GetChats() []tg.ChatClass })
	if !ok || len(updates.GetChats()) != 1 {
		return ErrSubscriptionReview
	}
	return g.setInviteChannel(updates.GetChats()[0])
}
