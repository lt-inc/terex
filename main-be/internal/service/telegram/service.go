// Package telegram connects Telegram channels as publication destinations.
//
// A Terex account of platform "telegram" is one channel. Channels are added on the
// "Telegram-каналы" tab (news-collector) and use one shared bot; its token (TELEGRAM_BOT_TOKEN)
// is held by gpu-be, which resolves the channel and pins its numeric chat id. The account is
// created by Ensure when a YouTube flow first picks the channel.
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

// Ensure returns the publication account of a channel from the "Telegram-каналы" list (the
// shared bot's channels), creating and connecting it on first use. Operators never manage these
// accounts by hand: the account only anchors the calendar, publications and their history.
func (s *Service) Ensure(ctx context.Context, chat string) (domain.Account, error) {
	chat = strings.TrimSpace(chat)
	if chat == "" {
		return domain.Account{}, fmt.Errorf("%w: give the channel @username, t.me link or numeric id", domain.ErrInvalid)
	}
	c, err := s.Gateway.TelegramChat(ctx, &w.TelegramChatRequest{Chat: chat})
	if err != nil {
		return domain.Account{}, fmt.Errorf("Telegram check is unavailable: %w", err)
	}
	if !c.Configured || c.ID == "" || strings.HasPrefix(c.ID, "@") || !c.CanPost {
		return domain.Account{}, fmt.Errorf("%w: %s", domain.ErrInvalid, c.Problem)
	}
	all, err := s.Accounts.ListAccounts(ctx)
	if err != nil {
		return domain.Account{}, err
	}
	for _, a := range all {
		if a.Platform == Platform && a.RemoteAccountID != nil && *a.RemoteAccountID == c.ID {
			return s.save(ctx, a, c)
		}
	}
	name := c.Title
	if name == "" {
		name = c.ID
	}
	var link *string
	if c.Username != "" {
		u := "https://t.me/" + c.Username
		link = &u
	}
	a, err := s.Accounts.CreateAccount(ctx, domain.Account{Platform: Platform, Name: name, URL: link})
	if err != nil {
		return a, err
	}
	return s.save(ctx, a, c)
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
	return s.save(ctx, a, c)
}

// save stores the bot's view of the channel on the account.
func (s *Service) save(ctx context.Context, a domain.Account, c *w.TelegramChat) (domain.Account, error) {
	name := channelName(c)
	if name == "" && a.RemoteAccountName != nil { // getChat failed: keep the known title
		name = *a.RemoteAccountName
	}
	ref, _ := json.Marshal(map[string]string{"bucket": CredentialBucket, "object": c.ID, "display_name": name})
	state, problem := "connected", ""
	if !c.CanPost { // the bound channel lost the bot: publications wait for a reconnect
		state, problem = "needs_reauth", c.Problem
	}
	if err := s.Repo.SetAccountConnection(ctx, a.ID, state, c.ID, ref, nil, nil, problem); err != nil {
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
