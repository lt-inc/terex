package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/discovery"
	"terex/news-collector/internal/repository/postgres"
)

const searchPhrases = 6
const minSearchMembers = 100

var searchLanguage = regexp.MustCompile(`^[a-z]{2,3}$`)
var publicChatLink = regexp.MustCompile(`(?i)^(?:@|(?:https?://)?(?:t|telegram)\.me/)?[a-z][a-z0-9_]{3,31}/?$`)

func (s *Service) WithChatSearch(provider discovery.Searcher) *Service {
	s.chatSearch = provider
	return s
}

type SearchSettings struct {
	postgres.SearchProfile
	Provider string `json:"provider"`
}

func (s *Service) ChatSearchSettings(ctx context.Context, id int64) (SearchSettings, error) {
	p, err := s.store.SearchProfile(ctx, id)
	var name string
	if s.chatSearch != nil {
		name = s.chatSearch.Name()
	}
	return SearchSettings{SearchProfile: p, Provider: name}, err
}

func (s *Service) SaveChatSearch(ctx context.Context, p postgres.SearchProfile) (SearchSettings, error) {
	if p.IntervalDays < 1 || p.IntervalDays > 90 || !searchLanguage.MatchString(p.Language) {
		return SearchSettings{}, fmt.Errorf("%w: specify a language and an interval of 1–90 days", domain.ErrInvalid)
	}
	seen := map[string]bool{}
	phrases := []string{}
	for _, phrase := range searchTerms(p.Phrases) {
		if phrase == "" || seen[strings.ToLower(phrase)] {
			continue
		}
		if len([]rune(phrase)) > 64 || len(phrases) == searchPhrases {
			return SearchSettings{}, fmt.Errorf("%w: use at most %d phrases of up to 64 characters", domain.ErrInvalid, searchPhrases)
		}
		seen[strings.ToLower(phrase)] = true
		phrases = append(phrases, phrase)
	}
	if p.Enabled && len(phrases) == 0 {
		return SearchSettings{}, fmt.Errorf("%w: save at least one phrase for scheduled search", domain.ErrInvalid)
	}
	p.Phrases = phrases
	if _, err := s.store.SaveSearchProfile(ctx, p); err != nil {
		return SearchSettings{}, err
	}
	return s.ChatSearchSettings(ctx, p.ChannelID)
}

func (s *Service) QueueChatSearch(ctx context.Context, id int64) (SearchSettings, error) {
	if s.chatSearch == nil {
		return SearchSettings{}, fmt.Errorf("%w: automatic search is not configured", domain.ErrConflict)
	}
	if err := s.store.QueueSearch(ctx, id, s.now()); err != nil {
		return SearchSettings{}, err
	}
	return s.ChatSearchSettings(ctx, id)
}

func (s *Service) RunChatSearch(ctx context.Context) {
	if s.chatSearch == nil {
		return
	}
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.searchStep(ctx)
		}
	}
}

func (s *Service) searchStep(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	provider := s.chatSearch.Name()
	until, err := s.store.SearchCooldown(ctx, provider, s.now())
	if err != nil {
		s.log.Warn("could not check chat search cooldown", "err", err)
		return
	}
	if !until.IsZero() {
		return
	}
	j, p, err := s.store.ClaimSearch(ctx, provider, s.now())
	if err != nil {
		s.log.Warn("unable to claim chat search", "err", err)
		return
	}
	if j.ID == 0 {
		return
	}
	var findings []postgres.Finding
	var problem string
	requests := 0
	for _, phrase := range searchTerms(p.Phrases) {
		found, calls, err := s.chatSearch.Search(ctx, phrase, p.Language)
		requests += calls
		for _, v := range found {
			catalog := j.Provider == catalogProviderName
			isCandidate := catalog && v.Type == "candidate"
			countOK := v.Members >= minSearchMembers || catalog && v.Members == 0
			if (v.Type != "group" && !isCandidate) || !countOK || !usernameRe.MatchString(strings.TrimPrefix(v.Username, "@")) {
				continue
			}
			ref, _ := NormalizeChatRef(v.Username)
			f := postgres.Finding{Ref: ref, Title: shortText(v.Title, 160), ChannelID: j.ChannelID, Source: j.Provider,
				SourceURL: safeSourceURL(v.URL, catalog), FoundAt: s.now(), Phrases: []string{phrase}}
			if v.Members > 0 {
				members := v.Members
				f.MemberCount = &members
			}
			if v.ID > 0 {
				id := v.ID
				f.TelegramID = &id
			}
			findings = append(findings, f)
		}
		var limited *discovery.RateLimit
		if errors.As(err, &limited) {
			if persistErr := s.store.CooldownSearch(ctx, j.Provider, limited.Until); persistErr != nil {
				s.log.Warn("unable to save chat search cooldown", "err", persistErr)
			}
			problem = "Search provider limit reached. Available after " + limited.Until.UTC().Format(time.RFC3339)
			break
		}
		if err != nil {
			problem = err.Error()
			break
		}
	}
	save, done := context.WithTimeout(context.WithoutCancel(ctx), 7*time.Second)
	defer done()
	if err = s.store.FinishSearch(save, j.ID, requests, shortText(problem, 300), findings); err != nil {
		s.log.Warn("unable to save chat search", "job", j.ID, "err", err)
	}
}

