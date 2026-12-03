package service

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"terex/news-collector/internal/repository/discovery"
	"terex/news-collector/internal/repository/postgres"
)

const catalogProviderName = "Каталоги Terex"
const catalogRefresh = 15 * time.Minute

type catalogSearcher struct {
	store *postgres.Store
}

func (catalogSearcher) Name() string { return catalogProviderName }

func (p catalogSearcher) Search(ctx context.Context, phrase, language string) ([]discovery.Venue, int, error) {
	entries, err := p.store.SearchCatalog(ctx, phrase, language)
	if err != nil {
		return nil, 0, err
	}
	out := make([]discovery.Venue, 0, len(entries))
	for _, e := range entries {
		kind := e.Kind
		if kind == "" {
			kind = "candidate"
		}
		out = append(out, discovery.Venue{
			ID: e.TelegramID, Type: kind, Title: e.Title, Username: e.Ref, URL: e.SourceURL, Members: e.Members,
		})
	}
	return out, 0, nil
}

func (s *Service) WithCatalogSearch() {
	s.WithChatSearch(catalogSearcher{store: s.store})
}

func (s *Service) RunChatCatalog(ctx context.Context, client *http.Client, sources []discovery.CatalogSource) {
	if len(sources) == 0 {
		return
	}
	ticker := time.NewTicker(catalogRefresh)
	defer ticker.Stop()
	for {
		for _, source := range sources {
			if ctx.Err() != nil {
				return
			}
			readCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
			snapshot, err := discovery.FetchCatalog(readCtx, client, source)
			cancel()
			if err == nil {
				if len(snapshot.Entries) > 20000 {
					err = fmt.Errorf("catalog exceeds 20,000 entries")
				} else {
					writeCtx, closeWrite := context.WithTimeout(ctx, 20*time.Second)
					err = s.store.ReplaceCatalog(writeCtx, source.URL, snapshot.Entries, snapshot.Permissions)
					closeWrite()
				}
			}
			if err != nil && ctx.Err() == nil {
				s.log.Warn("chat catalog refresh failed", "format", source.Format, "err", err)
				errorCtx, closeError := context.WithTimeout(ctx, 3*time.Second)
				_ = s.store.CatalogRefreshError(errorCtx, source.URL, "Не удалось обновить источник.")
				closeError()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
