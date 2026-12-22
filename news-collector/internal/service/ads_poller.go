package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/telegram"
)

// The join tracker long-polls getUpdates for every bot that serves a channel. Telegram reports a join
// through a link the bot created together with that link, so each advert's joins are counted exactly.
// A leave carries no link: it is matched to the adverts the person joined that channel through.
// Only one consumer may poll a bot; a second one gets HTTP 409 and backs off.

var adAllowedUpdates = []string{"chat_member", "message"}

type memberChange int

const (
	memberNone memberChange = iota
	memberJoined
	memberLeft
)

func isMember(m telegram.MemberState) bool {
	switch m.Status {
	case "creator", "administrator", "member":
		return true
	case "restricted":
		return m.IsMember != nil && *m.IsMember
	}
	return false
}

// classifyMemberUpdate tells a join from a leave; other changes (promotions, restrictions) are ignored.
func classifyMemberUpdate(u telegram.ChatMemberUpdated) memberChange {
	was, is := isMember(u.OldChatMember), isMember(u.NewChatMember)
	switch {
	case !was && is:
		return memberJoined
	case was && !is:
		return memberLeft
	}
	return memberNone
}

type botWorker struct {
	token  string
	cancel context.CancelFunc
}

type botInfo struct{ token, username string }

// adBots is the poller's view of the channels: who polls what, and which chat is which channel.
type adBots struct {
	mu       sync.Mutex
	workers  map[int64]*botWorker
	owners   map[int64]int64
	channels map[string]int64 // "@name" (lower case) or numeric chat id -> channel id
}

// RunAdTracker keeps one poller per bot until the context ends; the set of bots is re-read every minute.
func (s *Service) RunAdTracker(ctx context.Context) {
	bots := &adBots{workers: map[int64]*botWorker{}, channels: map[string]int64{}}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.syncAdBots(ctx, bots)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) syncAdBots(ctx context.Context, bots *adBots) {
	if s.sealer == nil && s.defaultBot == "" {
		return
	}
	chs, err := s.store.Channels(ctx)
	if err != nil {
		s.log.Warn("join tracker: channels unavailable", "err", err)
		return
	}
	tokens := map[int64]botInfo{}
	refs := map[string]int64{}
	owners := map[int64]int64{}
	for _, ch := range chs {
		refs[strings.ToLower(ch.ChatID)] = ch.ID
		token, err := s.channelToken(ch)
		if err != nil {
			continue
		}
		id, err := strconv.ParseInt(telegram.BotID(token), 10, 64)
		if err != nil || id == 0 {
			continue
		}
		owners[ch.ID] = id
		if _, ok := tokens[id]; !ok {
			tokens[id] = botInfo{token: token, username: ch.BotUsername}
		}
	}
	bots.mu.Lock()
	defer bots.mu.Unlock()
	bots.channels = refs
	bots.owners = owners
	for id, w := range bots.workers {
		if tokens[id].token != w.token { // bot removed or its token replaced
			w.cancel()
			delete(bots.workers, id)
		}
	}
	for id, info := range tokens {
		if _, ok := bots.workers[id]; ok {
			continue
		}
		wctx, cancel := context.WithCancel(ctx)
		bots.workers[id] = &botWorker{token: info.token, cancel: cancel}
		go s.pollBot(wctx, bots, id, info)
	}
}

func (b *adBots) channelOf(chat telegram.UpdateChat) (int64, int64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if chat.Username != "" {
		if id, ok := b.channels["@"+strings.ToLower(chat.Username)]; ok {
			return id, b.owners[id], true
		}
	}
	id, ok := b.channels[strconv.FormatInt(chat.ID, 10)]
	return id, b.owners[id], ok
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (s *Service) pollBot(ctx context.Context, bots *adBots, botID int64, bot botInfo) {
	token := bot.token
	log := s.log.With("bot", botID)
	offset, err := s.store.BotOffset(ctx, botID)
	if err != nil {
		log.Warn("join tracker: offset unavailable", "err", err)
		offset = 0
	}
	failures := 0
	for ctx.Err() == nil {
		updates, err := s.tg.GetUpdates(ctx, token, offset, adAllowedUpdates)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			failures++
			wait := min(time.Duration(failures)*5*time.Second, 2*time.Minute)
			var tg *telegram.Error
			if errors.As(err, &tg) {
				switch {
				case tg.Code == 409:
					wait = time.Minute // a webhook or another poller owns this bot
				case tg.Code == 401 || tg.Code == 404:
					wait = 10 * time.Minute
				case tg.RetryAfter > 0:
					wait = tg.RetryAfter + time.Second
				}
			}
			if serr := s.store.SaveBotPoll(context.WithoutCancel(ctx), botID, bot.username, 0, err.Error()); serr != nil {
				log.Warn("join tracker: state not saved", "err", serr)
			}
			if failures == 1 || failures%20 == 0 {
				log.Warn("join tracker: getUpdates failed", "err", err, "retry_in", wait.String())
			}
			if !sleepCtx(ctx, wait) {
				return
			}
			continue
		}
		failures = 0
		next := offset
		for _, u := range updates {
			if err := s.handleUpdate(ctx, bots, botID, u); err != nil {
				// Keep the offset at this update: it is requested again after the pause, so no join is lost.
				log.Warn("join tracker: update not stored", "update", u.UpdateID, "err", err)
				break
			}
			next = u.UpdateID + 1
		}
		if err := s.store.SaveBotPoll(ctx, botID, bot.username, next, ""); err != nil && ctx.Err() == nil {
			log.Warn("join tracker: offset not saved", "err", err)
		}
		if next == offset && len(updates) > 0 {
			if !sleepCtx(ctx, 5*time.Second) {
				return
			}
		}
		offset = next
	}
}

func (s *Service) handleUpdate(ctx context.Context, bots *adBots, botID int64, u telegram.Update) error {
	switch {
	case u.ChatMember != nil:
		m := u.ChatMember
		at := time.Unix(m.Date, 0)
		user := m.NewChatMember.User.ID
		change := classifyMemberUpdate(*m)
		ch, owner, known := bots.channelOf(m.Chat)
		if known && owner == botID && change != memberNone && !m.NewChatMember.User.IsBot {
			if err := s.store.RecordMovement(ctx, ch, botID, u.UpdateID, at, change == memberJoined, strconv.FormatInt(m.Chat.ID, 10), "@"+m.Chat.Username); err != nil {
				return err
			}
		}
		switch change {
		case memberJoined:
			if m.InviteLink == nil || m.InviteLink.InviteLink == "" {
				return nil
			}
			ok, err := s.store.RecordAdJoin(ctx, m.InviteLink.InviteLink, user, at)
			if ok {
				s.log.Info("ad join", "bot", botID, "chat", m.Chat.ID)
			}
			return err
		case memberLeft:
			if !known {
				return nil
			}
			_, err := s.store.RecordAdLeave(ctx, ch, user, at)
			return err
		}
	case u.Message != nil:
		msg := u.Message
		cmd, _, _ := strings.Cut(strings.TrimSpace(msg.Text), " ")
		if msg.Chat.Type != "private" || msg.From == nil || msg.From.IsBot || !strings.HasPrefix(cmd, "/start") {
			return nil
		}
		return s.store.UpsertAdRecipient(ctx, domain.AdRecipient{BotID: botID, UserID: msg.From.ID, Username: msg.From.Username, FirstName: msg.From.FirstName})
	}
	return nil
}
