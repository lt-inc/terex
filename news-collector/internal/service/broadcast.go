package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"math/rand/v2"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/metrics"
	"terex/news-collector/internal/repository/postgres"
	"terex/news-collector/internal/repository/telegram"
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
	JoinApproved(ctx context.Context, ref string) (bool, error)
	SendJoined(ctx context.Context, chat userbot.Chat, text string, img *userbot.Image) (int, error)
	WatchSubscription(moderator int64) *userbot.SubscriptionWatch
	Exists(ctx context.Context, ref string, id int) (bool, error)
}

const (
	maxBroadcastChats = 2000
	maxKeywords       = 20
	maxKeywordLen     = 64
	maxChatNote       = 500
	maxRunSends       = 2000

	checkFirst        = 90 * time.Second // when moderation bots have usually acted
	checkSecond       = time.Hour        // and when human moderators have
	joinCheckInterval = 10 * time.Minute
	joinWaitLimit     = 24 * time.Hour

	defaultDelayMin = 45
	defaultDelayMax = 120
)

// ---- userbot account ----

func (s *Service) UserbotStatus(slot int) userbot.Status {
	pool := s.userbots.snapshot()
	status := userbot.Status{State: userbot.StateDisabled}
	if slot >= 1 && slot <= len(pool) {
		status = pool[slot-1].Status()
	}
	status.Slots = len(pool)
	ready := map[int64]bool{}
	for _, bot := range pool {
		if b := bot.Status(); !b.Paused && b.State == userbot.StateReady && b.UserID > 0 {
			ready[b.UserID] = true
		}
	}
	status.ReadyCount = len(ready)
	return status
}

func (s *Service) botForSlot(slot int) (UserBot, error) {
	pool := s.userbots.snapshot()
	if slot < 1 || slot > len(pool) || !pool[slot-1].Configured() {
		return nil, fmt.Errorf("%w: the userbot is not configured (USERBOT_API_ID and USERBOT_API_HASH)", domain.ErrInvalid)
	}
	return pool[slot-1], nil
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
	entry, err := s.userbots.lockSlot(slot)
	if err != nil {
		return err
	}
	defer entry.mu.Unlock()
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	phone = strings.TrimSpace(phone)
	if !phoneRe.MatchString(phone) || !importPhone.MatchString(nonDigit.ReplaceAllString(phone, "")) {
		return fmt.Errorf("%w: enter the phone in the international format, e.g. +79991234567", domain.ErrInvalid)
	}
	for i, other := range s.userbots.snapshot() {
		if st := other.Status(); i != slot-1 && st.State != userbot.StateNeedLogin && nonDigit.ReplaceAllString(st.Phone, "") == nonDigit.ReplaceAllString(phone, "") {
			return fmt.Errorf("%w: номер уже используется в аккаунте №%d", domain.ErrConflict, i+1)
		}
	}
	return userbotError(b.StartLogin(ctx, "+"+nonDigit.ReplaceAllString(phone, "")))
}

func (s *Service) UserbotSubmitCode(ctx context.Context, slot int, code string) error {
	entry, err := s.userbots.lockSlot(slot)
	if err != nil {
		return err
	}
	defer entry.mu.Unlock()
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	return userbotError(b.SubmitCode(ctx, code))
}

func (s *Service) UserbotSubmitPassword(ctx context.Context, slot int, password string) error {
	entry, err := s.userbots.lockSlot(slot)
	if err != nil {
		return err
	}
	defer entry.mu.Unlock()
	b, err := s.botForSlot(slot)
	if err != nil {
		return err
	}
	return userbotError(b.SubmitPassword(ctx, password))
}

func (s *Service) UserbotLogout(ctx context.Context, slot int) error {
	entry, err := s.userbots.lockSlot(slot)
	if err != nil {
		return err
	}
	defer entry.mu.Unlock()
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
	Name            string  `json:"name"`
	ChannelID       int64   `json:"channel_id"`
	AdIDs           []int64 `json:"ad_ids"`
	ChatIDs         []int64 `json:"chat_ids"`
	DelayMin        int     `json:"delay_min"`
	DelayMax        int     `json:"delay_max"`
	Paused          bool    `json:"paused"` // create it paused, start later
	RepeatHours     int     `json:"repeat_hours"`
	IncludeNewChats bool    `json:"include_new_chats"`
}

func (s *Service) ListBroadcastRuns(ctx context.Context) ([]domain.BroadcastRun, error) {
	return s.store.BroadcastRuns(ctx, 100)
}

