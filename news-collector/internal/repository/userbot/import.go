package userbot

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/gotd/td/crypto"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	_ "modernc.org/sqlite"
)

const MaxSessionFile = 512 << 10

var ErrSessionFile = errors.New("ожидается действительный файл .session в формате SQLite Telethon")

// ReadTelethonSession pulls only the authorization key and DC from the uploaded snapshot.
// Ignore file-supplied addresses and use gotd's production Telegram DC resolver.
func ReadTelethonSession(ctx context.Context, file []byte) (*session.Data, error) {
	if len(file) > MaxSessionFile || !bytes.HasPrefix(file, []byte("SQLite format 3\x00")) {
		return nil, ErrSessionFile
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	err = conn.Raw(func(driver any) error {
		return driver.(interface{ Deserialize([]byte) error }).Deserialize(file)
	})
	if err != nil {
		return nil, ErrSessionFile
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA trusted_schema=OFF"); err != nil {
		return nil, ErrSessionFile
	}
	var dc int
	var key []byte
	err = conn.QueryRowContext(ctx, `SELECT dc_id, auth_key FROM main.sessions
 WHERE (SELECT type FROM main.sqlite_schema WHERE name='sessions')='table' LIMIT 1`).Scan(&dc, &key)
	if err != nil || len(key) != len(crypto.Key{}) || bytes.Equal(key, make([]byte, len(key))) {
		return nil, ErrSessionFile
	}
	for _, option := range dcs.Prod().Options {
		if option.ID == dc {
			id := crypto.Key(key).WithID().ID
			return &session.Data{DC: dc, AuthKey: key, AuthKeyID: id[:]}, nil
		}
	}
	return nil, ErrSessionFile
}

// VerifyImportedSession calls Telegram for the authorized identity before anything is persisted.
func VerifyImportedSession(ctx context.Context, cfg Config, data *session.Data) (*session.StorageMemory, *tg.User, error) {
	storage := new(session.StorageMemory)
	if err := (&session.Loader{Storage: storage}).Save(ctx, data); err != nil {
		return nil, nil, err
	}
	dial, err := New(cfg).dialer()
	if err != nil {
		return nil, nil, err
	}
	opts := telegram.Options{SessionStorage: storage}
	if dial != nil {
		opts.Resolver = dcs.Plain(dcs.PlainOptions{Dial: dial})
	}
	client := telegram.NewClient(cfg.APIID, cfg.APIHash, opts)
	var who *tg.User
	err = client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized || st.User == nil {
			return errors.New("Telegram больше не считает сессию авторизованной")
		}
		who = st.User
		return nil
	})
	switch {
	case tgerr.Is(err, "AUTH_KEY_DUPLICATED"):
		return nil, nil, errors.New("Telegram отозвал ключ сессии после одновременного использования. Нужен новый вход")
	case tgerr.Is(err, "SESSION_REVOKED", "SESSION_EXPIRED", "AUTH_KEY_UNREGISTERED"):
		return nil, nil, errors.New("Сессия завершена в Telegram. Нужен новый вход")
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return nil, nil, errors.New("Telegram не ответил вовремя")
	case err != nil:
		return nil, nil, errors.New("Telegram не подтвердил действующую сессию")
	default:
		return storage, who, nil
	}
}
