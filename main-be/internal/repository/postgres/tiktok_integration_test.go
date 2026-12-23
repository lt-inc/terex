package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"terex/main-be/internal/domain"
	"terex/proto/twitch"

	"testing"
	"time"
)

func tikTokTestAccount(t *testing.T, s *Store) int64 {
	t.Helper()
	ctx := context.Background()
	var profile domain.QuedulaProfile
	if err := json.Unmarshal([]byte(`{"owner_id":"fb43e4e6-9ada-42f2-b855-0e61eaee65ce","email":"test@example.com","accounts":[{"id":"45bea8a6-212a-4744-874b-f541cd2198da","tiktok_username":"test"}]}`), &profile); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.SyncQuedula(ctx, profile, []byte("sealed"), nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.QuedulaOwner != nil && *a.QuedulaOwner == profile.Owner {
			return a.ID
		}
	}
	t.Fatal("missing Quedula channel")
	return 0
}
func TestTikTokDestinationsShareAdmissionMediaAndRender(t *testing.T) {
	s, yt, settings := twitchFixture(t)
	ctx := context.Background()
	clock := time.Now().UTC()
	now := time.Date(clock.Year(), clock.Month(), clock.Day(), 8, 0, 0, 0, time.UTC)
	settings.AdmissionMode = "enforce"
	if err := s.SaveTwitchSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	tt := tikTokTestAccount(t, s)
	f := defaultFlow()
	f.Enabled = true
	f.CompilationsEnabled = false
	f.SourceMode = "category"
	f.CategoryID, f.CategoryName = "7", "Just Chatting"
	f.BroadcasterIDs = []string{"123"}
	f.Timezone = "UTC"
	f.Destinations = []twitch.Destination{{Provider: "youtube", AccountID: yt, Enabled: true, AutoPublish: true, Timezone: "UTC", ShortsSlots: []string{"09:00"}, DailyShorts: 3, ScheduleHorizonHours: 24, Visibility: "public"}, {Provider: "tiktok", AccountID: tt, Enabled: true, AutoPublish: true, Timezone: "UTC", ShortsSlots: []string{"10:00"}, DailyShorts: 3, ScheduleHorizonHours: 24, Visibility: "private"}}
	var err error
	f, err = s.SaveTwitchFlow(ctx, f, true, now)
	if err != nil {
		t.Fatal(err)
	}
	src := flowSource("dual-target", "123", 20, now)
	src.GameID = f.CategoryID
	src.Title += " #ShortsMoments"
	if _, err = s.ObserveTwitchSources(ctx, twitch.ObservationRequest{FlowID: f.ID, FlowVersion: f.Version, Sources: []twitch.Source{src}}, now); err != nil {
		t.Fatal(err)
	}
	grants, err := s.AllocateTwitchDownloads(ctx, twitch.AdmissionRequest{Limit: 10}, now)
	if err != nil || len(grants.Grants) != 1 {
		t.Fatal("physical download duplicated", grants, err)
	}
	im := finishFlow(t, s, reserveFlow(t, s, f, src, now), 20, "", now)
	completeRender(t, s, im.RevisionID, now, nil)
	if err = s.TickTwitchFlows(ctx, now); err != nil {
		t.Fatal(err)
	}
	ps := pubs(t, s)
	if len(ps) != 2 || ps[0].RevisionID != ps[1].RevisionID {
		t.Fatal("shared revision missing", ps)
	}
	var downloads, outputs, attempts int
	if err = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM twitch_download_reservations),(SELECT count(*) FROM twitch_outputs),(SELECT count(*) FROM render_attempts)`).Scan(&downloads, &outputs, &attempts); err != nil || downloads != 1 || outputs != 1 || attempts != 1 {
		t.Fatal(downloads, outputs, attempts, err)
	}
	if ps[0].Platform != "youtube" || ps[1].Platform != "tiktok" || ps[1].Visibility != "private" || ps[1].Caption == "" || strings.Contains(ps[1].Caption, "#shorts") {
		t.Fatal("target metadata leaked", ps)
	}
	if !strings.Contains(ps[1].Caption, "https://www.twitch.tv/streamer") || !strings.Contains(ps[1].Caption, twitch.MetadataContactEmail) || !strings.Contains(ps[1].Caption, "Just Chatting") || !strings.Contains(ps[1].Caption, "#ShortsMoments") || strings.Count(ps[1].Caption, "#twitch") != 1 || strings.Contains(ps[1].Caption, "@streamer") {
		t.Fatal("TikTok caption lost attribution/category/contact or changed hashtag identity", ps[1].Caption)
	}
	// A target hold cannot destroy the other destination's future calendar.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = lockTwitch(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = holdPolicyPublication(ctx, tx, domain.TwitchPolicyViolation{PublicationID: ps[1].ID, ClipID: im.ClipID, Code: "calendar_horizon", Message: "TikTok target held"}, now); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	ytPub, err := s.GetPublicationRecord(ctx, ps[0].ID)
	if err != nil || ytPub.Status != "scheduled" {
		t.Fatal("TikTok hold affected YouTube", ytPub, err)
	}
	// Adding a destination later never fans out historical output.
	f.Destinations[1].Enabled = false
	f, err = s.SaveTwitchFlow(ctx, f, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.TickTwitchFlows(ctx, now); err != nil {
		t.Fatal(err)
	}
	if len(pubs(t, s)) != 2 {
		t.Fatal("history rescheduled")
	}
}

func TestQuedulaDefaultForWholeVideos(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	_, sj, clip := fixture(t, s, nil)
	tt := tikTokTestAccount(t, s)
	a, err := s.GetAccount(ctx, tt)
	if err != nil || a.QuedulaVisibility != "private" {
		t.Fatal(err, a.QuedulaVisibility)
	}
	if err = s.SetQuedulaVisibility(ctx, *a.QuedulaOwner, tt, "public"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.pool.Exec(ctx, "UPDATE sub_job_targets SET account_id=$1 WHERE sub_job_id=$2", tt, sj); err != nil {
		t.Fatal(err)
	}
	if err = s.ApproveRevision(ctx, clip, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err = s.SetQuedulaVisibility(ctx, *a.QuedulaOwner, tt, "private"); err != nil {
		t.Fatal(err)
	}
	ps := pubs(t, s)
	if len(ps) != 1 || ps[0].Platform != "tiktok" || ps[0].Visibility != "public" {
		t.Fatal("missing snapshot", ps)
	}
}
