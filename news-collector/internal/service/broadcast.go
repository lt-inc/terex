package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math/rand/v2"
	"net/url"
	"regexp"
	"strings"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/postgres"
	"terex/news-collector/internal/repository/userbot"
)

// UserBot is the Telegram user account the broadcast posts as (the MTProto client).
type UserBot interface {
	Configured() bool
	Ready() bool
	Status() userbot.Status
	StartLogin(ctx context.Context, phone string) error
	SubmitCode(ctx context.Context, code string) error
	SubmitPassword(ctx context.Context, password string) error
	Logout(ctx context.Context, forget func(context.Context) error) error
	Join(ctx context.Context, ref string) (userbot.Chat, error)
	SendJoined(ctx context.Context, chat userbot.Chat, text string, img *userbot.Image) (int, error)
	WatchSubscription(moderator int64) *userbot.SubscriptionWatch
	Exists(ctx context.Context, ref string, id int) (bool, error)
}

// WithUserbot enables the broadcast. Without it the panel shows the userbot as not configured.
func (s *Service) WithUserbot(b UserBot) *Service {
	s.userbots = append(s.userbots, b)
	return s
}

const (
	maxBroadcastChats = 2000
	maxKeywords       = 20
	maxKeywordLen     = 64
	maxChatNote       = 500
	maxRunSends       = 2000

	checkFirst  = 90 * time.Second // when moderation bots have usually acted
	checkSecond = time.Hour        // and when human moderators have

	defaultDelayMin = 45
	defaultDelayMax = 120
)

// ---- userbot account ----

func (s *Service) UserbotStatus(slot int) userbot.Status {
	status := userbot.Status{State: userbot.StateDisabled}
	if slot >= 1 && slot <= len(s.userbots) {
		status = s.userbots[slot-1].Status()
	}
	status.Slots = len(s.userbots)
	ready := map[int64]bool{}
	for _, bot := range s.userbots {
		if b := bot.Status(); b.State == userbot.StateReady && b.UserID > 0 {
			ready[b.UserID] = true
		}
	}
	status.ReadyCount = len(ready)
	return status
}

func (s *Service) botForSlot(slot int) (UserBot, error) {
	if slot < 1 || slot > len(s.userbots) || !s.userbots[slot-1].Configured() {
		return nil, fmt.Errorf("%w: the userbot is not configured (USERBOT_API_ID and USERBOT_API_HASH)", domain.ErrInvalid)
	}
	return s.userbots[slot-1], nil
}

func userbotError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, userbot.ErrBadCode), errors.Is(err, userbot.ErrBadPasswd), errors.Is(err, userbot.ErrBadState), errors.Is(err, userbot.ErrNotReady):
		return fmt.Errorf("%w: %s", domain.ErrInvalid, err.Error())
	}
	return err
}

var phoneRe = regexp.MustCompile(`^\+?[0-9 ()\-]{7,20}$`)

func (s *Service) UserbotStartLogin(ctx context.Context, slot int, phone string) error {
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	phone = strings.TrimSpace(phone)
	if !phoneRe.MatchString(phone) {
		return fmt.Errorf("%w: enter the phone in the international format, e.g. +79991234567", domain.ErrInvalid)
	}
	return userbotError(b.StartLogin(ctx, phone))
}

func (s *Service) UserbotSubmitCode(ctx context.Context, slot int, code string) error {
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	return userbotError(b.SubmitCode(ctx, code))
}

func (s *Service) UserbotSubmitPassword(ctx context.Context, slot int, password string) error {
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	return userbotError(b.SubmitPassword(ctx, password))
}

func (s *Service) UserbotLogout(ctx context.Context, slot int) error {
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	return b.Logout(ctx, func(ctx context.Context) error { return s.store.DeleteUserbotSession(ctx, slot) })
}

// ---- chats ----

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)
	inviteRe   = regexp.MustCompile(`^(?:https?://)?(?:t|telegram)\.me/(?:\+|joinchat/)[A-Za-z0-9_-]{10,}$`)
)

