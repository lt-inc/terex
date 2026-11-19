// Package tts is a client for the terex-tts service.
package tts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"terex/story-engine/internal/cache"
)

type Client struct {
	URL  string
	HTTP *http.Client
	// CacheDir, when set, stores audio by request hash so re-rendering a script is free.
	CacheDir string
}

type Request struct {
	Text       string `json:"text"`
	Voice      string `json:"voice"`
	SampleRate int    `json:"sample_rate"`
	Rate       string `json:"rate,omitempty"`
	Seed       *int   `json:"seed,omitempty"`
}

func New(url, cacheDir string) *Client {
	return &Client{URL: url, CacheDir: cacheDir, HTTP: &http.Client{Timeout: 3 * time.Minute}}
}

// Synthesize returns the path of a wav file with the narration.
func (c *Client) Synthesize(ctx context.Context, r Request) (string, error) {
	if r.SampleRate == 0 {
		r.SampleRate = 48000
	}
	body, _ := json.Marshal(r)
	sum := sha256.Sum256(body)
	path := ""
	if c.CacheDir != "" {
		if err := os.MkdirAll(c.CacheDir, 0o755); err != nil {
			return "", err
		}
		path = filepath.Join(c.CacheDir, hex.EncodeToString(sum[:8])+".wav")
		if _, err := os.Stat(path); err == nil {
			cache.Touch(path)
			return path, nil
		}
	}
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Duration(attempt) * 2 * time.Second):
			}
		}
		data, err := c.once(ctx, body)
		if err == nil {
			if path == "" {
				f, e := os.CreateTemp("", "tts-*.wav")
				if e != nil {
					return "", e
				}
				path = f.Name()
				f.Close()
			}
			return path, os.WriteFile(path, data, 0o644)
		}
		last = err
	}
	return "", last
}

func (c *Client) once(ctx context.Context, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/synthesize", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tts: %s: %s", resp.Status, bytes.TrimSpace(data))
	}
	return data, nil
}
