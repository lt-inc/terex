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
	at := time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)
	id, err := New(s.URL).CreateJob(context.Background(), Submission{VideoURL: "http://m/v.mp4", Accounts: []string{"acc"}, PublishAt: &at})
	if err != nil || id != "abc" {
		t.Fatalf("%v %q", err, id)
	}
	if got["sliceMode"] != "full" || got["makeVertical"] != false || got["addSubtitles"] != false || got["approveMode"] != "by_approve" {
		t.Fatalf("%+v", got)
	}
	sch := got["schedules"].(map[string]any)["youtube"].(map[string]any)
	if sch["date"] != "2026-11-20" || sch["time"] != "09:30" {
		t.Fatalf("%+v", sch)
	}
}

func TestCreateJobNeedsAccountsAndSurfacesErrors(t *testing.T) {
	if _, err := New("http://x").CreateJob(context.Background(), Submission{VideoURL: "u"}); err == nil {
		t.Fatal("no accounts must fail before any request")
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "bad account", 400) }))
	defer s.Close()
	if _, err := New(s.URL).CreateJob(context.Background(), Submission{VideoURL: "u", Accounts: []string{"a"}}); err == nil {
		t.Fatal("400 must surface")
	}
}