// searchTerms accepts phrases, comma-separated keywords, and lists of hashtags.
func searchTerms(values []string) []string {
	var terms []string
	for _, value := range values {
		for _, phrase := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\n' }) {
			fields := strings.Fields(phrase)
			if len(fields) == 0 {
				continue
			}
			if slices.ContainsFunc(fields, func(field string) bool { return !strings.HasPrefix(field, "#") }) {
				fields = []string{strings.Join(fields, " ")}
			}
			for _, field := range fields {
				if strings.HasPrefix(field, "#") {
					field = strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimLeft(field, "#"), "_", " ")), " ")
				}
				if field != "" {
					terms = append(terms, field)
				}
			}
		}
	}
	return terms
}

func shortText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n])
	}
	return string(r)
}

func safeSourceURL(raw string, catalog bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" ||
		(u.Hostname() != "chatcrawler.app" && !catalog) {
		return ""
	}
	return u.String()
}

func (s *Service) ChatFindings(ctx context.Context, id int64, offset int) ([]postgres.Finding, error) {
	if offset < 0 || offset > 100000 {
		return nil, domain.ErrInvalid
	}
	return s.store.Findings(ctx, id, offset)
}

func (s *Service) ImportChatFindings(ctx context.Context, id int64, raw string) (int, error) {
	lines := strings.Fields(raw)
	if len(lines) == 0 || len(lines) > 100 {
		return 0, fmt.Errorf("%w: enter 1–100 chat links", domain.ErrInvalid)
	}
	out := make([]postgres.Finding, 0, len(lines))
	for _, ref := range lines {
		if !publicChatLink.MatchString(ref) && !inviteRe.MatchString(ref) {
			return 0, fmt.Errorf("%w: enter a link to a chat", domain.ErrInvalid)
		}
		ref, err := NormalizeChatRef(ref)
		if err != nil {
			return 0, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
		}
		out = append(out, postgres.Finding{Ref: ref, ChannelID: id, Source: "manual", Phrases: []string{}, FoundAt: s.now()})
	}
	return s.store.ImportFindings(ctx, out)
}

func cleanIDs(in []int64, max int) ([]int64, error) {
	if len(in) > max {
		return nil, domain.ErrInvalid
	}
	out := slices.Clone(in)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > 0 && out[0] <= 0 {
		return nil, domain.ErrInvalid
	}
	return out, nil
}

func (s *Service) ReviewChatFindings(ctx context.Context, channelID int64, in postgres.FindingReview) error {
	var err error
	if in.IDs, err = cleanIDs(in.IDs, 50); err != nil || len(in.IDs) == 0 {
		return domain.ErrInvalid
	}
	if in.ChannelIDs, err = cleanIDs(in.ChannelIDs, 100); err != nil {
		return err
	}
	if in.Approve && !in.AllChannels && len(in.ChannelIDs) == 0 {
		in.ChannelIDs = []int64{channelID}
	}
	in.Rules = strings.TrimSpace(in.Rules)
	in.RulesURL = strings.TrimSpace(in.RulesURL)
	if len([]rune(in.Rules)) > maxChatNote {
		return domain.ErrInvalid
	}
	if in.RulesURL != "" && !validRulesURL(in.RulesURL) {
		return fmt.Errorf("%w: enter an HTTPS link to the rules", domain.ErrInvalid)
	}
	return s.store.ReviewFindings(ctx, channelID, in)
}

func validRulesURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(s) <= 1024
}

func (s *Service) BulkChatSettings(ctx context.Context, in postgres.ChatBulk) (int64, error) {
	var err error
	if in.ChatIDs, err = cleanIDs(in.ChatIDs, maxBroadcastChats); err != nil || len(in.ChatIDs) == 0 {
		return 0, domain.ErrInvalid
	}
	if in.AddChannels, err = cleanIDs(in.AddChannels, 100); err != nil {
		return 0, err
	}
	if in.RemoveChannels, err = cleanIDs(in.RemoveChannels, 100); err != nil {
		return 0, err
	}
	if in.Enabled == nil && in.AllChannels == nil && len(in.AddChannels) == 0 && len(in.RemoveChannels) == 0 {
		return 0, domain.ErrInvalid
	}
	return s.store.UpdateChats(ctx, in)
}
