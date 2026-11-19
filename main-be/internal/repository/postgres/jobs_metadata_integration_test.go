package postgres

import (
	"context"
	"reflect"
	"testing"

	"terex/main-be/internal/domain"
)

// A job's metadata (story-engine) names its clip and seeds the first revision, which publications copy.
func TestJobMetadataNamesTheClipAndItsRevision(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	meta := domain.JobMetadata{Title: "Битва за Москву", Description: "Изображения (Wikimedia Commons):\n• Фото — CC BY-SA 4.0", Hashtags: []string{"история", "СССР"}}
	if err := s.CreateJob(ctx, domain.NewJob{JobID: "meta-job", YoutubeURL: "http://minio/story/v.mp4", SliceMode: "whole", ApproveMode: domain.ApproveBy, MinVideoDuration: 60, Meta: meta}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateJob(ctx, domain.NewJob{JobID: "plain-job", YoutubeURL: "https://youtu.be/x", SliceMode: "full", ApproveMode: domain.ApproveBy, MinVideoDuration: 60}); err != nil {
		t.Fatal(err)
	}
	clips := []domain.Clip{{ClipID: "meta-clip", Bucket: "clips", Object: "meta.mp4", EndSec: 70, Title: "pipeline title"}}
	if err := s.SaveClips(ctx, "meta-job", clips); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveClips(ctx, "plain-job", []domain.Clip{{ClipID: "plain-clip", Bucket: "clips", Object: "plain.mp4", EndSec: 30, Title: "LLM title", Hashtags: []string{"x"}}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"meta-clip", "plain-clip"} {
		if err := s.InitializeRevision(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.GetClip(ctx, "meta-clip")
	if err != nil || c.Title != meta.Title || !reflect.DeepEqual(c.Hashtags, meta.Hashtags) {
		t.Fatalf("%v %+v", err, c)
	}
	r, err := s.LatestRevision(ctx, "meta-clip")
	if err != nil || r.Title != meta.Title || r.Description != meta.Description {
		t.Fatalf("%v %+v", err, r.EditSpec)
	}
	plain, err := s.LatestRevision(ctx, "plain-clip")
	if err != nil || plain.Title != "LLM title" || plain.Description != "" || !reflect.DeepEqual(plain.Hashtags, []string{"x"}) {
		t.Fatalf("a job without metadata keeps the pipeline's: %v %+v", err, plain.EditSpec)
	}
}
