package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/userbot"
)

type userbotPool struct {
	mu       sync.RWMutex
	createMu sync.Mutex
	bots     []UserBot
	ctx      context.Context
	config   userbot.Config
}

func (p *userbotPool) snapshot() []UserBot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	// Entries are append-only and keep their original slot numbers.
	return p.bots
}

func (s *Service) StartUserbotPool(ctx context.Context, cfg userbot.Config, initial int) error {
	count, err := s.store.InitUserbotSlots(ctx, initial)
	if err != nil {
		return err
	}
	s.userbots.ctx, s.userbots.config = ctx, cfg
	for slot := 1; slot <= count; slot++ {
		s.startUserbot(slot)
	}
	return nil
}

func (s *Service) startUserbot(slot int) {
	p := &s.userbots
	cfg := p.config
	cfg.Log = s.log.With("slot", slot)
	cfg.Storage = SessionStore{Store: s.store, Sealer: s.sealer, Slot: slot}
	bot := userbot.New(cfg)
	p.mu.Lock()
	p.bots = append(p.bots, bot)
	p.mu.Unlock()
	go bot.Run(p.ctx)
}

var nonDigit = regexp.MustCompile(`[^0-9]`)
var importPhone = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func (s *Service) AddUserbot(ctx context.Context, file []byte, phone string, expectedUserID int64) (int, error) {
	p := &s.userbots
	if p.ctx == nil || s.sealer == nil {
		return 0, fmt.Errorf("%w: юзербот не настроен", domain.ErrInvalid)
	}
	p.createMu.Lock()
	defer p.createMu.Unlock()

	var sealed []byte
	if len(file) != 0 {
		phone = strings.TrimSpace(phone)
		if !importPhone.MatchString(phone) || expectedUserID < 0 {
			return 0, fmt.Errorf("%w: укажите номер аккаунта в международном формате", domain.ErrInvalid)
		}
		data, err := userbot.ReadTelethonSession(ctx, file)
		if err != nil {
			return 0, fmt.Errorf("%w: %s", domain.ErrInvalid, err)
		}
		phone = nonDigit.ReplaceAllString(phone, "")
		if err := s.checkSessionImport(ctx, data, phone, expectedUserID); err != nil {
			return 0, err
		}
		probe, cancel := context.WithTimeout(ctx, 18*time.Second)
		memory, account, err := userbot.VerifyImportedSession(probe, p.config, data)
		cancel()
		if err != nil {
			return 0, fmt.Errorf("%w: %s", domain.ErrInvalid, err)
		}
		if phone != nonDigit.ReplaceAllString(account.Phone, "") || (expectedUserID > 0 && expectedUserID != account.ID) {
			return 0, fmt.Errorf("%w: файл сессии принадлежит другому аккаунту Telegram", domain.ErrInvalid)
		}
		for _, bot := range p.snapshot() {
			if bot.Status().UserID == account.ID {
				return 0, fmt.Errorf("%w: этот аккаунт уже подключён", domain.ErrConflict)
			}
		}
		raw, err := memory.LoadSession(ctx)
		if err != nil {
			return 0, err
		}
		sealed, err = s.sealer.Seal(string(raw))
		if err != nil {
			return 0, err
		}
	}

	slot, err := s.store.AllocateUserbotSlot(ctx, sealed)
	if err != nil {
		return 0, err
	}
	s.startUserbot(slot)
	return slot, nil
}

// Reject copies already stored in Terex before opening a second connection with the same key.
func (s *Service) checkSessionImport(ctx context.Context, data *session.Data, phone string, expectedUserID int64) error {
	for i, bot := range s.userbots.snapshot() {
		st := bot.Status()
		if st.UserID > 0 && (st.UserID == expectedUserID || nonDigit.ReplaceAllString(st.Phone, "") == phone) {
			return fmt.Errorf("%w: этот аккаунт уже подключён", domain.ErrConflict)
		}
		store := SessionStore{Store: s.store, Sealer: s.sealer, Slot: i + 1}
		saved, err := (&session.Loader{Storage: store}).Load(ctx)
		switch {
		case errors.Is(err, session.ErrNotFound):
			continue
		case err != nil:
			return fmt.Errorf("не удалось сверить файл с сохранёнными сессиями")
		case bytes.Equal(saved.AuthKey, data.AuthKey):
			return fmt.Errorf("%w: эта сессия уже сохранена в Terex", domain.ErrConflict)
		}
	}
	return nil
}