// RunDetail is a run with every send.
type RunDetail struct {
	domain.BroadcastRun
	Sends      []domain.BroadcastSend `json:"sends"`
	Accounts   []BroadcastAccountLoad `json:"accounts"`
	ETASeconds *int                   `json:"eta_seconds,omitempty"`
}

func (s *Service) GetBroadcastRun(ctx context.Context, id int64) (RunDetail, error) {
	r, err := s.store.BroadcastRun(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	sends, err := s.store.BroadcastSends(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	accounts, err := s.broadcastAccountLoad(ctx, sends)
	if err != nil {
		return RunDetail{}, err
	}
	return RunDetail{BroadcastRun: r, Sends: sends, Accounts: accounts,
		ETASeconds: estimateBroadcastETA(s.now(), r, sends, accounts)}, nil
}

// CreateBroadcastRun plans one send per chat. With several adverts they are dealt out to the chats in turn,
// so each advert gets its own share of chats and the results can be compared.
func (s *Service) CreateBroadcastRun(ctx context.Context, in RunInput) (domain.BroadcastRun, error) {
	if in.RepeatHours < 0 || in.RepeatHours > 720 || (in.RepeatHours > 0 && in.RepeatHours < 3) {
		return domain.BroadcastRun{}, fmt.Errorf("%w: repeat interval must be 3–720 hours", domain.ErrInvalid)
	}
	if in.IncludeNewChats && in.RepeatHours == 0 {
		return domain.BroadcastRun{}, fmt.Errorf("%w: автопополнение требует автоповтора", domain.ErrInvalid)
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
		DelayMin: in.DelayMin, DelayMax: in.DelayMax, RepeatHours: in.RepeatHours, IncludeNewChats: in.IncludeNewChats}, plan)
	if err != nil {
		return domain.BroadcastRun{}, err
	}
	s.log.Info("broadcast run created", "run", id, "chats", len(plan), "ads", len(ads), "status", status)
	return s.store.BroadcastRun(ctx, id)
}

func (s *Service) PauseAllBroadcastRuns(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n, err := s.store.PauseAllBroadcastRuns(ctx)
	if err == nil {
		s.log.Info("broadcast runs paused and schedules disabled", "affected", n)
	}
	return n, err
}

// ControlBroadcastRun pauses, resumes or cancels a run, or queues its failed sends again.
func (s *Service) ControlBroadcastRun(ctx context.Context, id int64, action string) (domain.BroadcastRun, error) {
	r, err := s.store.BroadcastRun(ctx, id)
	if err != nil {
		return r, err
	}
	if r.CampaignChannelID != nil {
		return r, fmt.Errorf("%w: manage this placement in the campaign", domain.ErrConflict)
	}
	switch action {
	case "stop-repeat":
		err = s.store.StopBroadcastRepeat(ctx, id)
	case "include-new-chats", "fixed-recipients":
		err = s.store.SetBroadcastAutoAdd(ctx, id, action == "include-new-chats")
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

type broadcastWorkerState struct {
	busy bool
	next time.Time
}

type broadcastWorkerResult struct {
	userID int64
	next   time.Time
}

// RunBroadcast gives each ready Telegram account one concurrent worker at a time.
func (s *Service) RunBroadcast(ctx context.Context) {
	if pool := s.userbots.snapshot(); len(pool) == 0 || !pool[0].Configured() {
		return
	}
	if n, err := s.store.RecoverBroadcastSends(ctx); err != nil {
		s.log.Warn("broadcast: interrupted sends not recovered", "err", err)
	} else if n > 0 {
		s.log.Warn("broadcast: sends interrupted by a restart were marked failed", "count", n)
	}
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	workers := make(map[int64]broadcastWorkerState)
	results := make(chan broadcastWorkerResult)
	var nextRepeatCheck time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case result := <-results:
			workers[result.userID] = broadcastWorkerState{next: result.next}
			continue
		case <-t.C:
		}

		now := s.now()
		if !now.Before(nextRepeatCheck) {
			nextRepeatCheck = now.Add(20 * time.Second)
			if err := s.store.QueueRepeatedBroadcast(ctx, now); err != nil {
				s.log.Warn("broadcast: could not schedule repeated pass", "err", err)
			}
			if s.campaignDelivery {
				queueCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := s.store.QueueCampaigns(queueCtx, now)
				cancel()
				if err != nil {
					s.log.Warn("broadcast: could not schedule campaign placements", "err", err)
				}
			}
			expired, err := s.store.ExpireBroadcastJoinWaits(ctx, now)
			if err != nil {
				s.log.Warn("broadcast: could not expire join waits", "err", err)
			}
			for _, runID := range expired {
				s.finishBroadcastRun(ctx, runID)
			}
		}
		for slot, bot := range s.userbots.snapshot() {
			st := bot.Status()
			worker := workers[st.UserID]
			if st.Paused || st.State != userbot.StateReady || st.UserID <= 0 || worker.busy || now.Before(worker.next) {
				continue
			}
			entry, err := s.userbots.lockSlot(slot + 1)
			if err != nil {
				continue
			}
			if current := bot.Status(); current.Paused || current.UserID != st.UserID || s.userbots.snapshot()[slot] != bot {
				entry.mu.Unlock()
				continue
			}
			workers[st.UserID] = broadcastWorkerState{busy: true}
			go func(bot UserBot, userID int64, legacy bool) {
				next := s.runBroadcastAccount(ctx, bot, userID, legacy)
				entry.mu.Unlock()
				select {
				case results <- broadcastWorkerResult{userID: userID, next: next}:
				case <-ctx.Done():
				}
			}(bot, st.UserID, slot == 0)
		}
	}
}

func (s *Service) runBroadcastAccount(ctx context.Context, bot UserBot, userID int64, legacy bool) time.Time {
	delayed, err := s.store.UserbotDelayed(ctx, userID, s.now())
	if err != nil || delayed {
		return time.Time{}
	}
	if next := s.checkStep(ctx, bot, userID, legacy); !next.IsZero() {
		return next
	}
	if st := bot.Status(); st.State != userbot.StateReady || st.UserID != userID || ctx.Err() != nil {
		return time.Time{}
	}
	if next := s.checkBroadcastJoin(ctx, bot, userID); !next.IsZero() {
		return next
	}
	return s.broadcastStep(ctx, bot, userID)
}

func (s *Service) checkBroadcastJoin(ctx context.Context, bot UserBot, userID int64) time.Time {
	now := s.now()
	chatID, ref, err := s.store.TakeBroadcastJoinCheck(ctx, userID, now, now.Add(joinCheckInterval))
	if err != nil {
		s.log.Warn("broadcast: could not load join check", "err", err)
	}
	if chatID == 0 {
		return time.Time{}
	}
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	approved, err := bot.JoinApproved(checkCtx, ref)
	var flood *userbot.FloodError
	if errors.As(err, &flood) {
		next := s.now().Add(flood.Wait + 5*time.Second)
		if err := s.store.DelayUserbot(ctx, userID, next, "telegram"); err != nil {
			s.log.Warn("broadcast: join check pause not saved", "err", err)
		}
		return next
	}
	if err != nil {
		s.log.Warn("broadcast: join check failed", "chat_id", chatID, "userbot_id", userID, "err", err)
		return time.Time{}
	}
	if approved && bot.Status().UserID == userID {
		if err := s.store.ConfirmBroadcastJoin(ctx, chatID, userID, s.now()); err != nil {
			s.log.Warn("broadcast: join approval not saved", "chat_id", chatID, "userbot_id", userID, "err", err)
		} else {
			s.log.Info("broadcast: join confirmed", "chat_id", chatID, "userbot_id", userID)
		}
	}
	return time.Time{}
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

func (s *Service) broadcastStep(ctx context.Context, bot UserBot, userID int64) time.Time {
	send, run, ok, err := s.store.ClaimBroadcastSend(ctx, s.now(), userID)
	if err != nil {
		s.log.Warn("broadcast: claim failed", "err", err)
		return time.Time{}
	}
	if !ok {
		return time.Time{}
	}
	wait, pace := s.processSend(ctx, bot, send, run)
	bg := context.WithoutCancel(ctx)
	var next time.Time
	if pace {
		next = s.now().Add(max(wait, pause(run)))
		reason := "pace"
		if wait > 0 {
			reason = ""
		}
		if err := s.store.DelayUserbot(bg, userID, next, reason); err != nil {
			s.log.Warn("broadcast: userbot delay not saved", "err", err)
		}
	}
	s.finishBroadcastRun(bg, run.ID)
	return next
}

func (s *Service) finishBroadcastRun(ctx context.Context, runID int64) {
	if done, err := s.store.FinishRunIfDone(ctx, runID); err != nil {
		s.log.Warn("broadcast: run not closed", "run", runID, "err", err)
	} else if done {
		s.log.Info("broadcast run finished", "run", runID)
	}
}

// processSend posts one advert. pace tells the worker to wait before the next send; wait > 0 is an
// explicit wait (Telegram's flood control), 0 means the run's usual random pause.
func (s *Service) processSend(ctx context.Context, bot UserBot, send domain.BroadcastSend, run domain.BroadcastRun) (wait time.Duration, pace bool) {
	bg := context.WithoutCancel(ctx)
	log := s.log.With("run", run.ID, "send", send.ID, "chat_id", send.ChatID, "userbot_id", send.UserbotID)
	event := func(outcome string) { metrics.BroadcastEvents.WithLabelValues(outcome).Inc() }
	end := func(status, msg string) {
		event(status)
		if err := s.store.MarkSendEnded(bg, send.ID, status, msg); err != nil {
			log.Warn("broadcast: result not saved", "err", err)
		}
	}
	denyMembership := func() {
		event("membership_denied")
		log.Warn("broadcast: account cannot post in this chat", "code", "USER_BANNED_IN_CHANNEL")
		if err := s.store.MarkMembershipDenied(bg, send.ID); err != nil {
			log.Error("broadcast: membership decision not saved", "err", err)
		}
	}
	reject := func(reason string) {
		event("chat_rejected")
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
	// Do not retry this membership or reassign a refused send to a different account.
	denied, err := s.store.MembershipDenied(ctx, send.ChatID, *send.UserbotID)
	if err != nil {
		end(domain.SendFailed, "Не удалось проверить доступ к чату.")
		return 0, false
	}
	if denied {
		end(domain.SendSkipped, "Ранее Telegram запретил этому аккаунту писать в чат.")
		return 0, false
	}
	if chat.CooldownHours > 0 {
		if last := chat.LastSentAt; last != nil && s.now().Sub(*last) < time.Duration(chat.CooldownHours)*time.Hour {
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
	campaign := run.CampaignChannelID != nil
	if (!campaign && !chat.Eligible(ad.ChannelID)) || (run.ChannelID != nil && *run.ChannelID != ad.ChannelID) {
		end(domain.SendSkipped, "the chat no longer belongs to the advertised channel")
		return 0, false
	}

	if campaign {
		if !s.campaignDelivery {
			end(domain.SendSkipped, "Отправки кампании выключены.")
			return 0, false
		}
		if err := s.checkBroadcastBeforeSend(ctx, send.ID); err != nil {
			end(domain.SendSkipped, err.Error())
			return 0, false
		}
	}

	requeue := func(stage, reason string, wait time.Duration) (time.Duration, bool) {
		event("provider_wait")
		log.Warn("broadcast: flood wait", "stage", stage, "wait", wait.String())
		if err := s.store.DelayUserbot(bg, *send.UserbotID, s.now().Add(wait), reason); err != nil {
			end(domain.SendFailed, "Не удалось сохранить паузу Telegram.")
			return wait, true
		}
		if err := s.store.RequeueSend(bg, send.ID, "Telegram flood wait, retrying"); err != nil {
			log.Warn("broadcast: send not requeued", "err", err)
		}
		return wait, true
	}
	fail := func(stage string, err error) (time.Duration, bool) {
		var fe *userbot.FloodError
		if errors.As(err, &fe) {
			return requeue(stage, "telegram", fe.Wait+5*time.Second)
		}
		msg := stage + ": " + err.Error()
		log.Warn("broadcast: send failed", "stage", stage, "err", err)
		end(domain.SendFailed, msg)
		_ = s.store.SetChatError(bg, chat.ID, msg)
		return 0, true
	}

	waitForJoin := func() (time.Duration, bool) {
		now := s.now()
		if err := s.store.WaitForBroadcastJoin(bg, send.ID, now.Add(joinWaitLimit), now.Add(joinCheckInterval)); err != nil {
			return fail("save join request", err)
		}
		event("awaiting_join")
		log.Info("broadcast: awaiting join approval")
		return 0, true
	}
	pending, err := s.store.BroadcastJoinPending(ctx, chat.ID, *send.UserbotID)
	if err != nil {
		return fail("load join request", err)
	}
	if pending {
		return waitForJoin()
	}

	// 1. Get into the chat. Watch only an opted-in, configured moderator.
	var watch *userbot.SubscriptionWatch
	if !campaign && chat.ModeratorID > 0 && send.SubscriptionChannelID == nil {
		watch = bot.WatchSubscription(chat.ModeratorID)
		if watch != nil {
			defer watch.Close()
		}
	}
	joinStarted := s.now()
	var info userbot.Chat
	if campaign {
		type campaignJoiner interface {
			JoinCampaignGroup(context.Context, string, int64, int) (userbot.Chat, error)
		}
		joiner, ok := bot.(campaignJoiner)
		if !ok || chat.TelegramID == nil {
			end(domain.SendSkipped, "Не удалось подтвердить Telegram ID площадки.")
			return 0, false
		}
		topic, lookupErr := s.store.CampaignTopic(ctx, send.ID)
		if lookupErr != nil {
			return fail("campaign topic", lookupErr)
		}
		info, err = joiner.JoinCampaignGroup(ctx, chat.Ref, *chat.TelegramID, topic)
	} else {
		info, err = bot.Join(ctx, chat.Ref)
	}
	if userbot.IsMembershipDenied(err) {
		denyMembership()
		return 0, true
	}
	if userbot.IsJoinRequestSent(err) {
		if campaign {
			end(domain.SendFailed, "Площадка запросила одобрение вступления.")
			return 0, true
		}
		return waitForJoin()
	}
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
		log.Info("broadcast moderator needs review", "moderator_id", chat.ModeratorID, "reason", reason)
	}
	subscribe := func(ctx context.Context, g *userbot.SubscriptionGate) error {
		if err := s.checkBroadcastBeforeSend(ctx, send.ID); err != nil {
			return err
		}
		log.Info("broadcast moderator gate verified", "moderator_id", chat.ModeratorID, "channel_id_known", g.ChannelID > 0)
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
		// Record the result even if the verification window expired after Telegram
		// accepted the subscription. The repeat send still uses the original deadline.
		ok, err = s.store.ConfirmSubscription(bg, send.ID, g.AccountID, g.ChannelID)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("subscription reservation changed")
		}
		log.Info("broadcast moderator subscription confirmed", "moderator_id", chat.ModeratorID, "channel_id", g.ChannelID)
		return nil
	}
	var flood *userbot.FloodError
	earlySubscription := false
	if watch != nil {
		if err := s.store.MarkModeratorChecked(bg, send.ID); err != nil {
			log.Warn("broadcast moderator check not recorded", "err", err)
		}
		log.Info("broadcast moderator check started", "moderator_id", chat.ModeratorID)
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
			gateCtx, cancel := context.WithDeadline(ctx, gate.Deadline)
			err = subscribe(gateCtx, gate)
			cancel()
			if err != nil {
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
	link, wait, err := s.createBroadcastInvite(ctx, token, ch.ChatID, fmt.Sprintf("#%d %s", run.ID, firstNonEmpty(info.Title, chat.Ref)))
	if wait > 0 {
		return requeue("invite link", "bot_api", wait)
	}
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
		event("uncertain")
		if err := s.store.MarkBroadcastUncertain(bg, send.ID, "Telegram send result is unknown; check the chat before posting again"); err != nil {
			log.Error("could not save uncertain broadcast result", "err", err)
		}
	}
	sendStarted := s.now()
	msgID, err := bot.SendJoined(ctx, info, text, img)
	if userbot.IsMembershipDenied(err) {
		revoke()
		denyMembership()
		return 0, true
	}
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
					reject(fmt.Sprintf("Telegram запретил отправку в этот чат даже после подписки: %v", err))
				} else {
					end(domain.SendFailed, "subscription requirement still blocks the send")
				}
				return 0, true
			}
			gateCtx, cancel := context.WithDeadline(ctx, gate.Deadline)
			defer cancel()
			if err := subscribe(gateCtx, gate); err != nil {
				manualGate("Telegram не подтвердил подписку или достигнут лимит подписок.")
				end(domain.SendFailed, "mandatory subscription was not confirmed")
				if errors.As(err, &flood) {
					return flood.Wait + 5*time.Second, true
				}
				return 0, true
			}
			if err := s.checkBroadcastBeforeSend(gateCtx, send.ID); err != nil {
				end(domain.SendSkipped, err.Error())
				return 0, false
			}
			ok, err := s.store.ReserveSubscriptionRetry(gateCtx, send.ID, chat.ModeratorID)
			if err != nil || !ok {
				manualGate("Проход или чат изменился, либо право на повтор уже использовано.")
				end(domain.SendSkipped, "subscription retry is no longer allowed")
				return 0, false
			}
			log.Info("broadcast moderator retry started", "moderator_id", chat.ModeratorID)
			// Use a fresh Telegram random ID for this intentional resend, keeping the attribution link.
			msgID, err = bot.SendJoined(gateCtx, info, text, img)
			if err != nil || msgID <= 0 {
				manualGate("Повторная отправка не подтверждена.")
				if userbot.IsMembershipDenied(err) {
					denyMembership()
				} else if userbot.IsDefiniteWriteRejection(err) {
					reject(fmt.Sprintf("Telegram запретил отправку в этот чат после повторной попытки: %v", err))
				} else if errors.As(err, &flood) {
					end(domain.SendFailed, "Telegram refused the single retry")
					return flood.Wait + 5*time.Second, true
				} else {
					uncertain()
				}
				return 0, true
			}
			log.Info("broadcast moderator retry accepted", "moderator_id", chat.ModeratorID, "message_id", msgID)
			definite = false
		}
	}
	if definite {
		revoke()
		reject(fmt.Sprintf("Telegram запретил отправку сообщения в этот чат: %v", err))
		return 0, true
	}
	if err = s.store.MarkSendSent(bg, send.ID, int64(msgID), link.InviteLink); err != nil {
		log.Error("broadcast: sent but not saved", "message", msgID, "err", err)
		uncertain()
		return wait, true
	}
	_ = s.store.SetChatError(bg, chat.ID, "")
	event("sent")
	log.Info("broadcast: sent", "message", msgID, "ad", ad.ID)
	return wait, true
}