// NormalizeChatRef accepts @name, name, t.me/name and t.me/+invite links and returns the form that is
// stored: "@name" for public chats, the https link for invites.
func NormalizeChatRef(raw string) (string, error) {
	ref := strings.TrimSpace(raw)
	if ref == "" {
		return "", errors.New("the chat is empty")
	}
	if inviteRe.MatchString(ref) {
		if !strings.HasPrefix(ref, "http") {
			ref = "https://" + ref
		}
		i := strings.Index(ref, ".me/")
		return "https://t.me/" + strings.Replace(ref[i+4:], "joinchat/", "+", 1), nil
	}
	name := strings.TrimPrefix(ref, "@")
	for _, prefix := range []string{"https://t.me/", "http://t.me/", "t.me/", "https://telegram.me/", "http://telegram.me/", "telegram.me/"} {
		if strings.HasPrefix(strings.ToLower(name), prefix) {
			name = name[len(prefix):]
			break
		}
	}
	if u, err := url.Parse("https://x/" + name); err == nil {
		name = strings.TrimPrefix(u.Path, "/")
	}
	name, _, _ = strings.Cut(name, "/")
	if !usernameRe.MatchString(name) {
		return "", fmt.Errorf("%q is not a chat: use @name, t.me/name or an invite link t.me/+…", raw)
	}
	return "@" + strings.ToLower(name), nil
}

func broadcastRefKey(ref string) string {
	if strings.HasPrefix(ref, "@") {
		return strings.ToLower(ref)
	}
	return ref
}

// NormalizeKeywords trims, drops empties and duplicates (case-insensitive) and enforces the limits.
func NormalizeKeywords(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, k := range in {
		k = strings.Join(strings.Fields(k), " ")
		if k == "" || seen[strings.ToLower(k)] {
			continue
		}
		if len([]rune(k)) > maxKeywordLen {
			return nil, fmt.Errorf("a keyword is longer than %d characters", maxKeywordLen)
		}
		seen[strings.ToLower(k)] = true
		out = append(out, k)
	}
	if len(out) > maxKeywords {
		return nil, fmt.Errorf("at most %d keywords per chat", maxKeywords)
	}
	return out, nil
}

func (s *Service) ListBroadcastChats(ctx context.Context, blacklisted bool) ([]domain.BroadcastChat, error) {
	chats, err := s.store.BroadcastChats(ctx)
	if err != nil {
		return nil, err
	}
	visible := chats[:0]
	for _, chat := range chats {
		if (chat.BlacklistedAt != nil) == blacklisted {
			visible = append(visible, chat)
		}
	}
	return visible, nil
}

func (s *Service) RestoreBlacklistedChat(ctx context.Context, id int64) error {
	return s.store.RestoreBlacklistedChat(ctx, id)
}

func (s *Service) SaveBroadcastChat(ctx context.Context, c domain.BroadcastChat) (domain.BroadcastChat, error) {
	ref, err := NormalizeChatRef(c.Ref)
	if err != nil {
		return c, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
	}
	if c.ID != 0 {
		existing, lookup := s.store.BroadcastChat(ctx, c.ID)
		if lookup != nil {
			return c, lookup
		}
		oldRef, parse := NormalizeChatRef(existing.Ref)
		if parse != nil || oldRef != ref {
			return c, fmt.Errorf("%w: the chat reference cannot be changed", domain.ErrConflict)
		}
		ref = existing.Ref
	}
	c.Ref = ref
	if c.Keywords, err = NormalizeKeywords(c.Keywords); err != nil {
		return c, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
	}
	c.Note = strings.TrimSpace(c.Note)
	c.RulesURL = strings.TrimSpace(c.RulesURL)
	c.Title = strings.TrimSpace(c.Title)
	switch {
	case len([]rune(c.Note)) > maxChatNote:
		return c, fmt.Errorf("%w: the note is longer than %d characters", domain.ErrInvalid, maxChatNote)
	case c.RulesURL != "" && !validRulesURL(c.RulesURL):
		return c, fmt.Errorf("%w: enter an HTTPS link to the rules", domain.ErrInvalid)
	case c.CooldownHours < 0 || c.CooldownHours > 8760:
		return c, fmt.Errorf("%w: the pause between adverts must be 0-8760 hours", domain.ErrInvalid)
	case c.ModeratorID < 0:
		return c, fmt.Errorf("%w: moderator must be a numeric Telegram user ID", domain.ErrInvalid)
	}
	if c.ID == 0 {
		all, err := s.store.BroadcastChats(ctx)
		if err != nil {
			return c, err
		}
		if len(all) >= maxBroadcastChats {
			return c, fmt.Errorf("%w: at most %d chats", domain.ErrInvalid, maxBroadcastChats)
		}
	}
	return s.store.SaveBroadcastChat(ctx, c)
}

func (s *Service) DeleteBroadcastChat(ctx context.Context, id int64) error {
	return s.store.DeleteBroadcastChat(ctx, id)
}

// ImportResult is the outcome of a pasted list of chats.
type ImportResult struct {
	Created int      `json:"created"`
	Skipped int      `json:"skipped"` // already in the list
	Errors  []string `json:"errors"`
}

