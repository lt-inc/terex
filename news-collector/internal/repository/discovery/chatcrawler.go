package discovery

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Venue struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Username string `json:"username"`
	URL      string `json:"url"`
	Members  int64  `json:"subscribers"`
}

type Searcher interface {
	Name() string
	Search(context.Context, string, string) ([]Venue, int, error)
}

type RateLimit struct{ Until time.Time }

func (r *RateLimit) Error() string { return "search provider quota exhausted" }

type ChatCrawler struct {
	client   *http.Client
	endpoint string
}

func NewChatCrawler() *ChatCrawler {
	return &ChatCrawler{endpoint: "https://chatcrawler.app/mcp", client: &http.Client{
		Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (*ChatCrawler) Name() string { return "ChatCrawler" }

type rpc struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcResponse struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func rateLimit(retryAfter string) *RateLimit {
	if seconds, err := strconv.Atoi(retryAfter); err == nil && seconds > 0 && seconds <= 86400 {
		return &RateLimit{Until: time.Now().Add(time.Duration(seconds) * time.Second)}
	}
	if at, err := http.ParseTime(retryAfter); err == nil && at.After(time.Now()) {
		return &RateLimit{Until: at}
	}
	return &RateLimit{Until: time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)}
}

func isQuota(message string) bool {
	m := strings.ToLower(message)
	return strings.Contains(m, "rate limit") || strings.Contains(m, "daily limit") ||
		strings.Contains(m, "quota") || strings.Contains(m, "too many requests")
}

func (c *ChatCrawler) call(ctx context.Context, session, version string, msg rpc) (json.RawMessage, string, error) {
	msg.JSONRPC = "2.0"
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	if version != "" {
		req.Header.Set("Mcp-Protocol-Version", version)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("ChatCrawler connection: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, "", rateLimit(res.Header.Get("Retry-After"))
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, "", fmt.Errorf("ChatCrawler returned HTTP %d", res.StatusCode)
	}
	sid := res.Header.Get("Mcp-Session-Id")
	if msg.ID == 0 {
		return nil, sid, nil
	}
	body := io.LimitReader(res.Body, 512<<10)
	var result rpcResponse
	if strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(body)
		sc.Buffer(make([]byte, 4096), 512<<10)
		for sc.Scan() {
			line := sc.Bytes()
			if !bytes.HasPrefix(line, []byte("data:")) {
				continue
			}
			var item rpcResponse
			if json.Unmarshal(bytes.TrimSpace(line[5:]), &item) == nil && item.ID == msg.ID {
				result = item
				break
			}
		}
		if err = sc.Err(); err != nil {
			return nil, "", err
		}
	} else if err = json.NewDecoder(body).Decode(&result); err != nil {
		return nil, "", errors.New("invalid ChatCrawler response")
	}
	if result.Error != nil {
		if isQuota(result.Error.Message) {
			return nil, "", rateLimit(res.Header.Get("Retry-After"))
		}
		return nil, "", errors.New("ChatCrawler could not complete the request")
	}
	if result.ID != msg.ID || len(result.Result) == 0 {
		return nil, "", errors.New("missing ChatCrawler result")
	}
	return result.Result, sid, nil
}

func (c *ChatCrawler) Search(ctx context.Context, query, language string) ([]Venue, int, error) {
	const version = "2025-03-26"
	data, sid, err := c.call(ctx, "", "", rpc{ID: 1, Method: "initialize", Params: map[string]any{
		"protocolVersion": version, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "Terex", "version": "1"},
	}})
	if err != nil {
		return nil, 0, err
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(data, &init) != nil || init.ProtocolVersion == "" {
		return nil, 0, errors.New("invalid ChatCrawler protocol negotiation")
	}
	if _, _, err = c.call(ctx, sid, init.ProtocolVersion, rpc{Method: "notifications/initialized", Params: map[string]any{}}); err != nil {
		return nil, 0, err
	}
	const pageSize, maxPages = 30, 3
	var venues []Venue
	for page := 0; page < maxPages; page++ {
		data, _, err = c.call(ctx, sid, init.ProtocolVersion, rpc{ID: 2 + page, Method: "tools/call", Params: map[string]any{
			"name": "find_venues", "arguments": map[string]any{"query": query, "type": "group", "language": language, "lang": "ru", "limit": pageSize, "page": page, "sort": "relevance"},
		}})
		if err != nil {
			return venues, page + 1, err
		}
		items, err := parseVenues(data)
		if err != nil {
			return venues, page + 1, err
		}
		venues = append(venues, items...)
		if len(items) < pageSize {
			return venues, page + 1, nil
		}
	}
	return venues, maxPages, nil
}

func parseVenues(data json.RawMessage) ([]Venue, error) {
	var response struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct {
			Type string
			Text string
		} `json:"content"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, errors.New("invalid ChatCrawler search result")
	}
	if response.IsError {
		for _, c := range response.Content {
			if isQuota(c.Text) {
				return nil, rateLimit("")
			}
		}
		return nil, errors.New("ChatCrawler search failed")
	}
	raw := response.Structured
	if len(raw) == 0 && len(response.Content) > 0 && response.Content[0].Type == "text" {
		raw = []byte(response.Content[0].Text)
	}
	var found struct {
		Results *[]Venue `json:"results"`
	}
	if json.Unmarshal(raw, &found) != nil || found.Results == nil {
		return nil, errors.New("ChatCrawler did not return a group list")
	}
	return *found.Results, nil
}
