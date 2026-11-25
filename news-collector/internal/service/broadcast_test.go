package service

import (
	"strings"
	"testing"
)

func TestNormalizeChatRef(t *testing.T) {
	ok := map[string]string{
		"@my_chat":                      "@my_chat",
		"my_chat":                       "@my_chat",
		"t.me/my_chat":                  "@my_chat",
		"https://t.me/my_chat":          "@my_chat",
		"https://t.me/my_chat/123":      "@my_chat",
		"https://t.me/my_chat?start=1":  "@my_chat",
		"  @Chat_Name1  ":               "@Chat_Name1",
		"t.me/+AbCdEfGhIjKlMn":          "https://t.me/+AbCdEfGhIjKlMn",
		"https://t.me/+AbCdEfGhIjKlMn":  "https://t.me/+AbCdEfGhIjKlMn",
		"t.me/joinchat/AbCdEfGhIjKlMn1": "https://t.me/joinchat/AbCdEfGhIjKlMn1",
	}
	for in, want := range ok {
		got, err := NormalizeChatRef(in)
		if err != nil || got != want {
			t.Errorf("NormalizeChatRef(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "   ", "@ab", "a b", "https://example.com/chat", "t.me/+x", "@1chat"} {
		if got, err := NormalizeChatRef(in); err == nil {
			t.Errorf("NormalizeChatRef(%q) = %q, want an error", in, got)
		}
	}
}

func TestNormalizeKeywords(t *testing.T) {
	got, err := NormalizeKeywords([]string{" #реклама ", "", "Реклама", "#реклама", "  продам   гараж "})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "#реклама|Реклама|продам гараж" {
		t.Errorf("got %q", got)
	}
	if _, err = NormalizeKeywords([]string{strings.Repeat("я", maxKeywordLen+1)}); err == nil {
		t.Error("a long keyword must be refused")
	}
	many := make([]string, maxKeywords+1)
	for i := range many {
		many[i] = "k" + strings.Repeat("x", i)
	}
	if _, err = NormalizeKeywords(many); err == nil {
		t.Error("too many keywords must be refused")
	}
}

func TestComposeBroadcastText(t *testing.T) {
	const ad = `<b>Новости</b>\nПодписывайся: <a href="https://t.me/+ADVERT">канал</a>`
	// the link is swapped for the send's own one
	got := ComposeBroadcastText(ad, "https://t.me/+ADVERT", "https://t.me/+SEND", nil)
	if strings.Contains(got, "ADVERT") || !strings.Contains(got, "+SEND") {
		t.Errorf("invite not replaced: %s", got)
	}
	// missing keywords are appended, present ones (any case, also inside markup) are not
	got = ComposeBroadcastText(ad, "", "", []string{"#реклама", "новости", "A&B"})
	if !strings.HasSuffix(got, "\n\n#реклама A&amp;B") {
		t.Errorf("keywords: %q", got)
	}
	if strings.Count(strings.ToLower(got), "новости") != 1 {
		t.Errorf("a keyword already in the text was repeated: %q", got)
	}
	// nothing missing: the text is untouched
	if got = ComposeBroadcastText(ad, "", "", []string{"КАНАЛ"}); got != ad {
		t.Errorf("text changed without need: %q", got)
	}
}
