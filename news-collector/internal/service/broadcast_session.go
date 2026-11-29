package service

import (
	"context"
	"errors"

	"github.com/gotd/td/session"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/postgres"
)

// SessionStore keeps the userbot's MTProto session in the database, encrypted with NEWS_SECRET_KEY:
// the session is as good as the account's password, so it never sits in the clear.
type SessionStore struct {
	Store  *postgres.Store
	Sealer *Sealer
	Slot   int
}

func (s SessionStore) LoadSession(ctx context.Context) ([]byte, error) {
	data, err := s.Store.UserbotSession(ctx, s.Slot)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, session.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	plain, err := s.Sealer.Open(data)
	if err != nil {
		return nil, err
	}
	return []byte(plain), nil
}

func (s SessionStore) StoreSession(ctx context.Context, data []byte) error {
	sealed, err := s.Sealer.Seal(string(data))
	if err != nil {
		return err
	}
	return s.Store.SaveUserbotSession(ctx, s.Slot, sealed)
}
