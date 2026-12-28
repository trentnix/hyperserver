package analytics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/pkg/requestinfo"
)

func TestCollectorPersistsOnlyAggregatesOnShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics.db")
	now := time.Now()
	s, err := openStore(t.Context(), path, now)
	if err != nil {
		t.Fatal(err)
	}
	classifier, err := openClassifier("", []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	c := startCollector(s, classifier, nil)
	proxy, err := requestinfo.NewProxyMiddleware([]string{"127.0.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	collect := proxy(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		c.record(r, "/post/s/hello", now)
	}))
	r := httptest.NewRequest("GET", "https://site.example.org/post/s/hello?q=private-search", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-For", "192.0.2.24")
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("User-Agent", "Unique browser identifier")
	r.Header.Set("Referer", "https://private-name.news.example.net/private-article?source=unique-token")
	collect.ServeHTTP(httptest.NewRecorder(), r) // Trusted proxy confirms a crawler address.
	r.RemoteAddr = "203.0.113.25:1234"
	var requests sync.WaitGroup
	for range 20 {
		requests.Go(func() { collect.ServeHTTP(httptest.NewRecorder(), r.Clone(t.Context())) })
	}
	requests.Wait() // The crawler claim from an untrusted peer is ignored.
	c.record(r, "/leak?q=secret", now)
	c.record(r, "/leak#secret", now)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := c.close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err := openStore(t.Context(), path, now)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	got, err := reopened.report(t.Context(), now)
	want := Report{Total: 20, From: day(now.UTC().AddDate(0, 0, 1-reportDays)), Through: day(now),
		Days: []Count{{day(now), 20}}, Pages: []Count{{"/post/s/hello", 20}},
		UnknownCountryViews: 20, Referrers: []Count{{"example.net", 20}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("report = %+v, %v; want %+v", got, err, want)
	}
	var columns, rows int
	if err := reopened.db.QueryRow(`SELECT count(*) FROM pragma_table_info('analytics_daily')`).Scan(&columns); err != nil || columns != 4 {
		t.Fatalf("aggregate columns = %d, %v", columns, err)
	}
	if err := reopened.db.QueryRow(`SELECT count(*) FROM analytics_daily`).Scan(&rows); err != nil || rows != 4 {
		t.Fatalf("aggregate rows = %d, %v", rows, err)
	}
}

func TestRetentionAndReferrerLimit(t *testing.T) {
	now := time.Date(2026, 12, 27, 23, 30, 0, 0, time.FixedZone("test", -5*60*60))
	s, err := openStore(t.Context(), filepath.Join(t.TempDir(), "analytics.db"), now)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	write := func(batch map[bucket]int) {
		t.Helper()
		if err := s.write(t.Context(), batch, now); err != nil {
			t.Fatal(err)
		}
	}
	counts := map[bucket]int{}
	for i := range referrersPerDay - 2 {
		counts[bucket{day(now), "referrer", fmt.Sprintf("example%d.com", i)}] = 1
	}
	write(counts)
	write(map[bucket]int{
		{day(now), "referrer", "z.com"}:     100,
		{day(now), "referrer", "b.com"}:     2,
		{day(now), "referrer", "a.com"}:     2,
		{day(now), "referrer", "small.com"}: 1,
	})
	write(map[bucket]int{
		{day(now), "referrer", "z.com"}:     1,
		{day(now), "referrer", "later.com"}: 3,
	})
	var domains, views int
	err = s.db.QueryRow(`SELECT count(*), sum(views) FROM analytics_daily WHERE dimension='referrer'`).Scan(&domains, &views)
	if err != nil || domains != referrersPerDay+1 || views != len(counts)+109 {
		t.Fatalf("domains = %d, views = %d, err = %v", domains, views, err)
	}
	report, err := s.report(t.Context(), now)
	want := []Count{{"z.com", 101}, {"a.com", 2}}
	if err != nil || report.OtherDomainViews != 6 || len(report.Referrers) != topLimit || !reflect.DeepEqual(report.Referrers[:len(want)], want) {
		t.Fatalf("referrers = %v, other domains = %d, err = %v", report.Referrers, report.OtherDomainViews, err)
	}
	for _, days := range []int{retentionDays - 1, retentionDays} {
		if err := s.write(t.Context(), nil, now.AddDate(0, 0, days)); err != nil {
			t.Fatal(err)
		}
		var rows int
		if err := s.db.QueryRow(`SELECT count(*) FROM analytics_daily`).Scan(&rows); err != nil || (rows == 0) != (days == retentionDays) {
			t.Fatalf("rows retained on day %d = %d, err = %v", days, rows, err)
		}
	}
}

func TestCountryRankingExcludesUnknown(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	s, err := openStore(t.Context(), filepath.Join(t.TempDir(), "analytics.db"), now)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	counts := map[bucket]int{
		{day(now), "country", "Unknown"}:                             100,
		{day(now.AddDate(0, 0, 1-reportDays)), "country", "Unknown"}: 2,
		{day(now.AddDate(0, 0, -reportDays)), "country", "Unknown"}:  3,
	}
	for i, code := range []string{"AU", "BR", "CA", "DE", "ES", "FR", "GB", "IN", "IT", "JP", "US"} {
		counts[bucket{day(now), "country", code}] = i + 1
	}
	if err := s.write(t.Context(), counts, now); err != nil {
		t.Fatal(err)
	}
	r, err := s.report(t.Context(), now)
	if err != nil || r.UnknownCountryViews != 102 || len(r.Countries) != topLimit ||
		r.Countries[0].Name != "US" || r.Countries[topLimit-1].Name != "BR" {
		t.Fatalf("countries = %v, unknown = %d, err = %v", r.Countries, r.UnknownCountryViews, err)
	}
}

func TestCollectorCancelsBlockedWriteBeforeReturning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analytics.db")
	now := time.Now()
	s, err := openStore(t.Context(), path, now)
	if err != nil {
		t.Fatal(err)
	}
	// Hold the pool's only connection until after the shutdown deadline.
	conn, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := startCollector(s, classifier{}, nil)
	for range batchSize {
		c.queue <- view{day(now), "/", "Unknown", ""}
	}
	start := time.Now()
	for s.db.Stats().WaitCount == 0 {
		if time.Since(start) > time.Second {
			conn.Close()
			c.close(t.Context())
			t.Fatal("collector never started its write")
		}
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := c.close(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown returned %v", err)
	}
	select {
	case <-c.done:
	default:
		t.Fatal("collector still running after shutdown returned")
	}
	conn.Close()
	reopened, err := openStore(t.Context(), path, now)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	if r, err := reopened.report(t.Context(), now); err != nil || r.Total != 0 {
		t.Fatalf("unexpected views after cancellation: %d, %v", r.Total, err)
	}
}

func TestCollectorFlushesWhileServing(t *testing.T) {
	s, err := openStore(t.Context(), filepath.Join(t.TempDir(), "analytics.db"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := startCollector(s, classifier{}, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := c.close(ctx); err != nil {
			t.Error(err)
		}
	})
	r := httptest.NewRequest("GET", "https://example.org/", nil)
	for range batchSize {
		c.record(r, "/", time.Now())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		report, err := c.report(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if report.Total == batchSize {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("report has %d views, want %d before shutdown", report.Total, batchSize)
		}
	}
}