// ImportBroadcastChats adds chats from a pasted list, one per line: "@chat", or "@chat | word1, word2" to
// give the chat its keywords. Keywords from the form apply to lines that have none of their own.
func (s *Service) ImportBroadcastChats(ctx context.Context, text string, keywords []string, cooldownHours int, scope ...domain.BroadcastChat) (ImportResult, error) {
	res := ImportResult{Errors: []string{}}
	base, err := NormalizeKeywords(keywords)
	if err != nil {
		return res, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
	}
	existing, err := s.store.BroadcastChats(ctx)
	if err != nil {
		return res, err
	}
	have := map[string]bool{}
	for _, c := range existing {
		ref, err := NormalizeChatRef(c.Ref)
		if err == nil {
			have[broadcastRefKey(ref)] = true
		}
	}
	lines := strings.Split(text, "\n")
	if len(lines) > maxBroadcastChats {
		return res, fmt.Errorf("%w: at most %d lines at once", domain.ErrInvalid, maxBroadcastChats)
	}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		refPart, kwPart, hasKw := strings.Cut(line, "|")
		ref, err := NormalizeChatRef(refPart)
		if err != nil {
			res.Errors = append(res.Errors, line+": "+err.Error())
			continue
		}
		if have[broadcastRefKey(ref)] {
			res.Skipped++
			continue
		}
		kws := base
		if hasKw {
			if kws, err = NormalizeKeywords(strings.Split(kwPart, ",")); err != nil {
				res.Errors = append(res.Errors, line+": "+err.Error())
				continue
			}
		}
		c := domain.BroadcastChat{Ref: ref, Keywords: kws, Enabled: true, CooldownHours: cooldownHours,
			ModeratorID: domain.DefaultBroadcastModeratorID}
		if len(scope) > 0 {
			c.ChannelIDs, c.AllChannels = scope[0].ChannelIDs, scope[0].AllChannels
		}
		if _, err = s.SaveBroadcastChat(ctx, c); err != nil {
			if errors.Is(err, domain.ErrInvalid) || errors.Is(err, domain.ErrConflict) {
				res.Errors = append(res.Errors, line+": "+trimKindText(err))
				continue
			}
			return res, err
		}
		have[broadcastRefKey(ref)] = true
		res.Created++
	}
	return res, nil
}

func trimKindText(err error) string {
	msg := err.Error()
	for _, k := range []error{domain.ErrInvalid, domain.ErrConflict} {
		msg = strings.TrimPrefix(msg, k.Error()+": ")
	}
	return msg
}

// ---- text of one send ----

// ComposeBroadcastText prepares the advert for one chat: the advert's invite link is swapped for the
// link made for this send (so joins are counted per chat), and the chat's keywords the advert does not
// contain yet are appended as a last line, so a moderation bot that requires them lets it stay.
func ComposeBroadcastText(adHTML, adInvite, sendInvite string, keywords []string) string {
	text := adHTML
	if adInvite != "" && sendInvite != "" {
		text = strings.ReplaceAll(text, adInvite, sendInvite)
	}
	plain := strings.ToLower(html.UnescapeString(tagRe.ReplaceAllString(text, " ")))
	var missing []string
	for _, k := range keywords {
		if !strings.Contains(plain, strings.ToLower(k)) {
			missing = append(missing, html.EscapeString(k))
		}
	}
	if len(missing) > 0 {
		text = strings.TrimRight(text, "\n ") + "\n\n" + strings.Join(missing, " ")
	}
	return text
}

// ---- runs ----

// RunInput describes a pass with an explicit recipient list.
type RunInput struct {
	Name        string  `json:"name"`
	ChannelID   int64   `json:"channel_id"`
	AdIDs       []int64 `json:"ad_ids"`
	ChatIDs     []int64 `json:"chat_ids"`
	DelayMin    int     `json:"delay_min"`
	DelayMax    int     `json:"delay_max"`
	Paused      bool    `json:"paused"` // create it paused, start later
	RepeatHours int     `json:"repeat_hours"`
}

func (s *Service) ListBroadcastRuns(ctx context.Context) ([]domain.BroadcastRun, error) {
	return s.store.BroadcastRuns(ctx, 100)
}

// RunDetail is a run with every send.
type RunDetail struct {
	domain.BroadcastRun
	Sends []domain.BroadcastSend `json:"sends"`
}

