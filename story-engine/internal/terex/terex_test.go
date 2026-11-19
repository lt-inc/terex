package terex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCreateJobSendsAWholeVideoCard(t *testing.T) {
	var got map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/jobs" || r.Method != "POST" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"status":"queued","job_id":"abc"}`))
	}))
	defer s.Close()
	at := time.Date(2026, 11, 20, 9, 30, 0, 0, time.FixedZone("UTC+7", 7*3600))
	id, err := New(s.URL).CreateJob(context.Background(), Submission{VideoURL: "http://m/v.mp4", AccountIDs: []int64{3, 5}, StartAt: &at,
		Title: "T", Description: "D", Hashtags: []string{"history"}})
	if err != nil || id != "abc" {
		t.Fatalf("%v %q", err, id)
	}
	if got["sliceMode"] != "whole" || got["makeVertical"] != false || got["addSubtitles"] != false || got["approveMode"] != "by_approve" {
		t.Fatalf("%+v", got)
	}
	if got["title"] != "T" || got["description"] != "D" || got["hashtags"].([]any)[0] != "history" {
		t.Fatalf("metadata %+v", got)
	}
	targets := got["targets"].([]any)
	first := targets[0].(map[string]any)
	if len(targets) != 2 || first["account_id"] != float64(3) || first["start_at"] != "2026-11-20T02:30:00Z" {
		t.Fatalf("targets %+v", targets)
	}
}

func TestCreateJobNeedsAccountsAndSurfacesErrors(t *testing.T) {
	if _, err := New("http://x").CreateJob(context.Background(), Submission{VideoURL: "u"}); err == nil {
		t.Fatal("no accounts must fail before any request")
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "bad account", 400) }))
	defer s.Close()
	if _, err := New(s.URL).CreateJob(context.Background(), Submission{VideoURL: "u", AccountIDs: []int64{1}}); err == nil {
		t.Fatal("400 must surface")
	}
}
