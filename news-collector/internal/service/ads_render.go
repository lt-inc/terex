package service

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"terex/news-collector/internal/domain"
)

// Ad templates and ad texts are Telegram HTML written by people (or a teaser from the model). They are
// checked against the subset Telegram accepts, so a typo is reported in the panel instead of making
// sendMessage fail later.

var adTags = map[string]bool{
	"b": true, "strong": true, "i": true, "em": true, "u": true, "ins": true, "s": true, "strike": true, "del": true,
	"a": true, "code": true, "pre": true, "blockquote": true, "tg-spoiler": true, "span": true,
}

var (
	tagToken    = regexp.MustCompile(`^<(/?)([a-z][a-z0-9-]*)((?:\s+[a-z-]+(?:="[^"<>]*")?)*)\s*>`)
	attrToken   = regexp.MustCompile(`\s+([a-z-]+)(?:="([^"<>]*)")?`)
	entityToken = regexp.MustCompile(`^&(?:lt|gt|amp|quot|#[0-9]{1,7}|#x[0-9a-fA-F]{1,6});`)
	placeholder = regexp.MustCompile(`\{\{\s*([#/]?[a-z]+)\s*\}\}`)
)

// ValidateTelegramHTML reports the first problem that would make Telegram reject the text.
func ValidateTelegramHTML(s string) error {
	var stack []string
	for i := 0; i < len(s); {
		switch s[i] {
		case '<':
			m := tagToken.FindStringSubmatch(s[i:])
			if m == nil {
				return fmt.Errorf("unexpected \"<\" near %q: write &lt; for a literal sign", snippet(s, i))
			}
			closing, name, attrs := m[1] == "/", m[2], m[3]
			if !adTags[name] {
				return fmt.Errorf("tag <%s> is not supported by Telegram", name)
			}
			if closing {
				if attrs != "" {
					return fmt.Errorf("closing tag </%s> cannot have attributes", name)
				}
				if len(stack) == 0 || stack[len(stack)-1] != name {
					return fmt.Errorf("tag </%s> does not match an open tag", name)
				}
				stack = stack[:len(stack)-1]
			} else {
				if err := checkAttrs(name, attrs); err != nil {
					return err
				}
				stack = append(stack, name)
			}
			i += len(m[0])
		case '>':
			return fmt.Errorf("unexpected \">\" near %q: write &gt; for a literal sign", snippet(s, i))
		case '&':
			m := entityToken.FindString(s[i:])
			if m == "" {
				return fmt.Errorf("unexpected \"&\" near %q: write &amp; for a literal sign", snippet(s, i))
			}
			i += len(m)
		default:
			i++
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("tag <%s> is not closed", stack[len(stack)-1])
	}
	return nil
}

func checkAttrs(tag, attrs string) error {
	seen := map[string]string{}
	for _, m := range attrToken.FindAllStringSubmatch(attrs, -1) {
		seen[m[1]] = m[2]
	}
	switch tag {
	case "a":
		href, ok := seen["href"]
		if !ok || len(seen) != 1 {
			return fmt.Errorf("a link needs exactly one attribute, href")
		}
		return checkHref(html.UnescapeString(href))
	case "span":
		if len(seen) != 1 || seen["class"] != "tg-spoiler" {
			return fmt.Errorf(`only <span class="tg-spoiler"> is supported`)
		}
	case "blockquote":
		if _, ok := seen["expandable"]; len(seen) > 1 || (len(seen) == 1 && !ok) {
			return fmt.Errorf("blockquote supports only the expandable attribute")
		}
	case "code":
		if c, ok := seen["class"]; len(seen) > 1 || (ok && !strings.HasPrefix(c, "language-")) {
			return fmt.Errorf(`code supports only class="language-…"`)
		}
	default:
		if len(seen) > 0 {
			return fmt.Errorf("tag <%s> cannot have attributes", tag)
		}
	}
	return nil
}

// checkHref accepts web and tg:// links and, inside templates, a link placeholder.
func checkHref(href string) error {
	if p := placeholder.FindStringSubmatch(href); p != nil && p[0] == strings.TrimSpace(href) {
		if p[1] == "invite" || p[1] == "url" {
			return nil
		}
		return fmt.Errorf("{{%s}} cannot be used as a link", p[1])
	}
	u, err := url.Parse(href)
	if err != nil || !(((u.Scheme == "http" || u.Scheme == "https") && u.Host != "") || u.Scheme == "tg") {
		return fmt.Errorf("link %q must start with https:// or tg://", snippet(href, 0))
	}
	return nil
}

func snippet(s string, i int) string {
	r := []rune(s[i:])
	if len(r) > 24 {
		r = r[:24]
	}
	return string(r)
}

// AdRender is the data a template is filled with.
type AdRender struct {
	Invite  string
	Channel string
	Items   []domain.AdItem
}

const (
	newsOpen  = "{{#news}}"
	newsClose = "{{/news}}"
	// previewInvite stands in for the invite link before it exists.
	previewInvite = "https://t.me/+preview"
)

var numberEmoji = []string{"0️⃣", "1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣", "9️⃣", "🔟"}

// ValidateAdTemplate checks the template's markup and placeholders without data.
func ValidateAdTemplate(body string) error {
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("%w: the template text is empty", domain.ErrInvalid)
	}
	if strings.Count(body, newsOpen) > 1 || strings.Count(body, newsOpen) != strings.Count(body, newsClose) {
		return fmt.Errorf("%w: use at most one {{#news}}…{{/news}} block", domain.ErrInvalid)
	}
	if i, j := strings.Index(body, newsOpen), strings.Index(body, newsClose); i > j {
		return fmt.Errorf("%w: {{/news}} comes before {{#news}}", domain.ErrInvalid)
	}
	inside := false
	for _, m := range placeholder.FindAllStringSubmatch(body, -1) {
		switch m[1] {
		case "#news":
			inside = true
		case "/news":
			inside = false
		case "invite", "channel":
		case "n", "num", "url", "text":
			if !inside {
				return fmt.Errorf("%w: {{%s}} works only inside {{#news}}…{{/news}}", domain.ErrInvalid, m[1])
			}
		default:
			return fmt.Errorf("%w: unknown placeholder {{%s}}", domain.ErrInvalid, m[1])
		}
	}
	sample := placeholder.ReplaceAllStringFunc(body, func(m string) string {
		switch placeholder.FindStringSubmatch(m)[1] {
		case "invite", "url":
			return "https://t.me/x"
		case "#news", "/news":
			return ""
		}
		return "x"
	})
	if err := ValidateTelegramHTML(sample); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalid, err)
	}
	return nil
}

