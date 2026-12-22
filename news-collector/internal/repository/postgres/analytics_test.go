package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"terex/news-collector/internal/domain"
)

func TestRecoveryQueueAndChannelCounters(t *testing.T) {
	dsn := os.Getenv("NEWS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NEWS_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if !strings.HasSuffix(s.pool.Config().ConnConfig.Database, "_test") {
		t.Fatal("requires disposable *_test database")
	}
	must(s.Migrate(ctx))
	must(s.Exec(ctx, `INSERT INTO news_collector.sources(name,kind,url) VALUES('recovery','rss','test-recovery');
 INSERT INTO news_collector.flows(name,enabled) VALUES('recovery',true);
 INSERT INTO news_collector.flow_sources SELECT f.id,s.id FROM news_collector.flows f, news_collector.sources s WHERE f.name='recovery' AND s.name='recovery';
 INSERT INTO news_collector.articles(source_id,url,url_hash,title,published_at,status)
 SELECT s.id,'test', 'recovery'||age,age::text,now()-make_interval(hours=>age),'extracted' FROM news_collector.sources s CROSS JOIN unnest(ARRAY[200,30,1,6]) age WHERE s.name='recovery'`))
	defer s.Exec(ctx, `DELETE FROM news_collector.flows WHERE name='recovery'; DELETE FROM news_collector.sources WHERE name='recovery'`)
	queue, err := s.ArticlesByStatus(ctx, "extracted", 100)
	must(err)
	var got []string
	for _, a := range queue {
		if a.URL == "test" {
			got = append(got, a.Title)
		}
	}
	if len(got) != 2 || got[0] != "1" || got[1] != "6" {
		t.Fatalf("queue %v", got)
	}
	n, err := s.DeleteOldArticles(ctx, time.Now().Add(-168*time.Hour))
	must(err)
	if n < 1 {
		t.Fatal("old material retained")
	}
	ch, err := s.CreateChannel(ctx, domain.Channel{Title: "stats", ChatID: "@stats_test"})
	must(err)
	defer s.Exec(ctx, "DELETE FROM news_collector.channels WHERE id=$1", ch.ID)
	for range 2 {
		must(s.RecordMovement(ctx, ch.ID, 5, 111, time.Now(), true, "-123", ch.ChatID))
	}
	count := 12
	must(s.SaveSample(ctx, ch, 5, &count, map[int]domain.ChannelReach{7: {Views: 40}}, ""))
	count = 10
	must(s.SaveSample(ctx, ch, 5, &count, nil, "access"))
	rows, err := s.ChannelStats(ctx, 7)
	must(err)
	for _, r := range rows {
		if r.ID == ch.ID {
			if r.Joined != 1 || r.Change == nil || *r.Change != -2 || r.Reach == nil || r.Reach.Views != 40 || r.Issue != "access" {
				t.Fatalf("unexpected stats %+v", r)
			}
			return
		}
	}
	t.Fatal("missing channel")
}
