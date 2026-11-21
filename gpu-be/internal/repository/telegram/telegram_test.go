package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"terex/gpu-be/internal/domain"
)

func TestChatRef(t *testing.T) {
	for in, want := range map[string]string{
		"@memes_raccoon":                "@memes_raccoon",
		"memes_raccoon":                 "@memes_raccoon",
		"https://t.me/memes_raccoon":    "@memes_raccoon",
		"t.me/memes_raccoon/15":         "@memes_raccoon",
		"https://t.me/c/1234567890/42":  "-1001234567890",
		"-1001234567890":                "-1001234567890",
		" https://telegram.me/abcd_ef ": "@abcd_ef",
	} {
		got, err := ChatRef(in)
		if err != nil || got != want {
			t.Errorf("ChatRef(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "https://t.me/+AbCdEf", "https://t.me/joinchat/xyz", "a b", "@ab"} {
		if _, err := ChatRef(in); err == nil {
			t.Errorf("ChatRef(%q) accepted", in)
		}
	}
}

func TestCaption(t *testing.T) {
	got := Caption("Енот украл пиццу", []string{"#shorts", "мемы", "#мемы", "енот"})
	if got != "Енот украл пиццу\n\n#мемы #енот" {
		t.Fatalf("caption = %q", got)
	}
	long := Caption(strings.Repeat("я", 2000), []string{"tag"})
	if n := len([]rune(long)); n > captionLimit || !strings.HasSuffix(long, "#tag") {
		t.Fatalf("long caption has %d runes: %q", n, long[len(long)-20:])
	}
}

// bot simulates the Bot API: the bot is an admin of -1001 and sendVideo answers with send.
func bot(t *testing.T, send http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			fmt.Fprint(w, `{"ok":true,"result":{"id":77}}`)
		case strings.HasSuffix(r.URL.Path, "/getChat"):
			fmt.Fprint(w, `{"ok":true,"result":{"id":-1001234567890,"title":"Мемный енот","username":"raccoon_memes","type":"channel"}}`)
		case strings.HasSuffix(r.URL.Path, "/getChatMember"):
			fmt.Fprint(w, `{"ok":true,"result":{"status":"administrator","can_post_messages":true}}`)
		case strings.HasSuffix(r.URL.Path, "/sendVideo"):
			send(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return New("123:SECRET", srv.URL, 0)
}

func clipFile(t *testing.T) string {
	f := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(f, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTransferPostsAndCheckpointsBeforeSending(t *testing.T) {
	var marked bool
	c := bot(t, func(w http.ResponseWriter, r *http.Request) {
		if !marked {
			t.Error("sendVideo started before the ambiguity checkpoint")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil || r.FormValue("chat_id") != "-1001234567890" || r.FormValue("caption") != "Енот" {
			t.Errorf("bad form: %v %q", err, r.FormValue("caption"))
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":15}}`)
	})
	p := c.Publisher("-1001234567890")
	if err := p.Validate(domain.PublicationMetadata{Title: "Енот"}); err != nil {
		t.Fatal(err)
	}
	s, err := p.Prepare(context.Background(), domain.PublicationMetadata{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	s, err = p.Transfer(context.Background(), clipFile(t), s, func(s domain.UploadSession) error {
		marked = marked || s.FinalRequestStarted
		return nil
	})
	if err != nil || s.VideoID != "15" {
		t.Fatalf("transfer = %+v, %v", s, err)
	}
	if u := p.RemoteURL(s.VideoID); u != "https://t.me/raccoon_memes/15" {
		t.Fatalf("url = %q", u)
	}
}

func TestTransferOutcomes(t *testing.T) {
	// Telegram answered with an error: nothing was posted, the worker may clear the marker.
	c := bot(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(429)
		fmt.Fprint(w, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 5","parameters":{"retry_after":5}}`)
	})
	p := c.Publisher("-1001234567890")
	_ = p.Validate(domain.PublicationMetadata{})
	_, err := p.Transfer(context.Background(), clipFile(t), domain.UploadSession{URI: "telegram:-1001234567890", Size: 5}, func(domain.UploadSession) error { return nil })
	var api *APIError
	var nd domain.UndeliveredError
	if !errors.As(err, &api) || !api.Retryable() || api.RetryAfter.Seconds() != 5 || !errors.As(err, &nd) {
		t.Fatalf("rate limit error = %v", err)
	}

	// The connection broke after the request started: the outcome is unknown.
	c = bot(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	})
	p = c.Publisher("-1001234567890")
	_ = p.Validate(domain.PublicationMetadata{})
	_, err = p.Transfer(context.Background(), clipFile(t), domain.UploadSession{URI: "telegram:-1001234567890", Size: 5}, func(domain.UploadSession) error { return nil })
	if !errors.Is(err, domain.ErrUploadUncertain) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("broken connection error = %v", err)
	}

	// A resumed attempt after a started request never sends again.
	_, err = p.Transfer(context.Background(), clipFile(t), domain.UploadSession{URI: "telegram:-1001234567890", Size: 5, FinalRequestStarted: true}, func(domain.UploadSession) error { return nil })
	if !errors.Is(err, domain.ErrUploadUncertain) {
		t.Fatalf("resume error = %v", err)
	}
}

func TestPrepareRejectsOversizedClip(t *testing.T) {
	p := New("t", "http://unused", 10).Publisher("-1001234567890")
	_, err := p.Prepare(context.Background(), domain.PublicationMetadata{}, 11)
	var api *APIError
	if !errors.As(err, &api) || api.Retryable() {
		t.Fatalf("oversized clip error = %v", err)
	}
}
