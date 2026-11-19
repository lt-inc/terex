package telegram

import (
	"html"
	"sort"
	"strings"
	"unicode/utf16"
)

// Entity is a formatting span of a message; offsets and lengths count UTF-16 code units.
type Entity struct {
	Type     string `json:"type"`
	Offset   int    `json:"offset"`
	Length   int    `json:"length"`
	URL      string `json:"url,omitempty"`
	Language string `json:"language,omitempty"`
}

// entityTags maps entity types to Telegram HTML; types missing here (mentions, hashtags, cashtags,
// plain URLs) are recognised by Telegram on its own and stay plain text.
func entityTags(e Entity) (open, close string, ok bool) {
	switch e.Type {
	case "bold":
		return "<b>", "</b>", true
	case "italic":
		return "<i>", "</i>", true
	case "underline":
		return "<u>", "</u>", true
	case "strikethrough":
		return "<s>", "</s>", true
	case "spoiler":
		return "<tg-spoiler>", "</tg-spoiler>", true
	case "code":
		return "<code>", "</code>", true
	case "pre":
		return "<pre>", "</pre>", true
	case "blockquote":
		return "<blockquote>", "</blockquote>", true
	case "expandable_blockquote":
		return "<blockquote expandable>", "</blockquote>", true
	case "text_link":
		if e.URL == "" {
			return "", "", false
		}
		return `<a href="` + html.EscapeString(e.URL) + `">`, "</a>", true
	}
	return "", "", false
}

// EntitiesToHTML turns a message text with its entities into Telegram HTML. Overlapping spans that
// are not nested are closed and reopened around each other, so the result is always well-formed.
func EntitiesToHTML(text string, entities []Entity) string {
	units := utf16.Encode([]rune(text))
	type span struct {
		Entity
		open, close string
		end         int
	}
	var spans []span
	for _, e := range entities {
		open, cl, ok := entityTags(e)
		if !ok || e.Length <= 0 || e.Offset < 0 || e.Offset+e.Length > len(units) {
			continue
		}
		spans = append(spans, span{Entity: e, open: open, close: cl, end: e.Offset + e.Length})
	}
	// Outer spans first: earlier start, then longer.
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].Offset != spans[j].Offset {
			return spans[i].Offset < spans[j].Offset
		}
		return spans[i].end > spans[j].end
	})
	var b strings.Builder
	var stack []int // indexes into spans
	next := 0
	write := func(from, to int) {
		if from < to {
			b.WriteString(html.EscapeString(string(utf16.Decode(units[from:to]))))
		}
	}
	pos := 0
	for pos <= len(units) {
		// close spans that end here (innermost first); reopen any that were closed only to get at them
		for {
			at := -1
			for i := len(stack) - 1; i >= 0; i-- {
				if spans[stack[i]].end == pos {
					at = i
					break
				}
			}
			if at < 0 {
				break
			}
			reopen := append([]int(nil), stack[at+1:]...)
			for i := len(stack) - 1; i >= at; i-- {
				b.WriteString(spans[stack[i]].close)
			}
			stack = stack[:at]
			for _, k := range reopen {
				b.WriteString(spans[k].open)
				stack = append(stack, k)
			}
		}
		for next < len(spans) && spans[next].Offset == pos {
			b.WriteString(spans[next].open)
			stack = append(stack, next)
			next++
		}
		if pos == len(units) {
			break
		}
		// write text up to the next boundary
		stop := len(units)
		if next < len(spans) && spans[next].Offset < stop {
			stop = spans[next].Offset
		}
		for _, k := range stack {
			if spans[k].end < stop {
				stop = spans[k].end
			}
		}
		write(pos, stop)
		pos = stop
	}
	return b.String()
}