func (s *Service) GetBroadcastRun(ctx context.Context, id int64) (RunDetail, error) {
	r, err := s.store.BroadcastRun(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	sends, err := s.store.BroadcastSends(ctx, id)
	return RunDetail{BroadcastRun: r, Sends: sends}, err
}

// CreateBroadcastRun plans one send per chat. With several adverts they are dealt out to the chats in turn,
// so each advert gets its own share of chats and the results can be compared.
func (s *Service) CreateBroadcastRun(ctx context.Context, in RunInput) (domain.BroadcastRun, error) {
	if in.RepeatHours < 0 || in.RepeatHours > 720 || (in.RepeatHours > 0 && in.RepeatHours < 3) {
		return domain.BroadcastRun{}, fmt.Errorf("%w: repeat interval must be 3–720 hours", domain.ErrInvalid)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Рекламный проход"
	}
	if len([]rune(name)) > maxAdTitle {
		return domain.BroadcastRun{}, fmt.Errorf("%w: the name is longer than %d characters", domain.ErrInvalid, maxAdTitle)
	}
	if in.DelayMin == 0 && in.DelayMax == 0 {
		in.DelayMin, in.DelayMax = defaultDelayMin, defaultDelayMax
	}
	if in.DelayMin < 5 || in.DelayMax < in.DelayMin || in.DelayMax > 3600 {
		return domain.BroadcastRun{}, fmt.Errorf("%w: the pause between sends must be 5-3600 seconds, max not below min", domain.ErrInvalid)
	}
	if len(in.AdIDs) == 0 {
		return domain.BroadcastRun{}, fmt.Errorf("%w: choose at least one advert", domain.ErrInvalid)
	}
	if in.ChannelID <= 0 || len(in.ChatIDs) == 0 || len(in.ChatIDs) > maxRunSends {
		return domain.BroadcastRun{}, fmt.Errorf("%w: choose a channel and 1-%d chats explicitly", domain.ErrInvalid, maxRunSends)
	}
	seen := map[int64]bool{}
	ads := make([]domain.AdPost, 0, len(in.AdIDs))
	for _, id := range in.AdIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		ad, err := s.store.AdPost(ctx, id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return domain.BroadcastRun{}, fmt.Errorf("%w: advert %d was not found", domain.ErrInvalid, id)
			}
			return domain.BroadcastRun{}, err
		}
		if ad.Status == domain.AdRevoked {
			return domain.BroadcastRun{}, fmt.Errorf("%w: the link of advert «%s» is revoked", domain.ErrInvalid, ad.Title)
		}
		if ad.ChannelID != in.ChannelID {
			return domain.BroadcastRun{}, fmt.Errorf("%w: advert %d belongs to another channel", domain.ErrInvalid, id)
		}
		ads = append(ads, ad)
	}
	all, err := s.store.BroadcastChats(ctx)
	if err != nil {
		return domain.BroadcastRun{}, err
	}
	want := map[int64]bool{}
	for _, id := range in.ChatIDs {
		want[id] = true
	}
	var plan []postgres.SendPlan
	for _, c := range all {
		if !want[c.ID] {
			continue
		}
		if !c.Eligible(in.ChannelID) {
			return domain.BroadcastRun{}, fmt.Errorf("%w: chat %d is disabled or outside the selected channel", domain.ErrConflict, c.ID)
		}
		plan = append(plan, postgres.SendPlan{ChatID: c.ID, AdPostID: ads[len(plan)%len(ads)].ID})
	}
	if len(plan) != len(want) {
		return domain.BroadcastRun{}, fmt.Errorf("%w: a selected chat was removed", domain.ErrConflict)
	}
	status := domain.RunRunning
	if in.Paused {
		status = domain.RunPaused
	}
	id, err := s.store.CreateBroadcastRun(ctx, domain.BroadcastRun{Name: name, ChannelID: &in.ChannelID, Status: status,
		DelayMin: in.DelayMin, DelayMax: in.DelayMax, RepeatHours: in.RepeatHours}, plan)
	if err != nil {
		return domain.BroadcastRun{}, err
	}
	s.log.Info("broadcast run created", "run", id, "chats", len(plan), "ads", len(ads), "status", status)
	return s.store.BroadcastRun(ctx, id)
}

