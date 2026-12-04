package discovery

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGitHubDiscoveryKeepsLicensedCatalogsOnRateLimit(t *testing.T) {
	readme := base64.StdEncoding.EncodeToString([]byte("- https://t.me/one_chat\n- https://t.me/two_chat\n- https://t.me/three_chat\n- https://t.me/ONE_CHAT"))
	searches := 0
	client := &http.Client{Transport: catalogTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		var payload string
		status := http.StatusOK
		switch req.URL.Path {
		case "/search/repositories":
			searches++
			payload = `{"items":[{"full_name":"sample/public-list","license":{"spdx_id":"MIT"}},
			 {"full_name":"sample/unlicensed"},{"full_name":"sample/private","private":true,"license":{"spdx_id":"MIT"}}]}`
			if searches == 2 {
				status = http.StatusTooManyRequests
			}
		case "/repos/sample/public-list/readme":
			payload = fmt.Sprintf(`{"name":"README.md","encoding":"base64","content":%q}`, readme)
		default:
			t.Fatalf("unexpected request: %s", req.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	got, err := DiscoverGitHubCatalogs(context.Background(), client, GitHubCatalogQueries("нейросети"), 1)
	if !errors.Is(err, errGitHubRateLimited) || len(got) != 1 || got[0].URL != "https://github.com/sample/public-list" ||
		got[0].License != "MIT" || len(got[0].Entries) != 3 {
		t.Fatalf("unexpected GitHub discovery: %+v, %v", got, err)
	}
	for _, entry := range got[0].Entries {
		if entry.SourceURL != got[0].URL || entry.TelegramID != 0 || entry.Kind != "" || entry.Members != 0 {
			t.Fatalf("unexpected Telegram metadata for a link: %+v", entry)
		}
	}
}
