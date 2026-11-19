// Package terex submits finished videos to terex-main-be as ordinary jobs, so approval, the
// calendar and publishing (YouTube, TikTok) work exactly as for any other video.
package terex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL string // http://terex-be.admin.svc:8000
	HTTP    *http.Client
}

func New(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type Submission struct {
	VideoURL    string  // a link terex-gpu-be can download (presigned, internal)
	AccountIDs  []int64 // terex accounts of any platform
	ApproveMode string  // by_approve | auto_approve
	// StartAt is the publication time of every account; nil = as soon as the clip is approved.
	StartAt *time.Time
	// Title, Description and Hashtags become the clip's publication metadata.
	Title       string
	Description string
	Hashtags    []string
}

// target mirrors main-be domain.AccountTarget (start_at is UTC, no timezone guessing).
type target struct {
	AccountID       int64      `json:"account_id"`
	StartAt         *time.Time `json:"start_at"`
	IntervalSeconds int        `json:"interval_seconds"`
	Timezone        string     `json:"timezone"`
}

// card is the part of main-be domain.VideoCard that matters here. "whole" republishes the file as
// one clip: no transcription, no slicing; vertical/subtitles are off because the video has both.
type card struct {
	YoutubeURL        string   `json:"youtubeUrl"`
	MakeVertical      bool     `json:"makeVertical"`
	AddSubtitles      bool     `json:"addSubtitles"`
	SliceMode         string   `json:"sliceMode"`
	ApproveMode       string   `json:"approveMode"`
	YoutubeAccounts   []string `json:"youtubeAccounts"`
	TiktokAccounts    []string `json:"tiktokAccounts"`
	InstagramAccounts []string `json:"instagramAccounts"`
	Schedules         struct{} `json:"schedules"`
	Banners           []any    `json:"banners"`
	Targets           []target `json:"targets"`
	Title             string   `json:"title,omitempty"`
	Description       string   `json:"description,omitempty"`
	Hashtags          []string `json:"hashtags,omitempty"`
}

func buildCard(s Submission) card {
	mode := s.ApproveMode
	if mode != "auto_approve" {
		mode = "by_approve"
	}
	c := card{
		YoutubeURL: s.VideoURL, SliceMode: "whole", ApproveMode: mode,
		YoutubeAccounts: []string{}, TiktokAccounts: []string{}, InstagramAccounts: []string{}, Banners: []any{},
		Title: s.Title, Description: s.Description, Hashtags: s.Hashtags,
	}
	for _, id := range s.AccountIDs {
		var at *time.Time
		if s.StartAt != nil {
			t := s.StartAt.UTC()
			at = &t
		}
		c.Targets = append(c.Targets, target{AccountID: id, StartAt: at, Timezone: "UTC"})
	}
	return c
}

// CreateJob returns the id of the job created in terex.
func (c *Client) CreateJob(ctx context.Context, s Submission) (string, error) {
	if len(s.AccountIDs) == 0 {
		return "", fmt.Errorf("terex: no accounts to publish to")
	}
	body, _ := json.Marshal(buildCard(s))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/jobs", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("terex: create job: %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	var out struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.JobID == "" {
		return "", fmt.Errorf("terex: unexpected answer: %s", strings.TrimSpace(string(data)))
	}
	return out.JobID, nil
}