// ControlBroadcastRun pauses, resumes or cancels a run, or queues its failed sends again.
func (s *Service) ControlBroadcastRun(ctx context.Context, id int64, action string) (domain.BroadcastRun, error) {
	r, err := s.store.BroadcastRun(ctx, id)
	if err != nil {
		return r, err
	}
	switch action {
	case "stop-repeat":
		err = s.store.StopBroadcastRepeat(ctx, id)
	case "pause":
		if r.Status != domain.RunRunning {
			return r, fmt.Errorf("%w: the run is not running", domain.ErrConflict)
		}
		err = s.store.SetBroadcastRunStatus(ctx, id, domain.RunPaused)
	case "resume":
		if r.Status != domain.RunPaused {
			return r, fmt.Errorf("%w: the run is not paused", domain.ErrConflict)
		}
		err = s.store.SetBroadcastRunStatus(ctx, id, domain.RunRunning)
	case "cancel":
		if r.Status == domain.RunDone || r.Status == domain.RunCancelled {
			return r, fmt.Errorf("%w: the run is already over", domain.ErrConflict)
		}
		if err = s.store.SetBroadcastRunStatus(ctx, id, domain.RunCancelled); err == nil {
			err = s.store.SkipQueuedSends(ctx, id, "run cancelled")
		}
	case "retry":
		if r.Status == domain.RunCancelled {
			return r, fmt.Errorf("%w: the run was cancelled", domain.ErrConflict)
		}
		var n int64
		if n, err = s.store.RetryBroadcastSends(ctx, id); err == nil && n == 0 {
			return r, fmt.Errorf("%w: there are no failed sends to retry", domain.ErrConflict)
		}
		if err == nil && r.Status == domain.RunDone {
			err = s.store.SetBroadcastRunStatus(ctx, id, domain.RunRunning)
		}
	default:
		return r, fmt.Errorf("%w: unknown action", domain.ErrInvalid)
	}
	if err != nil {
		return r, err
	}
	return s.store.BroadcastRun(ctx, id)
}

// ---- the worker ----

// RunBroadcast sends one advert at a time, with a random pause between sends, and checks afterwards
// whether the adverts survived. It runs until the context ends.
func (s *Service) RunBroadcast(ctx context.Context) {
	if len(s.userbots) == 0 || !s.userbots[0].Configured() {
		return
	}
	if n, err := s.store.RecoverBroadcastSends(ctx); err != nil {
		s.log.Warn("broadcast: interrupted sends not recovered", "err", err)
	} else if n > 0 {
		s.log.Warn("broadcast: sends interrupted by a restart were marked failed", "count", n)
	}
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	cursor := 0
	var nextRepeatCheck time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := s.now()
		if !now.Before(nextRepeatCheck) {
			nextRepeatCheck = now.Add(20 * time.Second)
			if err := s.store.QueueRepeatedBroadcast(ctx, now); err != nil {
				s.log.Warn("broadcast: could not schedule repeated pass", "err", err)
			}
		}
		ready := make(map[int]int64)
		seen := make(map[int64]bool)
		for i, bot := range s.userbots {
			if status := bot.Status(); status.State == userbot.StateReady && status.UserID > 0 && !seen[status.UserID] {
				ready[i], seen[status.UserID] = status.UserID, true
			}
		}
		s.checkStep(ctx)
		for n := 0; n < len(s.userbots); n++ {
			i := (cursor + n) % len(s.userbots)
			if id := ready[i]; id > 0 && s.broadcastStep(ctx, s.userbots[i], id) {
				cursor = (i + 1) % len(s.userbots)
				break
			}
		}
	}
}

// pause picks the wait after a send, inside the run's bounds.
func pause(r domain.BroadcastRun) time.Duration {
	span := r.DelayMax - r.DelayMin
	secs := r.DelayMin
	if span > 0 {
		secs += rand.IntN(span + 1)
	}
	return time.Duration(secs) * time.Second
}

func (s *Service) broadcastStep(ctx context.Context, bot UserBot, userID int64) bool {
	send, run, ok, err := s.store.ClaimBroadcastSend(ctx, s.now(), userID)
	if err != nil {
		s.log.Warn("broadcast: claim failed", "err", err)
		return false
	}
	if !ok {
		return false
	}
	wait, pace := s.processSend(ctx, bot, send, run)
	if pace {
		interval := pause(run)
		next := s.now().Add(interval)
		if err := s.store.DelayUserbot(context.WithoutCancel(ctx), userID, s.now().Add(max(wait, interval))); err != nil {
			s.log.Warn("broadcast: userbot delay not saved", "err", err)
		}
		if err := s.store.SetBroadcastRunNext(context.WithoutCancel(ctx), run.ID, next); err != nil {
			s.log.Warn("broadcast: pause not saved", "run", run.ID, "err", err)
		}
	}
	if done, err := s.store.FinishRunIfDone(context.WithoutCancel(ctx), run.ID); err != nil {
		s.log.Warn("broadcast: run not closed", "run", run.ID, "err", err)
	} else if done {
		s.log.Info("broadcast run finished", "run", run.ID)
	}
	return true
}

