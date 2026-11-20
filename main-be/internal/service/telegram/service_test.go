package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"terex/main-be/internal/domain"
	w "terex/proto/workflow"
)

// accounts holds at most one account, enough for these cases.
type accounts struct {
	domain.AccountRepo
	a       domain.Account
	created int
}

func (f *accounts) GetAccount(context.Context, int64) (domain.Account, error) { return f.a, nil }
func (f *accounts) ListAccounts(context.Context) ([]domain.Account, error) {
	if f.a.ID == 0 {
		return nil, nil
	}
	return []domain.Account{f.a}, nil
}
func (f *accounts) CreateAccount(_ context.Context, a domain.Account) (domain.Account, error) {
	f.created++
	a.ID, a.ConnectionVersion = 7, 1
	f.a = a
	return a, nil
}

type repo struct {
	acc         *accounts
	state, chat string
	ref         map[string]string
}

func (r *repo) SetAccountConnection(_ context.Context, _ int64, state, remote string, ref json.RawMessage, _ []string, _ *time.Time, _ string) error {
	r.state, r.chat = state, remote
	_ = json.Unmarshal(ref, &r.ref)
	r.acc.a.ConnectionState, r.acc.a.RemoteAccountID = state, &remote
	return nil
}

type gateway struct{ chat w.TelegramChat }

func (g gateway) TelegramChat(context.Context, *w.TelegramChatRequest) (*w.TelegramChat, error) {
	c := g.chat
	return &c, nil
}

func setup(chat w.TelegramChat, bound string) (*Service, *accounts, *repo) {
	acc := &accounts{}
	if bound != "" {
		acc.a = domain.Account{ID: 7, Platform: Platform, ConnectionVersion: 1, RemoteAccountID: &bound}
	}
	r := &repo{acc: acc}
	return &Service{Accounts: acc, Repo: r, Gateway: gateway{chat}}, acc, r
}

func TestEnsureCreatesOnceThenReuses(t *testing.T) {
	s, acc, r := setup(w.TelegramChat{Configured: true, ID: "-1001", Title: "GTA VI Hot news", Username: "gta6_hot_hub", CanPost: true}, "")
	for i := 0; i < 2; i++ {
		a, err := s.Ensure(context.Background(), "@gta6_hot_hub")
		if err != nil || a.ID != 7 {
			t.Fatalf("ensure #%d: %+v %v", i, a, err)
		}
	}
	if acc.created != 1 || r.state != "connected" || r.chat != "-1001" || *acc.a.URL != "https://t.me/gta6_hot_hub" ||
		r.ref["display_name"] != "GTA VI Hot news (@gta6_hot_hub)" || r.ref["object"] != "-1001" {
		t.Fatalf("created=%d state=%q chat=%q ref=%v", acc.created, r.state, r.chat, r.ref)
	}
}

func TestEnsureRejectsChannelsTheBotCannotPostTo(t *testing.T) {
	for name, chat := range map[string]w.TelegramChat{
		"not admin":          {Configured: true, ID: "-1001", Problem: "not admin"},
		"unreadable channel": {Configured: true, ID: "@memes", Problem: "not visible"},
		"bad input":          {Configured: true, Problem: "not a channel link"},
		"no shared bot":      {Problem: "no token"},
	} {
		s, acc, r := setup(chat, "")
		if _, err := s.Ensure(context.Background(), "x"); !errors.Is(err, domain.ErrInvalid) || acc.created != 0 || r.state != "" {
			t.Errorf("%s: err=%v created=%d saved=%q", name, err, acc.created, r.state)
		}
	}
}

func TestCheck(t *testing.T) {
	s, _, r := setup(w.TelegramChat{Configured: true, ID: "-1001", Problem: "bot was removed"}, "-1001")
	if _, err := s.Check(context.Background(), 7); err != nil || r.state != "needs_reauth" || r.chat != "-1001" {
		t.Fatalf("lost rights: %v %q %q", err, r.state, r.chat)
	}
	s, _, r = setup(w.TelegramChat{Configured: true, ID: "-1002", CanPost: true}, "-1001")
	if _, err := s.Check(context.Background(), 7); !errors.Is(err, domain.ErrConflict) || r.state != "" {
		t.Fatalf("another channel: %v %q", err, r.state)
	}
}
