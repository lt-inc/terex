package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
	slots    []*botSlot
	ctx      context.Context
	config   userbot.Config
}

func (p *userbotPool) snapshot() []UserBot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.bots)
}

func (s *Service) StartUserbotPool(ctx context.Context, cfg userbot.Config, initial int) error {
	count, err := s.store.InitUserbotSlots(ctx, initial)
	if err != nil {
		return err
	}
	s.userbots.ctx, s.userbots.config = ctx, cfg
	for slot := 1; slot <= count; slot++ {
		sealed, paused, err := s.store.UserbotSettings(ctx, slot)
		if err != nil {
			return err
		}
		var proxy string
		if sealed != nil {
			proxy, err = s.sealer.Open(sealed)
			if err != nil || proxy == "" || userbot.ValidateProxy(proxy) != nil {
				// Fail closed only for this account, allow replacing the broken setting.
				proxy = "invalid"
			}
		}
		s.startUserbot(slot, proxy, paused)
	}
	return nil
}

type botSlot struct {
	mu   sync.Mutex
	stop context.CancelFunc
	done chan struct{}
}

// Login, logout, network changes and a worker step cannot overlap on one session.
func (p *userbotPool) lockSlot(slot int) (*botSlot, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if slot < 1 || slot > len(p.slots) {
		return nil, fmt.Errorf("%w: выберите аккаунт", domain.ErrInvalid)
	}
	entry := p.slots[slot-1]
	if !entry.mu.TryLock() {
		return nil, fmt.Errorf("%w: аккаунт занят, повторите после завершения операции", domain.ErrConflict)
	}
	return entry, nil
}

func (p *userbotPool) configFor(raw string) userbot.Config {
	cfg := p.config
	if raw != "" {
		cfg.PersonalProxy = true
		cfg.Proxy = raw
	}
	return cfg
}

func (s *Service) startUserbot(slot int, raw string, paused bool) {
	p := &s.userbots
	cfg := p.configFor(raw)
	cfg.Paused = paused
	cfg.Log = s.log.With("slot", slot)
	cfg.Storage = SessionStore{Store: s.store, Sealer: s.sealer, Slot: slot}
	bot := userbot.New(cfg)
	ctx, cancel := context.WithCancel(p.ctx)
	done := make(chan struct{})
	p.mu.Lock()
	if slot > len(p.bots) {
		p.bots = append(p.bots, bot)
		p.slots = append(p.slots, &botSlot{})
	} else {
		p.bots[slot-1] = bot
	}
	entry := p.slots[slot-1]
	entry.stop, entry.done = cancel, done
	p.mu.Unlock()
	go func() { defer close(done); bot.Run(ctx) }()
}

func (s *Service) sealProxy(raw string) ([]byte, error) {
	if raw == "" {
		return nil, nil
	}
	if err := userbot.ValidateProxy(raw); err != nil {
		return nil, fmt.Errorf("%w: %s", domain.ErrInvalid, err)
	}
	return s.sealer.Seal(raw)
}

func (s *Service) SetUserbotProxy(ctx context.Context, slot int, raw string) error {
	entry, err := s.userbots.lockSlot(slot)
	if err != nil {
		return err
	}
	defer entry.mu.Unlock()
	st := s.UserbotStatus(slot)
	if st.State == userbot.StateCodeSent || st.State == userbot.StateNeedPassword {
		return fmt.Errorf("%w: сначала завершите вход", domain.ErrConflict)
	}
	raw = strings.TrimSpace(raw)
	data, err := s.sealProxy(raw)
	if err != nil {
		return err
	}
	if err = s.store.SetUserbotProxy(ctx, slot, data); err != nil {
		return err
	}
	entry.stop()
	<-entry.done
	s.startUserbot(slot, raw, st.Paused)
	s.log.Info("userbot route changed", "slot", slot, "personal", raw != "")
	return nil
}

func (s *Service) SetUserbotPaused(ctx context.Context, slot int, paused bool) error {
	entry, err := s.userbots.lockSlot(slot)
	if err != nil {
		return err
	}
	defer entry.mu.Unlock()
	bot, ok := s.userbots.snapshot()[slot-1].(*userbot.Manager)
	if !ok {
		return domain.ErrConflict
	}
	if err = s.store.SetUserbotPaused(ctx, slot, paused); err != nil {
		return err
	}
	bot.SetPaused(paused)
	s.log.Info("userbot participation changed", "slot", slot, "paused", paused)
	return nil
}

var nonDigit = regexp.MustCompile(`[^0-9]`)
var importPhone = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func (s *Service) AddUserbot(ctx context.Context, file []byte, phone string, expectedUserID int64, raw string, paused bool) (int, error) {
	p := &s.userbots
	if p.ctx == nil || s.sealer == nil {
		return 0, fmt.Errorf("%w: юзербот не настроен", domain.ErrInvalid)
	}
	p.createMu.Lock()
	defer p.createMu.Unlock()

	raw = strings.TrimSpace(raw)
	proxy, err := s.sealProxy(raw)
	if err != nil {
		return 0, err
	}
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
		memory, account, err := userbot.VerifyImportedSession(probe, p.configFor(raw), data)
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

	slot, err := s.store.AllocateUserbotSlot(ctx, sealed, proxy, paused)
	if err != nil {
		return 0, err
	}
	s.startUserbot(slot, raw, paused)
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
