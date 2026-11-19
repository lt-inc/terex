package engine

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"terex/proto/publicationmetadata"
	"terex/story-engine/internal/produce"
	"terex/story-engine/internal/terex"
)

// PublishRequest hands the finished video to terex: one job, one clip, one publication per account.
type PublishRequest struct {
	AccountIDs  []int64    `json:"account_ids"`
	ApproveMode string     `json:"approve_mode"`       // by_approve | auto_approve
	StartAt     *time.Time `json:"start_at,omitempty"` // nil = as soon as the clip is approved
}

// Publish sends a rendered story to terex from the panel. An account the story already went to is
// refused: terex would upload the same video twice.
func (e *Engine) Publish(ctx context.Context, id string, req PublishRequest) (Story, error) {
	if e.Terex == nil {
		return Story{}, fmt.Errorf("%w: TEREX_URL is not configured", ErrInvalid)
	}
	e.pub.Lock()
	defer e.pub.Unlock()
	s, ok := e.Get(id)
	if !ok {
		return Story{}, fmt.Errorf("%w: story %q", ErrNotFound, id)
	}
	if s.Status != StatusRendered && s.Status != StatusSubmitted || s.VideoKey == "" {
		return s, fmt.Errorf("%w: the video is not ready (story is %s)", ErrInvalid, s.Status)
	}
	ids, err := normalizeAccounts(req.AccountIDs)
	if err != nil {
		return s, err
	}
	if len(ids) == 0 {
		return s, fmt.Errorf("%w: choose at least one account", ErrInvalid)
	}
	req.AccountIDs = ids
	switch req.ApproveMode {
	case "":
		req.ApproveMode = "by_approve"
	case "by_approve", "auto_approve":
	default:
		return s, fmt.Errorf("%w: approve_mode is by_approve or auto_approve", ErrInvalid)
	}
	for _, p := range s.Published {
		for _, a := range p.AccountIDs {
			for _, b := range ids {
				if a == b {
					return s, fmt.Errorf("%w: account %d already has this video (terex job %s)", ErrInvalid, a, p.JobID)
				}
			}
		}
	}
	if err := e.submit(ctx, &s, req, "panel"); err != nil {
		return s, err
	}
	return s, e.save(ctx, &s)
}

// submit creates the terex job and records it on the story (the caller saves).
func (e *Engine) submit(ctx context.Context, s *Story, req PublishRequest, by string) error {
	if s.Script == nil {
		return fmt.Errorf("story has no script")
	}
	// The link only has to live until gpu-be has downloaded the file (it does so right away);
	// a week is the longest a presigned MinIO link may live.
	url, err := e.Store.PresignGet(ctx, s.VideoKey, 7*24*time.Hour)
	if err != nil {
		return err
	}
	title, desc, tags := Metadata(s)
	job, err := e.Terex.CreateJob(ctx, terex.Submission{
		VideoURL: url, AccountIDs: req.AccountIDs, ApproveMode: req.ApproveMode, StartAt: req.StartAt,
		Title: title, Description: desc, Hashtags: tags,
	})
	if err != nil {
		return err
	}
	s.JobID, s.Status = job, StatusSubmitted
	s.Published = append(s.Published, Publication{JobID: job, AccountIDs: req.AccountIDs, ApproveMode: req.ApproveMode, StartAt: req.StartAt, By: by, At: e.Now().UTC()})
	return nil
}

func (s Story) publishedBy(by string) bool {
	for _, p := range s.Published {
		if p.By == by {
			return true
		}
	}
	// Stories submitted before publications were recorded only have the job id.
	return by == "flow" && s.JobID != "" && len(s.Published) == 0
}

// Metadata is the clip's title, description (with the attribution CC licenses require) and hashtags,
// fitted to YouTube's limits: lines are dropped from the end of the picture list rather than failing.
func Metadata(s *Story) (title, description string, hashtags []string) {
	sc := s.Script
	title = clean(sc.Title)
	if utf8.RuneCountInString(title) > 100 {
		title = string([]rune(title)[:99]) + "…"
	}
	for _, h := range sc.Hashtags {
		if h = strings.TrimSpace(strings.TrimLeft(clean(h), "#")); h != "" {
			hashtags = append(hashtags, h)
		}
	}
	lines := strings.Split(strings.TrimRight(clean(produce.Description(sc, s.Pictures)), "\n"), "\n")
	notice := lines[len(lines)-1] // the AI notice always stays
	body := lines[:len(lines)-1]
	for {
		description = strings.Join(append(append([]string{}, body...), notice), "\n")
		if publicationmetadata.Validate(title, publicationmetadata.Compose(description, hashtags)) == nil || len(body) == 0 {
			return title, description, hashtags
		}
		body = body[:len(body)-1]
		if len(body) > 0 {
			body[len(body)-1] = "• …"
		}
	}
}

// clean drops the characters YouTube refuses in titles and descriptions.
func clean(s string) string { return strings.NewReplacer("<", "‹", ">", "›").Replace(s) }
