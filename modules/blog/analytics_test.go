package blog

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/analytics"
)

func TestAnalyticsDomainLimitLabel(t *testing.T) {
	page := analyticsPage{analytics.Report{OtherDomainViews: 17}}
	for _, section := range page.Sections() {
		if section.Title == "Referring domains" && section.Footer == (analytics.Count{Name: "Beyond daily domain limit", Views: 17}) {
			return
		}
	}
	t.Fatal("missing daily domain limit count in the referrer report")
}

func TestAnalyticsCountsPublicNavigationAndProtectsReport(t *testing.T) {
	cfg := harnessConfig(t, 10)
	directory := filepath.Join(cfg.App.WorkingDirectory, "modules", "analytics")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "config.yaml"), []byte("enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h := startHarness(t, cfg, analytics.Module())
	requireStatus(t, readBlog(h.app.Handler, "/", nil), http.StatusSeeOther)
	if err := h.blog.access.setup.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "about", Title: "About", Published: true}); err != nil {
		t.Fatal(err)
	}
	p := cacheExamplePost(t, h, "Analytics example", time.Now().Add(-time.Hour))
	path := "/post/s/" + p.Slug
	store := &readingRepository{repository: h.blog.posts}
	h.blog.posts = store
	h.blog.settings.CachePublicResponses = true
	for range 2 {
		requireStatus(t, readBlog(h.app.Handler, path, map[string]string{"Referer": "https://m.example.net/private-article?secret=private-query"}), http.StatusOK)
	}
	if store.reads != 1 {
		t.Fatalf("post reads = %d, want one with HTML caching", store.reads)
	}
	requireStatus(t, readBlog(h.app.Handler, "/post/id/"+p.ID+"?tracking=private-query", map[string]string{
		"HX-Request": "true", "HX-Request-Type": "partial", "HX-Target": "article#article-content",
	}), http.StatusOK)
	requireStatus(t, readBlog(h.app.Handler, "/page/about", nil), http.StatusOK)
	for _, headers := range []map[string]string{
		{"HX-Request": "true", "HX-Target": "div#dialog"},
		{"HX-Request": "true", "HX-History-Restore-Request": "true", "HX-Target": "article#article-content"},
		{"Sec-Purpose": "prefetch"},
		{"Sec-Fetch-Dest": "iframe"},
		{"User-Agent": "Googlebot/2.1"},
	} {
		requireStatus(t, readBlog(h.app.Handler, path, headers), http.StatusOK)
	}
	r := httptest.NewRequest(http.MethodHead, "https://blog.example"+path, nil)
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusOK)
	for url, status := range map[string]int{
		"/search?q=private-query": http.StatusOK, "/rss": http.StatusOK,
		"/post/s/missing": http.StatusNotFound, analyticsURL: http.StatusForbidden,
	} {
		requireStatus(t, readBlog(h.app.Handler, url, nil), status)
	}
	h.register(t)
	h.verify(t)
	h.login(t)
	for _, hx := range []bool{false, true} {
		w := h.request("GET", analyticsURL, nil, hx)
		requireStatus(t, w, http.StatusOK)
		if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "<h1>Analytics</h1>") || strings.Contains(w.Body.String(), "<!DOCTYPE html>") == hx {
			t.Fatalf("unexpected analytics representation or cache policy, HTMX=%v", hx)
		}
	}
	w = h.request("GET", path, nil, false)
	requireStatus(t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), `href="/analytics">Analytics</a>`) {
		t.Fatal("analytics is missing from the administration menu")
	}
	registeredPoster(t, h)
	requireStatus(t, h.request("GET", analyticsURL, nil, false), http.StatusForbidden)
	w = h.request("GET", "/post/manage", nil, false)
	requireStatus(t, w, http.StatusOK)
	if strings.Contains(w.Body.String(), `href="/analytics"`) {
		t.Fatal("poster can see the analytics menu link")
	}
	if err := h.app.ShutdownContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	h = startHarness(t, cfg, analytics.Module())
	report, err := h.blog.analytics.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 4 || !slices.Equal(report.Pages, []analytics.Count{{Name: path, Views: 3}, {Name: "/about", Views: 1}}) ||
		!slices.Equal(report.Referrers, []analytics.Count{{Name: "example.net", Views: 2}}) ||
		len(report.Countries) != 0 || report.UnknownCountryViews != 4 || report.OtherDomainViews != 0 {
		t.Fatalf("unexpected public navigation counts: %+v", report)
	}

	h.login(t)
	for _, hx := range []bool{false, true} {
		w := h.request("GET", analyticsURL, nil, hx)
		requireStatus(t, w, http.StatusOK)
		for _, value := range []string{"<strong>4</strong> page views", ">Top pages<", ">Referring domains<", ">Countries<", ">Views by day<", path, "example.net", `<tfoot><tr><th scope="row">Unknown</th><td>4</td>`} {
			if !strings.Contains(w.Body.String(), value) {
				t.Errorf("report after restart missing %q, HTMX=%v", value, hx)
			}
		}
		if strings.Contains(w.Body.String(), "private-query") || strings.Contains(w.Body.String(), "private-article") {
			t.Fatal("report exposes private request data")
		}
	}
}
