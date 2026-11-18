// Package terex submits finished videos to terex-main-be as ordinary jobs, so approval, the
// calendar and YouTube publishing work exactly as for any other video.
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

// Schedule mirrors main-be domain.PublishSchedule: first publication at Date+Time, then every Step minutes.
type Schedule struct {
	Date string `json:"date"`
	Time string `json:"time"`
	Step int    `json:"step"`
}

type Submission struct {
	VideoURL      string   // a link terex-gpu-be can download (presigned, internal)
	Accounts      []string // YouTube account names as shown in terex
	ApproveMode   string   // by_approve | auto_approve
	PublishAt     *time.Time
	DurationLimit int // minVideoDuration: larger than the video, so "full" mode keeps it whole
}

// card is the part of main-be domain.VideoCard that matters here.
type card struct {
	YoutubeURL        string              `json:"youtubeUrl"`
	MakeVertical      bool                `json:"makeVertical"`
	AddSubtitles      bool                `json:"addSubtitles"`
	SliceMode         string              `json:"sliceMode"`
	MinVideoDuration  int                 `json:"minVideoDuration"`
	ApproveMode       string              `json:"approveMode"`
	YoutubeAccounts   []string            `json:"youtubeAccounts"`
	TiktokAccounts    []string            `json:"tiktokAccounts"`
	InstagramAccounts []string            `json:"instagramAccounts"`
	Schedules         map[string]Schedule `json:"schedules"`
	Banners           []any               `json:"banners"`
	Targets           []any               `json:"targets"`
}

func buildCard(s Submission) card {
	mode := s.ApproveMode
	if mode != "auto_approve" {
		mode = "by_approve"
	}
	limit := s.DurationLimit
	if limit <= 0 {
		limit = 240
	}
	c := card{
		YoutubeURL: s.VideoURL, MakeVertical: false, AddSubtitles: false, SliceMode: "full", MinVideoDuration: limit,
		ApproveMode: mode, YoutubeAccounts: s.Accounts, TiktokAccounts: []string{}, InstagramAccounts: []string{},
		Schedules: map[string]Schedule{}, Banners: []any{}, Targets: []any{},
	}
	if s.PublishAt != nil {
		t := s.PublishAt.UTC()
		c.Schedules["youtube"] = Schedule{Date: t.Format("2006-01-02"), Time: t.Format("15:04"), Step: 0}
	}
	return c
}

// CreateJob returns the id of the job created in terex.
func (c *Client) CreateJob(ctx context.Context, s Submission) (string, error) {
	if len(s.Accounts) == 0 {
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
