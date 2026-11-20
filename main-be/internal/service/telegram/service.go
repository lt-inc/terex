// Package telegram connects Telegram channels as publication destinations.
//
// A Terex account of platform "telegram" is one channel. The publishing bot (its token is
// held only by gpu-be) must be an administrator of the channel with the right to post;
// connecting resolves the channel through gpu-be and pins its numeric chat id.
package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"terex/main-be/internal/domain"
	w "terex/proto/workflow"
)

const Platform = "telegram"

// CredentialBucket marks the account's credential_ref: there is no per-account secret, the
// object is the chat id and display_name is the channel title shown in the panel.
const CredentialBucket = "telegram"

type Repo interface {
	SetAccountConnection(context.Context, int64, string, string, json.RawMessage, []string, *time.Time, string) error
}

type Service struct {
	Accounts domain.AccountRepo
	Repo     Repo
	Gateway  w.TelegramGateway
}

func (s *Service) account(ctx context.Context, id int64) (domain.Account, error) {
	a, err := s.Accounts.GetAccount(ctx, id)
	if err != nil {
		return a, err
	}
	if a.Platform != Platform {
		return a, fmt.Errorf("%w: the account is not a Telegram channel", domain.ErrInvalid)
	}
	return a, nil
}

// Connect binds the account to a channel given as @username, t.me link or numeric id.
func (s *Service) Connect(ctx context.Context, id int64, expectedVersion int, chat string) (domain.Account, error) {
	a, err := s.account(ctx, id)
	if err != nil {
		return a, err
	}
	if expectedVersion <= 0 || a.ConnectionVersion != expectedVersion {
		return a, domain.ErrConflict
	}
	chat = strings.TrimSpace(chat)
	if chat == "" && a.URL != nil {
		chat = *a.URL
	}
	if chat == "" {
		return a, fmt.Errorf("%w: give the channel @username, t.me link or numeric id", domain.ErrInvalid)
	}
	return s.verify(ctx, a, chat)
}

// Check re-reads the connected channel: title changes and lost bot rights show up here.
func (s *Service) Check(ctx context.Context, id int64) (domain.Account, error) {
	a, err := s.account(ctx, id)
	if err != nil {
		return a, err
	}
	if a.RemoteAccountID == nil || *a.RemoteAccountID == "" {
		return a, fmt.Errorf("%w: connect the channel first", domain.ErrInvalid)
	}
	return s.verify(ctx, a, *a.RemoteAccountID)
}

func (s *Service) Disconnect(ctx context.Context, id int64, expectedVersion int) (domain.Account, error) {
	a, err := s.account(ctx, id)
	if err != nil {
		return a, err
	}
	if expectedVersion <= 0 || a.ConnectionVersion != expectedVersion {
		return a, domain.ErrConflict
	}
	remote := ""
	if a.RemoteAccountID != nil {
		remote = *a.RemoteAccountID
	}
	if err = s.Repo.SetAccountConnection(ctx, id, "disconnected", remote, nil, nil, nil, ""); err != nil {
		return a, err
	}
	return s.Accounts.GetAccount(ctx, id)
}

func (s *Service) verify(ctx context.Context, a domain.Account, chat string) (domain.Account, error) {
	c, err := s.Gateway.TelegramChat(ctx, &w.TelegramChatRequest{Chat: chat})
	if err != nil {
		return a, fmt.Errorf("Telegram check is unavailable: %w", err)
	}
	if !c.Configured {
		return a, fmt.Errorf("%w: %s", domain.ErrInvalid, c.Problem)
	}
	bound := ""
	if a.RemoteAccountID != nil {
		bound = *a.RemoteAccountID
	}
	if c.ID == "" || strings.HasPrefix(c.ID, "@") { // bad input, or the bot cannot read the channel at all
		return a, fmt.Errorf("%w: %s", domain.ErrInvalid, c.Problem)
	}
	// An account keeps its channel: publications and history are pinned to that chat id.
	if bound != "" && c.ID != bound {
		return a, fmt.Errorf("%w: this account is bound to another channel; create a new account for %q", domain.ErrConflict, c.Title)
	}
	if !c.CanPost && bound == "" {
		return a, fmt.Errorf("%w: %s", domain.ErrInvalid, c.Problem)
	}
	name := channelName(c)
	if name == "" && a.RemoteAccountName != nil { // getChat failed: keep the known title
		name = *a.RemoteAccountName
	}
	ref, _ := json.Marshal(map[string]string{"bucket": CredentialBucket, "object": c.ID, "display_name": name})
	state, problem := "connected", ""
	if !c.CanPost { // the bound channel lost the bot: publications wait for a reconnect
		state, problem = "needs_reauth", c.Problem
	}
	if err = s.Repo.SetAccountConnection(ctx, a.ID, state, c.ID, ref, nil, nil, problem); err != nil {
		return a, err
	}
	return s.Accounts.GetAccount(ctx, a.ID)
}

func channelName(c *w.TelegramChat) string {
	if c.Username != "" && c.Title != "" {
		return c.Title + " (@" + c.Username + ")"
	}
	return c.Title
}
