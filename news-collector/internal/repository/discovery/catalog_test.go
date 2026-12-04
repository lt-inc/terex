package discovery

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type catalogTransport func(*http.Request) (*http.Response, error)

func (f catalogTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCatalogCannotGrantFromHTMLOrUntrustedJSON(t *testing.T) {
	ctx := context.Background()
	client := &http.Client{Transport: catalogTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "catalog.example" {
			t.Fatalf("crawler left the allowed host: %v", req.URL)
		}
		var payload string
		switch req.URL.Path {
		case "/robots.txt":
			payload = "User-agent: *\nDisallow: /communities/private\n"
		case "/communities/":
			payload = `<a href="/communities/private">Private</a>
<a href="https://t.me/FreeExample" data-kind="group" data-members="178">Example Group</a>
<a href="https://elsewhere.example/">External</a>`
		default:
			t.Fatalf("crawler fetched a disallowed path: %v", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	source := CatalogSource{URL: "https://catalog.example/communities/", Format: "html", MaxPages: 8}
	got, err := FetchCatalog(ctx, client, source)
	if err != nil || len(got.Entries) != 1 || got.Entries[0].Ref != "@freeexample" ||
		got.Entries[0].Members != 178 || len(got.Permissions) != 0 {
		t.Fatalf("unexpected catalog: %+v, %v", got, err)
	}

	src := CatalogSource{URL: "https://catalog.example/approved.json", Format: "json"}
	now := time.Now().UTC()
	rows := []catalogRow{{Ref: "@freeexample", Kind: "group", Members: 178, TelegramID: 456}}
	grants := []catalogGrant{{Ref: "@freeexample", TelegramID: 456, ChannelID: 3,
		RulesURL: "https://catalog.example/rules", AllowText: true, ValidFrom: now, ExpiresAt: now.Add(time.Hour)}}
	if n := len(makeSnapshot(rows, grants, src, src.URL).Permissions); n != 0 {
		t.Fatal("an untrusted JSON source cannot grant permission")
	}
	src.PlacementAuthority = true
	if n := len(makeSnapshot(rows, grants, src, src.URL).Permissions); n != 1 {
		t.Fatal("trusted explicit permission did not survive parsing")
	}
	grants[0].TelegramID++
	if n := len(makeSnapshot(rows, grants, src, src.URL).Permissions); n != 0 {
		t.Fatal("a permission with a different group identity was accepted")
	}
}
