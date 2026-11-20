// Package quedula is main-be's client of the Quedula backend (naeb-be) for the panel's AI tab, scope
// quedula. The provider/model choice lives in Quedula (like news in news-collector); this client only
// proxies it over the cluster-internal port, which is never routed through the ingress, so there is no
// token.
package quedula

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"terex/main-be/internal/domain"
	"terex/proto/llmctl"
)

type Client struct {
	URL  string
	HTTP *http.Client
}

func New(baseURL string) *Client {
	return &Client{URL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// Overview is the scope as Quedula reports it: stored choice, effective settings, keys and defaults.
func (c *Client) Overview(ctx context.Context) (*llmctl.Overview, error) {
	var out llmctl.Overview
	if err := c.do(ctx, http.MethodGet, "/internal/llm", nil, &out); err != nil {
		return nil, err
	}
	if out.Scope == "" {
		out.Scope = llmctl.ScopeQuedula
	}
	return &out, nil
}

// Save stores a new choice. Quedula answers 422 for invalid input; that becomes domain.ErrInvalid so the
// panel shows the message.
func (c *Client) Save(ctx context.Context, in llmctl.Settings) (*llmctl.Overview, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var out llmctl.Overview
	if err := c.do(ctx, http.MethodPut, "/internal/llm", body, &out); err != nil {
		return nil, err
	}
	if out.Scope == "" {
		out.Scope = llmctl.ScopeQuedula
	}
	return &out, nil
}

func (c *Client) Usage(ctx context.Context, days int) (*llmctl.UsageReport, error) {
	var out llmctl.UsageReport
	q := url.Values{"days": {strconv.Itoa(days)}}
	if err := c.do(ctx, http.MethodGet, "/internal/llm/usage?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("quedula is unavailable")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	switch {
	case res.StatusCode == http.StatusUnprocessableEntity || res.StatusCode == http.StatusBadRequest:
		var e struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Detail == "" {
			e.Detail = "invalid llm settings"
		}
		return fmt.Errorf("%w: %s", domain.ErrInvalid, e.Detail)
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("quedula: HTTP %d", res.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("quedula: bad response: %w", err)
	}
	return nil
}
