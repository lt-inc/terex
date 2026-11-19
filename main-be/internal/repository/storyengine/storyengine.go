// Package storyengine is main-be's client of the internal story-engine for what main-be itself needs
// (the panel's own calls go through the /api/story proxy).
package storyengine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"terex/proto/llmctl"
)

type Client struct {
	URL, Token string
	HTTP       *http.Client
}

func New(url, token string) *Client {
	return &Client{URL: strings.TrimRight(url, "/"), Token: token, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// LLMStatus is story-engine's provider keys, env defaults and OpenRouter key spend (AI tab, scope stories).
func (c *Client) LLMStatus(ctx context.Context) (*llmctl.Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/llm/status", nil)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("story engine is unavailable")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("story engine: HTTP %d", res.StatusCode)
	}
	var st llmctl.Status
	if err := json.Unmarshal(body, &st); err != nil {
		return nil, fmt.Errorf("story engine: bad llm status: %w", err)
	}
	return &st, nil
}
