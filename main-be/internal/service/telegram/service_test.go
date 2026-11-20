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

type fakeAccounts struct {
	domain.AccountRepo
	a domain.Account
}

func (f *fakeAccounts) GetAccount(context.Context, int64) (domain.Account, error) { return f.a, nil }

type fakeRepo struct {
	acc         *fakeAccounts
	state, chat string
	ref         map[string]string
}

func (r *fakeRepo) SetAccountConnection(_ context.Context, _ int64, state, remote string, ref json.RawMessage, _ []string, _ *time.Time, _ string) error {
	r.state, r.chat = state, remote
	_ = json.Unmarshal(ref, &r.ref)
	r.acc.a.ConnectionState, r.acc.a.RemoteAccountID = state, &remote
	r.acc.a.ConnectionVersion++
	return nil
}

type fakeGateway struct{ chat w.TelegramChat }

func (g fakeGateway) TelegramChat(context.Context, *w.TelegramChatRequest) (*w.TelegramChat, error) {
	c := g.chat
	return &c, nil
}

func setup(chat w.TelegramChat, bound string) (*Service, *fakeRepo) {
	acc := &fakeAccounts{a: domain.Account{ID: 1, Platform: Platform, ConnectionVersion: 1}}
	if bound != "" {
		acc.a.RemoteAccountID = &bound
	}
	repo := &fakeRepo{acc: acc}
	return &Service{Accounts: acc, Repo: repo, Gateway: fakeGateway{chat}}, repo
}

func TestConnectBindsChannel(t *testing.T) {
	s, repo := setup(w.TelegramChat{Configured: true, ID: "-1001", Title: "Мемы", Username: "memes", CanPost: true}, "")
	if _, err := s.Connect(context.Background(), 1, 1, "@memes"); err != nil {
		t.Fatal(err)
	}
	if repo.state != "connected" || repo.chat != "-1001" || repo.ref["display_name"] != "Мемы (@memes)" || repo.ref["object"] != "-1001" {
		t.Fatalf("saved %q %q %v", repo.state, repo.chat, repo.ref)
	}
}

func TestConnectRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		chat  w.TelegramChat
		bound string
		want  error
	}{
		"no rights, new account":   {w.TelegramChat{Configured: true, ID: "-1001", Problem: "not admin"}, "", domain.ErrInvalid},
		"unreadable username":      {w.TelegramChat{Configured: true, ID: "@memes", Problem: "not visible"}, "-1001", domain.ErrInvalid},
		"bad input":                {w.TelegramChat{Configured: true, Problem: "not a channel link"}, "-1001", domain.ErrInvalid},
		"another channel":          {w.TelegramChat{Configured: true, ID: "-1002", CanPost: true}, "-1001", domain.ErrConflict},
		"bot token not configured": {w.TelegramChat{Problem: "no token"}, "", domain.ErrInvalid},
	} {
		s, repo := setup(tc.chat, tc.bound)
		if _, err := s.Connect(context.Background(), 1, 1, "x"); !errors.Is(err, tc.want) || repo.state != "" {
			t.Errorf("%s: err=%v saved=%q", name, err, repo.state)
		}
	}
}

func TestCheckMarksLostRights(t *testing.T) {
	s, repo := setup(w.TelegramChat{Configured: true, ID: "-1001", Problem: "bot was removed"}, "-1001")
	if _, err := s.Check(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if repo.state != "needs_reauth" || repo.chat != "-1001" {
		t.Fatalf("saved %q %q", repo.state, repo.chat)
	}
}