// processSend posts one advert. pace tells the worker to wait before the next send; wait > 0 is an
// explicit wait (Telegram's flood control), 0 means the run's usual random pause.
func (s *Service) processSend(ctx context.Context, bot UserBot, send domain.BroadcastSend, run domain.BroadcastRun) (wait time.Duration, pace bool) {
	bg := context.WithoutCancel(ctx)
	log := s.log.With("run", run.ID, "send", send.ID, "chat", send.ChatRef)
	end := func(status, msg string) {
		if err := s.store.MarkSendEnded(bg, send.ID, status, msg); err != nil {
			log.Warn("broadcast: result not saved", "err", err)
		}
	}
	reject := func(reason string) {
		if err := s.store.BlacklistRejectedSend(bg, send.ID, reason); err != nil {
			log.Warn("broadcast: blacklist update failed", "err", err)
			end(domain.SendFailed, reason)
		}
	}
	if send.UserbotID == nil || bot.Status().UserID != *send.UserbotID {
		end(domain.SendSkipped, "Назначенный юзербот больше не подключён.")
		return 0, false
	}
	chat, err := s.store.BroadcastChat(bg, send.ChatID)
	if err != nil {
		end(domain.SendFailed, "the chat was removed")
		return 0, false
	}
	if chat.BlacklistedAt != nil {
		end(domain.SendSkipped, "Чат в чёрном списке.")
		return 0, false
	}
	if !chat.Enabled {
		end(domain.SendSkipped, "the chat is disabled")
		return 0, false
	}
	if chat.CooldownHours > 0 {
		if last, err := s.store.LastChatSend(bg, chat.ID); err == nil && !last.IsZero() && s.now().Sub(last) < time.Duration(chat.CooldownHours)*time.Hour {
			end(domain.SendSkipped, fmt.Sprintf("an advert was sent here less than %d h ago", chat.CooldownHours))
			return 0, false
		}
	}
	ad, err := s.store.AdPost(bg, send.AdPostID)
	if err != nil {
		end(domain.SendFailed, "the advert was removed")
		return 0, false
	}
	if ad.Status == domain.AdRevoked {
		end(domain.SendFailed, "the advert's link is revoked")
		return 0, false
	}
	if !chat.Eligible(ad.ChannelID) || (run.ChannelID != nil && *run.ChannelID != ad.ChannelID) {
		end(domain.SendSkipped, "the chat no longer belongs to the advertised channel")
		return 0, false
	}

	fail := func(stage string, err error) (time.Duration, bool) {
		var fe *userbot.FloodError
		if errors.As(err, &fe) {
			// Telegram asks to slow down: try this send again after the wait.
			wait := fe.Wait + 5*time.Second
			log.Warn("broadcast: flood wait", "stage", stage, "wait", wait.String())
			if rerr := s.store.DelayUserbot(bg, *send.UserbotID, s.now().Add(wait)); rerr != nil {
				end(domain.SendFailed, "Не удалось сохранить паузу Telegram.")
				return wait, true
			}
			if rerr := s.store.RequeueSend(bg, send.ID, "Telegram flood wait, retrying"); rerr != nil {
				log.Warn("broadcast: send not requeued", "err", rerr)
			}
			return wait, true
		}
		msg := stage + ": " + err.Error()
		log.Warn("broadcast: send failed", "stage", stage, "err", err)
		end(domain.SendFailed, msg)
		_ = s.store.SetChatError(bg, chat.ID, msg)
		return 0, true
	}

	// 1. Get into the chat. Watch only an opted-in, configured moderator.
	var watch *userbot.SubscriptionWatch
	if chat.ModeratorID > 0 && send.SubscriptionChannelID == nil {
		watch = bot.WatchSubscription(chat.ModeratorID)
		if watch != nil {
			defer watch.Close()
		}
	}
	joinStarted := s.now()
	info, err := bot.Join(ctx, chat.Ref)
	if err != nil {
		return fail("join", err)
	}
	if bot.Status().UserID != *send.UserbotID {
		end(domain.SendSkipped, "Назначенный юзербот изменился до отправки.")
		return 0, false
	}
	if err = s.store.MarkChatJoined(bg, chat.ID, info.Title, info.GroupChannelID()); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return fail("join", errors.New("Telegram group is different or is already in the catalog"))
		}
		log.Warn("broadcast: could not verify chat identity", "err", err)
		return fail("join", errors.New("could not verify the chat identity"))
	}
	manualGate := func(reason string) {
		if err := s.store.SetSubscriptionState(bg, send.ID, "manual", reason); err != nil {
			log.Warn("subscription result not saved", "err", err)
		}
		log.Info("subscription needs review", "reason", reason)
	}
	subscribe := func(g *userbot.SubscriptionGate) error {
		if err := s.checkBroadcastBeforeSend(ctx, send.ID); err != nil {
			return err
		}
		ok, err := s.store.ReserveSubscription(ctx, send.ID, g.AccountID, g.ChannelID, chat.ModeratorID, g.Joined)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("subscription limit reached or send no longer allowed")
		}
		if err = g.Subscribe(ctx); err != nil {
			return err
		}
		return s.store.SetSubscriptionState(bg, send.ID, "subscribed", "")
	}
	var flood *userbot.FloodError
	earlySubscription := false
	if watch != nil {
		gate, err := watch.Find(ctx, info, 0, joinStarted, 2*time.Second)
		if errors.As(err, &flood) {
			return fail("moderator lookup", err)
		}
		if err != nil {
			manualGate("Не удалось проверить уведомление модератора или ссылку на канал.")
			end(domain.SendFailed, "subscription requirement needs manual review")
			return 0, true
		}
		if gate != nil {
			if err = subscribe(gate); err != nil {
				manualGate("Telegram не подтвердил подписку или достигнут лимит подписок.")
				end(domain.SendFailed, "mandatory subscription was not confirmed")
				if errors.As(err, &flood) {
					return flood.Wait + 5*time.Second, true
				}
				return 0, true
			}
			earlySubscription = true
		}
	}

	// 2. an invite link of its own for this chat, so the joins from it are counted per chat
	ch, err := s.store.Channel(bg, ad.ChannelID)
	if err != nil {
		return fail("channel", err)
	}
	token, err := s.channelToken(ch)
	if err != nil {
		return fail("channel", err)
	}
	link, err := s.tg.CreateInviteLink(ctx, token, ch.ChatID, fmt.Sprintf("#%d %s", run.ID, firstNonEmpty(info.Title, chat.Ref)))
	if err != nil {
		return fail("invite link", inviteError(err))
	}
	if err = s.store.SetSendLink(bg, send.ID, link.InviteLink); err != nil {
		return fail("invite link", err)
	}
	revoke := func() {
		if rerr := s.tg.RevokeInviteLink(bg, token, ch.ChatID, link.InviteLink); rerr != nil {
			log.Warn("broadcast: unused invite link not revoked", "err", rerr)
		}
	}

	// 3. the text with the chat's keywords, and the picture when the caption fits
	text := ComposeBroadcastText(ad.HTML, ad.InviteLink, link.InviteLink, chat.Keywords)
	var img *userbot.Image
	if ad.ImageID != nil && plainLength(text) <= captionLimit {
		data, ierr := s.store.AdImage(bg, *ad.ImageID)
		if ierr != nil {
			revoke()
			return fail("picture", ierr)
		}
		img = &userbot.Image{Name: "ad" + imageExt(data.ContentType), Data: data.Data}
	}
	if n := plainLength(text); n > telegramLimit {
		revoke()
		return fail("text", fmt.Errorf("the text has %d characters, a message allows %d", n, telegramLimit))
	}

	// 4. Post to the same resolved peer. Unknown results retain their link and are never replayed.
	if err = s.checkBroadcastBeforeSend(ctx, send.ID); err != nil {
		revoke()
		end(domain.SendSkipped, err.Error())
		return 0, false
	}
	uncertain := func() {
		if err := s.store.MarkBroadcastUncertain(bg, send.ID, "Telegram send result is unknown; check the chat before posting again"); err != nil {
			log.Error("could not save uncertain broadcast result", "err", err)
		}
	}
	sendStarted := s.now()
	msgID, err := bot.SendJoined(ctx, info, text, img)
	definite := userbot.IsDefiniteWriteRejection(err)
	if errors.As(err, &flood) {
		revoke()
		return fail("send", err)
	}
	if (err != nil && !definite) || err == nil && msgID <= 0 {
		uncertain()
		return 0, true
	}
	if watch != nil && msgID > 0 {
		if err := s.store.RecordFirstBroadcastReceipt(bg, send.ID, msgID); err != nil {
			uncertain()
			return 0, true
		}
	}
	if watch != nil {
		gate, gateErr := watch.Find(ctx, info, msgID, sendStarted, 7*time.Second)
		if errors.As(gateErr, &flood) {
			manualGate("Telegram отложил проверку уведомления модератора.")
			if definite {
				end(domain.SendFailed, "mandatory subscription was not confirmed")
				return flood.Wait + 5*time.Second, true
			}
			wait = flood.Wait + 5*time.Second
		} else if gateErr != nil {
			manualGate("Условие подписки или удаление исходного сообщения не подтверждено.")
		} else if gate != nil {
			if earlySubscription || gate.Joined {
				manualGate("Модератор по-прежнему ограничивает публикацию после подписки.")
				if definite {
					reject("Telegram запретил отправку в этот чат даже после подписки.")
				} else {
					end(domain.SendFailed, "subscription requirement still blocks the send")
				}
				return 0, true
			}
			if err := subscribe(gate); err != nil {
				manualGate("Telegram не подтвердил подписку или достигнут лимит подписок.")
				end(domain.SendFailed, "mandatory subscription was not confirmed")
				if errors.As(err, &flood) {
					return flood.Wait + 5*time.Second, true
				}
				return 0, true
			}
			if err := s.checkBroadcastBeforeSend(ctx, send.ID); err != nil {
				end(domain.SendSkipped, err.Error())
				return 0, false
			}
			ok, err := s.store.ReserveSubscriptionRetry(ctx, send.ID, chat.ModeratorID)
			if err != nil || !ok {
				manualGate("Проход или чат изменился, либо право на повтор уже использовано.")
				end(domain.SendSkipped, "subscription retry is no longer allowed")
				return 0, false
			}
			// Use a fresh Telegram random ID for this intentional resend, keeping the attribution link.
			msgID, err = bot.SendJoined(ctx, info, text, img)
			if err != nil || msgID <= 0 {
				manualGate("Повторная отправка не подтверждена.")
				if userbot.IsDefiniteWriteRejection(err) {
					reject("Telegram запретил отправку в этот чат после повторной попытки.")
				} else if errors.As(err, &flood) {
					end(domain.SendFailed, "Telegram refused the single retry")
					return flood.Wait + 5*time.Second, true
				} else {
					uncertain()
				}
				return 0, true
			}
			definite = false
		}
	}
	if definite {
		revoke()
		reject("Telegram запретил отправку сообщения в этот чат.")
		return 0, true
	}
	if err = s.store.MarkSendSent(bg, send.ID, int64(msgID), link.InviteLink); err != nil {
		log.Error("broadcast: sent but not saved", "message", msgID, "err", err)
	}
	_ = s.store.SetChatError(bg, chat.ID, "")
	log.Info("broadcast: sent", "message", msgID, "ad", ad.ID)
	return wait, true
}

