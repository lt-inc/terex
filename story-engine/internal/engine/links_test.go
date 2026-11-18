package engine

import (
	"context"
	"testing"
)

func TestVideoLinksOnlyWhenThereIsAVideo(t *testing.T) {
	e, _, _, _ := newEngine(t, true, flow)
	s, _ := e.Enqueue(context.Background(), "ww2", "Тема")
	if _, err := e.VideoLinks(context.Background(), s.ID); err == nil {
		t.Fatal("no video yet, no links")
	}
	if _, err := e.VideoLinks(context.Background(), "nope"); err == nil {
		t.Fatal("unknown story")
	}
	e.RunQueued(context.Background())
	l, err := e.VideoLinks(context.Background(), s.ID)
	if err != nil || l.Video == "" || l.Credits == "" {
		t.Fatalf("%v %+v", err, l)
	}
}
