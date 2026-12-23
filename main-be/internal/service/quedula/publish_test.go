package quedula

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	w "terex/proto/workflow"
	"testing"
)

type lostReply struct {
	Repository
	w.Coordinator
	w.Gateway
	p      w.PublicationWork
	secret []byte
}

func (f *lostReply) QuedulaKey(context.Context, int64, int64, string) (string, []byte, error) {
	return "owner", f.secret, nil
}
func (f *lostReply) VerifyPublicationMedia(_ context.Context, q *w.VerifyPublicationMediaRequest) (*w.MediaDigest, error) {
	if q.Media.Object != "whole.mp4" {
		return nil, fmt.Errorf("wrong media")
	}
	return &w.MediaDigest{SHA256: strings.Repeat("a", 64), SizeBytes: 123}, nil
}
func (f *lostReply) PresignGet(context.Context, string, string) (string, error) {
	return "https://media.example.test/v", nil
}
func (f *lostReply) Claim(context.Context, *w.ClaimRequest) (*w.Lease, error) {
	return &w.Lease{Granted: true, Publication: &f.p}, nil
}
func (f *lostReply) Renew(context.Context, *w.LeaseRequest) (*w.Permit, error) {
	return &w.Permit{Allowed: true, CanPublish: true}, nil
}
func (f *lostReply) Checkpoint(_ context.Context, r *w.CheckpointRequest) (*w.Result, error) {
	f.p.Checkpoint = r.Checkpoint
	return &w.Result{Accepted: true}, nil
}
func (f *lostReply) Complete(_ context.Context, r *w.CompleteRequest) (*w.Result, error) {
	f.p.Checkpoint = r.Checkpoint
	return &w.Result{Accepted: true}, nil
}

func TestLostScheduleReplyOnlyLooksUp(t *testing.T) {
	const id = "429a3587-ddae-4a14-87bb-a0f6da9811a5"
	f := &lostReply{p: w.PublicationWork{Provider: "tiktok", CredentialRef: w.ObjectRef{Bucket: "quedula", Object: id}, RemoteAccountID: id, Visibility: "private", Media: w.ObjectRef{Bucket: "clips", Object: "whole.mp4"}}}
	var submitted, imported int
	var idem string
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong credential")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /internal/terex/videos":
			imported++
			fmt.Fprintf(out, `{"id":"%s"}`, id)
		case "POST /internal/terex/schedules":
			submitted++
			idem = r.Header.Get("Idempotency-Key")
			if idem == "" || !f.p.Checkpoint.FinalRequestStarted {
				t.Error("missing durable intent")
			}
			out.WriteHeader(502)
		case "GET /internal/terex/requests/" + idem:
			fmt.Fprintf(out, `{"id":"%s","account_id":"%s","status":"published"}`, id, id)
		default:
			t.Error("unexpected request")
			out.WriteHeader(404)
		}
	}))
	defer server.Close()
	s := New(f, f, nil, f, server.URL, "test-secret")
	s.gpu = f
	f.secret = s.vault.Seal(nil, nil, []byte("test"), []byte("owner"))
	s.publish(t.Context(), w.Command{})
	if f.p.Checkpoint.State != "processing" {
		t.Fatal("unconfirmed publish")
	}
	s.publish(t.Context(), w.Command{})
	if f.p.Checkpoint.State != "published" || submitted != 1 || imported != 1 {
		t.Fatal("duplicate or lost submission")
	}
}