// RenderAd fills a template. The news block is repeated once per item; teasers are inline HTML and are
// validated, everything else is escaped.
func RenderAd(body string, d AdRender) (string, error) {
	if err := ValidateAdTemplate(body); err != nil {
		return "", err
	}
	for i, it := range d.Items {
		if err := ValidateTelegramHTML(it.Text); err != nil {
			return "", fmt.Errorf("%w: news %d: %v", domain.ErrInvalid, i+1, err)
		}
	}
	if i := strings.Index(body, newsOpen); i >= 0 {
		j := strings.Index(body, newsClose)
		inner := body[i+len(newsOpen) : j]
		var b strings.Builder
		for k, it := range d.Items {
			num := strconv.Itoa(k + 1)
			if k+1 < len(numberEmoji) {
				num = numberEmoji[k+1]
			}
			b.WriteString(placeholder.ReplaceAllStringFunc(inner, func(m string) string {
				switch placeholder.FindStringSubmatch(m)[1] {
				case "n":
					return strconv.Itoa(k + 1)
				case "num":
					return num
				case "url":
					return html.EscapeString(it.URL)
				case "text":
					return it.Text
				}
				return m
			}))
		}
		body = body[:i] + b.String() + body[j+len(newsClose):]
	}
	out := placeholder.ReplaceAllStringFunc(body, func(m string) string {
		switch placeholder.FindStringSubmatch(m)[1] {
		case "invite":
			return html.EscapeString(d.Invite)
		case "channel":
			return html.EscapeString(d.Channel)
		}
		return m
	})
	return strings.TrimSpace(out), nil
}

// CheckAdLength enforces Telegram's limit on visible characters: a photo caption or a text message.
func CheckAdLength(htmlText string, withImage bool) error {
	limit := telegramLimit
	what := "a message"
	if withImage {
		limit, what = captionLimit, "a photo caption"
	}
	if n := plainLength(htmlText); n > limit {
		return fmt.Errorf("%w: the text has %d characters, %s allows %d", domain.ErrInvalid, n, what, limit)
	}
	return nil
}

// TelegramPostURL links to a channel message; private channels use the t.me/c/ form.
func TelegramPostURL(chatID string, messageID int64) string {
	if name, ok := strings.CutPrefix(chatID, "@"); ok {
		return "https://t.me/" + name + "/" + strconv.FormatInt(messageID, 10)
	}
	id := strings.TrimPrefix(chatID, "-100")
	return "https://t.me/c/" + id + "/" + strconv.FormatInt(messageID, 10)
}