func (s *Service) checkBroadcastBeforeSend(ctx context.Context, id int64) error {
	ok, err := s.store.CanSendBroadcast(ctx, id)
	if err != nil {
		return errors.New("could not revalidate the recipient")
	}
	if !ok {
		return errors.New("the run is stopped or the chat is no longer eligible")
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// checkStep looks for adverts that were deleted after posting; a few per pass, so it never competes
// with sending for Telegram's rate limits.
func (s *Service) checkStep(ctx context.Context) {
	bots := make(map[int64]UserBot)
	var ids []int64
	var legacyID int64
	for slot, bot := range s.userbots {
		status := bot.Status()
		if status.State != userbot.StateReady || status.UserID <= 0 || bots[status.UserID] != nil {
			continue
		}
		if delayed, err := s.store.UserbotDelayed(ctx, status.UserID, s.now()); err != nil || delayed {
			continue
		}
		bots[status.UserID] = bot
		ids = append(ids, status.UserID)
		if slot == 0 {
			legacyID = status.UserID
		}
	}
	if len(ids) == 0 {
		return
	}
	due, err := s.store.SendsToCheck(ctx, checkFirst, checkSecond, 3, ids, legacyID > 0)
	if err != nil {
		s.log.Warn("broadcast: checks unavailable", "err", err)
		return
	}
	bg := context.WithoutCancel(ctx)
	for _, x := range due {
		if x.MessageID == nil {
			continue
		}
		id := legacyID
		if x.UserbotID != nil {
			id = *x.UserbotID
		}
		bot := bots[id]
		if bot == nil || bot.Status().UserID != id {
			continue
		}
		alive, err := bot.Exists(ctx, x.ChatRef, int(*x.MessageID))
		var fe *userbot.FloodError
		switch {
		case errors.As(err, &fe):
			_ = s.store.DelayUserbot(bg, id, s.now().Add(fe.Wait+5*time.Second))
			delete(bots, id)
		case err != nil:
			s.log.Warn("broadcast: check failed", "send", x.ID, "chat", x.ChatRef, "err", err)
			_ = s.store.SkipSendCheck(bg, x.ID)
		default:
			if !alive {
				s.log.Info("broadcast: advert was deleted", "send", x.ID, "chat", x.ChatRef)
			}
			_ = s.store.SaveSendCheck(bg, x.ID, alive)
		}
	}
}
