package service

import (
	"errors"
	"strings"
	"testing"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/telegram"
)

const sampleTemplate = `🔥 <b>Только за эту неделю:</b>{{#news}}
{{num}} <a href="{{url}}">{{text}}</a>{{/news}}

👉 <a href="{{invite}}">ПОДПИСАТЬСЯ НА «{{channel}}»</a>`

func TestRenderAd(t *testing.T) {
	out, err := RenderAd(sampleTemplate, AdRender{
		Invite:  "https://t.me/+abc&x",
		Channel: "ИИ & практика",
		Items: []domain.AdItem{
			{URL: "https://t.me/AI_in_work/110", Text: "Anthropic &amp; IPO"},
			{URL: "https://t.me/AI_in_work/106", Text: "Кто? <tg-spoiler>Google</tg-spoiler>"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `🔥 <b>Только за эту неделю:</b>
1️⃣ <a href="https://t.me/AI_in_work/110">Anthropic &amp; IPO</a>
2️⃣ <a href="https://t.me/AI_in_work/106">Кто? <tg-spoiler>Google</tg-spoiler></a>

👉 <a href="https://t.me/+abc&amp;x">ПОДПИСАТЬСЯ НА «ИИ &amp; практика»</a>`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	if err := ValidateTelegramHTML(out); err != nil {
		t.Fatalf("rendered text is invalid: %v", err)
	}
}

func TestRenderAdRejectsBrokenTeaser(t *testing.T) {
	_, err := RenderAd(sampleTemplate, AdRender{Invite: "https://t.me/+a", Items: []domain.AdItem{{URL: "https://t.me/a/1", Text: "<b>open"}}})
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "news 1") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateAdTemplate(t *testing.T) {
	for _, ok := range []string{
		sampleTemplate,
		`Без новостей, только <a href="{{invite}}">ссылка</a>`,
		`<span class="tg-spoiler">x</span> <blockquote expandable>q</blockquote> <code class="language-go">c</code> &#128293; a &lt; b`,
	} {
		if err := ValidateAdTemplate(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"",
		"<b>unclosed",
		"<b>x</i>",
		"<div>x</div>",
		"a < b",
		"Tom & Jerry",
		`<a href="javascript:alert(1)">x</a>`,
		`<a href="{{channel}}">x</a>`,
		`<a href="{{invite}}" target="_blank">x</a>`,
		`<b class="x">x</b>`,
		"{{url}} outside the block",
		"{{#news}}{{text}}",
		"{{#news}}a{{/news}}{{#news}}b{{/news}}",
		"{{/news}}{{#news}}",
		"{{price}}",
	} {
		if err := ValidateAdTemplate(bad); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%q accepted (%v)", bad, err)
		}
	}
}

func TestCheckAdLength(t *testing.T) {
	text := "<b>" + strings.Repeat("я", 1024) + "</b> &amp;"
	if err := CheckAdLength(text, false); err != nil {
		t.Fatalf("a message of 1026 characters fits: %v", err)
	}
	if err := CheckAdLength(text, true); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("a caption of 1026 characters must be rejected")
	}
}

func TestTelegramPostURL(t *testing.T) {
	if got := TelegramPostURL("@AI_in_work", 110); got != "https://t.me/AI_in_work/110" {
		t.Error(got)
	}
	if got := TelegramPostURL("-1001234567890", 5); got != "https://t.me/c/1234567890/5" {
		t.Error(got)
	}
}

func TestClassifyMemberUpdate(t *testing.T) {
	yes, no := true, false
	st := func(status string, member *bool) telegram.MemberState {
		return telegram.MemberState{Status: status, IsMember: member}
	}
	cases := []struct {
		old, new telegram.MemberState
		want     memberChange
	}{
		{st("left", nil), st("member", nil), memberJoined},
		{st("kicked", nil), st("member", nil), memberJoined},
		{st("restricted", &no), st("restricted", &yes), memberJoined},
		{st("member", nil), st("left", nil), memberLeft},
		{st("member", nil), st("kicked", nil), memberLeft},
		{st("member", nil), st("administrator", nil), memberNone},
		{st("left", nil), st("kicked", nil), memberNone},
	}
	for i, c := range cases {
		if got := classifyMemberUpdate(telegram.ChatMemberUpdated{OldChatMember: c.old, NewChatMember: c.new}); got != c.want {
			t.Errorf("case %d: got %v want %v", i, got, c.want)
		}
	}
}

func TestCleanTeaser(t *testing.T) {
	if got := cleanTeaser(" Кто вышел замуж? <tg-spoiler>Решетова</tg-spoiler>\n"); got != "Кто вышел замуж? <tg-spoiler>Решетова</tg-spoiler>" {
		t.Error(got)
	}
	if got := cleanTeaser(`<i>Tom & Jerry</i> <a href="x">`); got != "Tom &amp; Jerry " {
		t.Errorf("broken markup must fall back to escaped text, got %q", got)
	}
}
