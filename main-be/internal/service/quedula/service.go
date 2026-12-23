// Package quedula manages API-key connections and TikTok publication handoff.
package quedula

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"terex/main-be/internal/domain"
	w "terex/proto/workflow"
)

type Repository interface {
	SetQuedulaVisibility(context.Context, string, int64, string) error
	QuedulaConnections(context.Context) ([]domain.QuedulaConnection, error)
	SyncQuedula(context.Context, domain.QuedulaProfile, []byte, []byte, string) error
	QuedulaKey(context.Context, int64, int64, string) (string, []byte, error)
}

type Service struct {
	repo    Repository
	flow    w.Coordinator
	gateway w.Gateway
	gpu     interface {
		PresignGet(context.Context, string, string) (string, error)
	}
	vault  cipher.AEAD
	url    string
	client http.Client
	jobs   chan w.Command
}

func New(repo Repository, flow w.Coordinator, gpu domain.Gpu, gateway w.Gateway, url, secret string) *Service {
	if secret == "" || url == "" {
		return nil
	}
	key := sha256.Sum256([]byte("terex/quedula/v1\x00" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	vault, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return &Service{repo: repo, flow: flow, gpu: gpu, gateway: gateway, vault: vault, url: strings.TrimRight(url, "/") + "/internal/terex",
		client: http.Client{Timeout: 12 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		jobs:   make(chan w.Command, 4)}
}

type rejection int

func (e rejection) Error() string { return fmt.Sprintf("Quedula HTTP %d", int(e)) }
func (s *Service) call(ctx context.Context, key, method, path, idem string, body, out any) error {
	var raw []byte
	var err error
	if body != nil {
		raw, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, bytes.NewReader(raw))
	if err != nil {
		return errors.New("invalid Quedula endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return errors.New("Quedula unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return rejection(res.StatusCode)
	}
	if out != nil && json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out) != nil {
		return errors.New("invalid Quedula response")
	}
	return nil
}

func (s *Service) profile(ctx context.Context, key string) (domain.QuedulaProfile, error) {
	var p domain.QuedulaProfile
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err := s.call(ctx, key, "GET", "/accounts", "", nil, &p)
	if err != nil {
		return p, err
	}
	if _, err = uuid.Parse(p.Owner); err != nil || p.Email == "" || p.Accounts == nil {
		return p, errors.New("invalid Quedula profile")
	}
	return p, nil
}
func (s *Service) Connect(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if !strings.HasPrefix(key, "qdl_") || len(key) != 68 || strings.ContainsAny(key, "\r\n\t ") {
		return fmt.Errorf("%w: проверьте формат ключа Quedula", domain.ErrInvalid)
	}
	p, err := s.profile(ctx, key)
	if err != nil {
		return fmt.Errorf("%w: не удалось проверить ключ Quedula (%s)", domain.ErrInvalid, err)
	}
	return s.repo.SyncQuedula(ctx, p, s.vault.Seal(nil, nil, []byte(key), []byte(p.Owner)), nil, "")
}
func (s *Service) List(ctx context.Context) ([]domain.QuedulaConnection, error) {
	return s.repo.QuedulaConnections(ctx)
}

func (s *Service) sync(ctx context.Context, c domain.QuedulaConnection, remove bool) error {
	empty := domain.QuedulaProfile{Owner: c.Owner, Email: c.Email}
	if remove {
		return s.repo.SyncQuedula(ctx, empty, nil, c.Key, "removed")
	}
	key, err := s.vault.Open(nil, nil, c.Key, []byte(c.Owner))
	if err != nil {
		return s.repo.SyncQuedula(ctx, empty, c.Key, c.Key, "key")
	}
	p, err := s.profile(ctx, string(key))
	if err != nil {
		issue := "temporary"
		if err == rejection(401) || err == rejection(403) || err == rejection(402) {
			issue = "key"
		}
		return s.repo.SyncQuedula(ctx, empty, c.Key, c.Key, issue)
	}
	if p.Owner != c.Owner {
		return domain.ErrConflict
	}
	return s.repo.SyncQuedula(ctx, p, c.Key, c.Key, "")
}
func (s *Service) Refresh(ctx context.Context, owner string, remove bool) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.Owner == owner {
			return s.sync(ctx, c, remove)
		}
	}
	return domain.ErrNotFound
}
func (s *Service) Enqueue(cmd w.Command) bool {
	select {
	case s.jobs <- cmd:
		return true
	default:
		return false
	}
}
func (s *Service) Run(ctx context.Context) {
	for range 3 {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case cmd := <-s.jobs:
					s.publish(ctx, cmd)
				}
			}
		}()
	}
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		list, err := s.List(ctx)
		if err != nil {
			slog.Warn("Quedula connections unavailable")
		}
		for _, c := range list {
			if err = s.sync(ctx, c, false); err != nil {
				slog.Warn("Quedula sync failed", "owner", c.Owner)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) SetVisibility(ctx context.Context, owner string, id int64, visibility string) error {
	if _, err := uuid.Parse(owner); err != nil || id <= 0 || (visibility != "private" && visibility != "public") {
		return domain.ErrInvalid
	}
	return s.repo.SetQuedulaVisibility(ctx, owner, id, visibility)
}
