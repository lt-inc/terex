package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestEntitiesToHTMLNestingAndUTF16(t *testing.T) {
	// "🔥" is two UTF-16 units: offsets after it must still land on the right characters.
	text := "🔥 Hot & new: read more"
	got := EntitiesToHTML(text, []Entity{
		{Type: "bold", Offset: 3, Length: 9},                                        // "Hot & new"
		{Type: "italic", Offset: 7, Length: 5},                                      // "& new" inside bold
		{Type: "text_link", Offset: 14, Length: 9, URL: "https://t.me/x/1?a=1&b=2"}, // "read more"
		{Type: "hashtag", Offset: 0, Length: 2},                                     // ignored type
	})
	want := `🔥 <b>Hot <i>&amp; new</i></b>: <a href="https://t.me/x/1?a=1&amp;b=2">read more</a>`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestEntitiesToHTMLOverlap(t *testing.T) {
	// bold "abcd", italic "cdef": not nested, so italic is closed and reopened around the bold end
	got := EntitiesToHTML("abcdef", []Entity{{Type: "bold", Offset: 0, Length: 4}, {Type: "italic", Offset: 2, Length: 4}})
	if got != "<b>ab<i>cd</i></b><i>ef</i>" {
		t.Fatalf("got %s", got)
	}
}

// The real advert templates sent to the bot convert to well-formed HTML that keeps every link.
func TestEntitiesToHTMLFixture(t *testing.T) {
	raw, err := os.ReadFile("../../../testdata/ad_templates_tg.json")
	if err != nil {
		t.Fatal(err)
	}
	var msgs []struct {
		Caption  string   `json:"caption"`
		Entities []Entity `json:"caption_entities"`
	}
	if err = json.Unmarshal(raw, &msgs); err != nil || len(msgs) != 7 {
		t.Fatalf("fixture: %v (%d messages)", err, len(msgs))
	}
	for i, m := range msgs {
		out := EntitiesToHTML(m.Caption, m.Entities)
		links := 0
		for _, e := range m.Entities {
			if e.Type == "text_link" {
				links++
			}
		}
		if n := strings.Count(out, "<a href="); n != links {
			t.Errorf("message %d: %d links in HTML, %d in entities", i, n, links)
		}
		if strings.Count(out, "<b>") != strings.Count(out, "</b>") || strings.Count(out, "<tg-spoiler>") != strings.Count(out, "</tg-spoiler>") {
			t.Errorf("message %d: unbalanced tags: %s", i, out)
		}
	}
	if !strings.Contains(EntitiesToHTML(msgs[3].Caption, msgs[3].Entities), `<tg-spoiler>Пересильд</tg-spoiler> <a href="https://t.me/zvezdniy_sliv/15">читать →</a>`) {
		t.Error("spoiler and link of the celebrity template are lost")
	}
}

func TestInviteLinksAndUpdates(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		calls = append(calls, method)
		switch method {
		case "createChatInviteLink":
			if body["chat_id"] != "@chan" || len([]rune(body["name"].(string))) > 32 {
				t.Errorf("bad request %v", body)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"invite_link":"https://t.me/+abc","name":"x"}}`))
		case "getUpdates":
			if body["offset"] != float64(7) || body["allowed_updates"].([]any)[0] != "chat_member" {
				t.Errorf("bad request %v", body)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":7,"chat_member":{"chat":{"id":-1001,"type":"channel","username":"chan"},"date":1,
"old_chat_member":{"status":"left","user":{"id":5}},"new_chat_member":{"status":"member","user":{"id":5}},"invite_link":{"invite_link":"https://t.me/+abc"}}}]}`))
		case "revokeChatInviteLink":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: INVITE_HASH_EXPIRED"}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	link, err := c.CreateInviteLink(context.Background(), "T", "@chan", strings.Repeat("я", 40))
	if err != nil || link.InviteLink != "https://t.me/+abc" {
		t.Fatalf("create: %v %+v", err, link)
	}
	ups, err := c.GetUpdates(context.Background(), "T", 7, []string{"chat_member", "message"})
	if err != nil || len(ups) != 1 || ups[0].ChatMember == nil || ups[0].ChatMember.InviteLink.InviteLink != "https://t.me/+abc" || ups[0].ChatMember.NewChatMember.User.ID != 5 {
		t.Fatalf("updates: %v %+v", err, ups)
	}
	err = c.RevokeInviteLink(context.Background(), "T", "@chan", "https://t.me/+abc")
	var tg *Error
	if err == nil || !strings.Contains(err.Error(), "INVITE_HASH_EXPIRED") || !asError(err, &tg) || !tg.Permanent() {
		t.Fatalf("revoke error: %v", err)
	}
	if BotID("123:abc") != "123" {
		t.Fatal("bot id")
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}