type broadcastInviteGate struct {
	mu    sync.Mutex
	until time.Time
}

// Userbots share the publishing bot for invite links. Serialize this short Bot API call per token
// and respect a provider wait across all userbots that use the token.
func (s *Service) createBroadcastInvite(ctx context.Context, token, chatID, name string) (telegram.InviteLink, time.Duration, error) {
	key := sha256.Sum256([]byte(token))
	value, _ := s.broadcastInvites.LoadOrStore(key, new(broadcastInviteGate))
	gate := value.(*broadcastInviteGate)
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return telegram.InviteLink{}, 0, err
	}
	if wait := gate.until.Sub(s.now()); wait > 0 {
		return telegram.InviteLink{}, wait, nil
	}
	link, err := s.tg.CreateInviteLink(ctx, token, chatID, name)
	var tgErr *telegram.Error
	if errors.As(err, &tgErr) && tgErr.RetryAfter > 0 {
		wait := tgErr.RetryAfter + time.Second
		gate.until = s.now().Add(wait)
		return telegram.InviteLink{}, wait, nil
	}
	return link, 0, err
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

// checkStep checks the account's own sent messages on the same worker that posts them.
func (s *Service) checkStep(ctx context.Context, bot UserBot, userID int64, legacy bool) time.Time {
	due, err := s.store.SendsToCheck(ctx, checkFirst, checkSecond, 2, []int64{userID}, legacy)
	if err != nil {
		s.log.Warn("broadcast: checks unavailable", "err", err)
		return time.Time{}
	}
	bg := context.WithoutCancel(ctx)
	for _, x := range due {
		if st := bot.Status(); st.State != userbot.StateReady || st.UserID != userID || ctx.Err() != nil {
			break
		}
		if x.MessageID == nil {
			continue
		}
		alive, err := bot.Exists(ctx, x.ChatRef, int(*x.MessageID))
		var fe *userbot.FloodError
		switch {
		case errors.As(err, &fe):
			next := s.now().Add(fe.Wait + 5*time.Second)
			if err := s.store.DelayUserbot(bg, userID, next, "telegram"); err != nil {
				s.log.Warn("broadcast: userbot delay not saved", "err", err)
			}
			return next
		case err != nil:
			if ctx.Err() != nil {
				return time.Time{}
			}
			s.log.Warn("broadcast: check failed", "send", x.ID, "chat_id", x.ChatID, "err", err)
			_ = s.store.SkipSendCheck(bg, x.ID)
		default:
			if !alive {
				s.log.Info("broadcast: advert was deleted", "send", x.ID, "chat_id", x.ChatID)
			}
			_ = s.store.SaveSendCheck(bg, x.ID, alive)
		}
	}
	return time.Time{}
}
