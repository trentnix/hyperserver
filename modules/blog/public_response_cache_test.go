package blog

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/pkg/components/messages"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

type readingRepository struct {
	repository
	reads int
}

func (s *readingRepository) GetBySlug(ctx context.Context, slug string, includeDrafts bool) (Post, error) {
	s.reads++
	return s.repository.GetBySlug(ctx, slug, includeDrafts)
}

func readBlog(handler http.Handler, path string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "https://blog.example"+path, nil)
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func cacheExamplePost(t testing.TB, h *harness, title string, published time.Time) Post {
	t.Helper()
	p, err := h.blog.persistPost(t.Context(), Post{Title: title, Published: published, Markdown: strings.Repeat("## A section\n\nA paragraph with **bold**, [a link](/about), and `code`.\n\n- First\n- Second\n\n", 24)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPublicResponseCacheVariants(t *testing.T) {
	h := newHarness(t)
	p := cacheExamplePost(t, h, "Cache example", time.Now().Add(-time.Hour))
	path := "/post/s/" + p.Slug
	store := &readingRepository{repository: h.blog.posts}
	h.blog.posts = store
	for range 2 {
		requireStatus(t, readBlog(h.app.Handler, path, nil), http.StatusOK)
	}
	if store.reads != 2 {
		t.Fatal("the default setting cached a response")
	}
	h.blog.settings.CachePublicResponses = true
	for _, fragment := range []bool{false, true} {
		headers := map[string]string{}
		if fragment {
			headers["HX-Request"], headers["HX-Target"] = "true", "article#article-content"
		}
		reads := store.reads
		miss, hit := readBlog(h.app.Handler, path, headers), readBlog(h.app.Handler, path, headers)
		for _, w := range []*httptest.ResponseRecorder{miss, hit} {
			requireStatus(t, w, http.StatusOK)
			if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "<!DOCTYPE html>") == fragment {
				t.Fatalf("wrong representation or client cache policy for fragment=%v", fragment)
			}
		}
		missHeaders, hitHeaders := miss.Header().Clone(), hit.Header().Clone()
		if missHeaders.Get("X-Request-ID") == hitHeaders.Get("X-Request-ID") {
			t.Fatal("cache hit reused request metadata")
		}
		missHeaders.Del("X-Request-ID")
		hitHeaders.Del("X-Request-ID")
		if store.reads != reads+1 || hit.Body.String() != miss.Body.String() || !reflect.DeepEqual(hitHeaders, missHeaders) {
			t.Fatalf("cache hit changed the response for fragment=%v or reread the post (%d reads)", fragment, store.reads-reads)
		}
	}

	for _, headers := range []map[string]string{
		{"Cookie": returningUserCookie + "=1"},
		{"Authorization": "Bearer not-a-cookie"},
		{"Cache-Control": "no-cache"},
		{"Pragma": "no-cache"},
		{"If-None-Match": `"anything"`},
		{"Range": "bytes=0-9"},
		{"HX-Request": "true", "HX-Request-Type": "full", "HX-Target": "article#article-content"},
		{"HX-Request": "true", "HX-History-Restore-Request": "true", "HX-Target": "article#article-content"},
		{"HX-Request": "true", "HX-Target": "div#other"},
	} {
		reads := store.reads
		w := readBlog(h.app.Handler, path, headers)
		requireStatus(t, w, http.StatusOK)
		if store.reads != reads+1 {
			t.Fatalf("request with headers %v did not bypass cache", headers)
		}
		if headers["Cookie"] != "" && !strings.Contains(w.Body.String(), `class="header-sign-in"`) {
			t.Fatal("returning reader did not get the sign-in cue")
		}
	}
	if w := readBlog(h.app.Handler, path, nil); strings.Contains(w.Body.String(), `class="header-sign-in"`) {
		t.Fatal("anonymous reader got the returning reader's cached sign-in cue")
	}
	reads := store.reads
	requireStatus(t, readBlog(h.app.Handler, path+"?album=old&photo=missing", nil), http.StatusBadRequest)
	requireStatus(t, readBlog(h.app.Handler, path+"?preview=1", nil), http.StatusOK)
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "https://blog.example"+path, nil))
	requireStatus(t, w, http.StatusOK)
	if store.reads != reads+3 || w.Body.Len() != 0 {
		t.Fatal("album, noncanonical query, or HEAD reused a GET cache entry")
	}
}

func TestPublicResponseCacheTracksPublicationAndWrites(t *testing.T) {
	h := newHarness(t)
	h.blog.settings.CachePublicResponses = true
	now := time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC)
	advance := publicationClock(h, now)
	post := cacheExamplePost(t, h, "Original headline", now.Add(-time.Hour))
	scheduled := cacheExamplePost(t, h, "Scheduled headline", now.Add(5*time.Second))
	assertBody := func(path, contains, absent string) {
		t.Helper()
		w := readBlog(h.app.Handler, path, nil)
		requireStatus(t, w, http.StatusOK)
		if !strings.Contains(w.Body.String(), contains) || absent != "" && strings.Contains(w.Body.String(), absent) {
			t.Fatalf("%s: want %q, not %q", path, contains, absent)
		}
	}
	for _, path := range []string{"/", "/posts", "/about"} {
		assertBody(path, post.Title, scheduled.Title)
	}
	requireStatus(t, readBlog(h.app.Handler, "/post/s/"+scheduled.Slug, nil), http.StatusNotFound)
	if h.blog.publicResponses.lru.Len() != 3 {
		t.Fatal("expected three cached pages and no cached 404")
	}
	advance(now.Add(5 * time.Second))
	for _, path := range []string{"/", "/posts", "/about", "/post/s/" + scheduled.Slug} {
		assertBody(path, scheduled.Title, "")
	}

	post.Title = "Edited headline"
	post, err := h.blog.persistPost(t.Context(), post)
	if err != nil {
		t.Fatal(err)
	}
	assertBody("/posts", post.Title, "Original headline")
	profile := h.blog.profile.Current()
	profile.Name = "Updated profile"
	if err := h.blog.persistProfile(t.Context(), profile); err != nil {
		t.Fatal(err)
	}
	assertBody("/posts", "Updated profile", "Trent Nix")
	page, err := h.blog.persistPage(t.Context(), Page{Slug: "cache-page", Title: "A new page", Markdown: "Page content", Published: true, DisplayOrder: new(2), ChildrenDisplay: "hidden"})
	if err != nil {
		t.Fatal(err)
	}
	assertBody("/posts", page.Title, "")
	assertBody(page.URL(), "Page content", "")

	path := "/post/s/" + post.Slug
	assertBody(path, post.Title, "")
	post.Draft = true
	if _, err := h.blog.persistPost(t.Context(), post); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, readBlog(h.app.Handler, path, nil), http.StatusNotFound)
	h.register(t)
	h.verify(t)
	h.login(t)
	w := h.request(http.MethodGet, path, nil, false)
	requireStatus(t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), "Draft preview") {
		t.Fatal("authenticated draft did not render")
	}
	requireStatus(t, readBlog(h.app.Handler, path, nil), http.StatusNotFound)
	requireStatus(t, h.request(http.MethodPost, "/pages/delete/"+page.ID, nil, false), http.StatusSeeOther)
	requireStatus(t, h.request(http.MethodPost, "/post/delete/"+scheduled.ID, nil, false), http.StatusSeeOther)
	requireStatus(t, readBlog(h.app.Handler, page.URL(), nil), http.StatusNotFound)
	requireStatus(t, readBlog(h.app.Handler, "/post/s/"+scheduled.Slug, nil), http.StatusNotFound)
	assertBody("/posts", "Updated profile", scheduled.Title)
}

func TestPublicResponseCacheConfigAndArchivePagination(t *testing.T) {
	cfg := harnessConfig(t, 10)
	path := filepath.Join(cfg.App.WorkingDirectory, "modules", "blog", "config.yaml")
	settings, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(settings, "cachePublicResponses: true\n"...), 0600); err != nil {
		t.Fatal(err)
	}
	h := startHarness(t, cfg)
	if !h.blog.settings.CachePublicResponses {
		t.Fatal("configuration did not enable the cache")
	}
	requireStatus(t, readBlog(h.app.Handler, "/", nil), http.StatusSeeOther)
	h.register(t)
	h.verify(t)
	requireStatus(t, readBlog(h.app.Handler, "/", nil), http.StatusOK)
	if len(h.blog.publicResponses.entries) != 0 {
		t.Fatal("cache filled before the first administrator login")
	}
	if err := h.blog.access.setup.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range archivePageSize + 1 {
		if _, err := h.blog.persistPost(t.Context(), Post{Title: "A post", Markdown: "Body", Published: time.Now().Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	first := readBlog(h.app.Handler, "/posts", nil)
	second := readBlog(h.app.Handler, "/posts?page=2", nil)
	for _, w := range []*httptest.ResponseRecorder{first, second} {
		requireStatus(t, w, http.StatusOK)
	}
	if first.Body.String() == second.Body.String() || !strings.Contains(second.Body.String(), "Page 2") || len(h.blog.publicResponses.entries) != 2 {
		t.Fatal("archive pages did not get separate cache entries")
	}
	if hit := readBlog(h.app.Handler, "/posts?page=2", nil); hit.Body.String() != second.Body.String() {
		t.Fatal("cached archive returned a different page")
	}
}

func TestPublicReadingKey(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want string
	}{
		{"/posts", "/posts"}, {"/posts?page=2", "/posts?page=2"}, {"/posts?page=1", ""},
		{"/posts?page=02", ""}, {"/posts?page=2&page=3", ""}, {"/posts?page=2&q=a", ""},
		{"/page/about?page=2", ""}, {"/page/about?", ""}, {"/" + strings.Repeat("a", publicResponseKeyLimit), ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "https://blog.example"+tc.url, nil)
		key, ok := publicReadingKey(r)
		if ok != (tc.want != "") || key.url != tc.want || ok && !key.tls {
			t.Errorf("key for %s: %+v, %v", tc.url, key, ok)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "http://blog.example/", nil)
	if key, ok := publicReadingKey(r); !ok || key.tls {
		t.Fatalf("HTTP request key: %+v, %v", key, ok)
	}
	r = user.AddUserToRequestContext(r, &user.User{})
	if _, ok := publicReadingKey(r); ok {
		t.Fatal("authenticated request without cookies is cacheable")
	}
}

func TestPublicResponseCacheRejectsTransientResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		size   int
	}{
		{"error", http.StatusInternalServerError, nil, 2},
		{"cookie", http.StatusOK, map[string]string{"Set-Cookie": "notice=private"}, 2},
		{"htmx action", http.StatusOK, map[string]string{"HX-Trigger": "changed"}, 2},
		{"different content policy", http.StatusOK, map[string]string{"Content-Security-Policy": "default-src 'none'"}, 2},
		{"unmodeled variant", http.StatusOK, map[string]string{"Vary": "Accept-Language"}, 2},
		{"large body", http.StatusOK, nil, publicResponseBodyLimit + 1},
		{"empty body", http.StatusOK, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.blog.settings.CachePublicResponses = true
			calls := 0
			handler := h.blog.publicReading(func(w http.ResponseWriter, r *http.Request) {
				calls++
				setPublicReadingHeaders(w.Header())
				for name, value := range tc.header {
					w.Header().Set(name, value)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, strings.Repeat("x", tc.size))
			})
			for range 2 {
				w := readBlog(handler, "/", nil)
				requireStatus(t, w, tc.status)
				if w.Body.Len() != tc.size {
					t.Fatalf("body size: %d, want %d", w.Body.Len(), tc.size)
				}
			}
			if calls != 2 || len(h.blog.publicResponses.entries) != 0 {
				t.Fatal("ineligible response entered the cache")
			}
		})
	}
}

type failingNavigationStore struct{ pageRepository }

func (failingNavigationStore) ListPages(context.Context, bool) ([]Page, error) {
	return nil, errors.New("navigation unavailable")
}

func TestPublicResponseCacheSkipsIncompleteNavigation(t *testing.T) {
	h := newHarness(t)
	h.blog.settings.CachePublicResponses = true
	store := h.blog.pageStore
	h.blog.pageStore = failingNavigationStore{store}
	miss := readBlog(h.app.Handler, "/", nil)
	requireStatus(t, miss, http.StatusOK)
	if len(h.blog.publicResponses.entries) != 0 || strings.Contains(miss.Body.String(), `href="/about"`) {
		t.Fatal("page with missing navigation was cached")
	}
	h.blog.pageStore = store
	for range 2 {
		w := readBlog(h.app.Handler, "/", nil)
		requireStatus(t, w, http.StatusOK)
		if !strings.Contains(w.Body.String(), `href="/about"`) {
			t.Fatal("navigation did not recover")
		}
	}
	if len(h.blog.publicResponses.entries) != 1 {
		t.Fatal("recovered page did not enter the cache")
	}
}

func TestPublicResponseCacheKeepsNotificationsRequestLocal(t *testing.T) {
	h := newHarness(t)
	h.blog.settings.CachePublicResponses = true
	loads, acknowledged := 0, 0
	h.app.ContentManager.LoadNotifications = func(r *http.Request) ([]messages.Notification, func(http.ResponseWriter) error, error) {
		loads++
		switch r.Header.Get("X-Test-Notice") {
		case "notice":
			return []messages.Notification{messages.NewNotification("Private notice", messages.NotificationTypeSuccess)}, nil, nil
		case "ack":
			return nil, func(http.ResponseWriter) error { acknowledged++; return nil }, nil
		case "error":
			return nil, nil, errors.New("notification lookup failed")
		}
		return nil, nil, nil
	}
	for i, tc := range []struct {
		kind   string
		status int
		cached int
	}{
		{"notice", http.StatusOK, 0},
		{"", http.StatusOK, 1},
		{"notice", http.StatusOK, 1},
		{"ack", http.StatusOK, 1},
		{"error", http.StatusInternalServerError, 1},
		{"", http.StatusOK, 1},
	} {
		w := readBlog(h.app.Handler, "/", map[string]string{"X-Test-Notice": tc.kind})
		requireStatus(t, w, tc.status)
		if strings.Contains(w.Body.String(), "Private notice") != (tc.kind == "notice") || len(h.blog.publicResponses.entries) != tc.cached || loads != i+1 {
			t.Fatalf("%q: notification handling or cache state changed (loads: %d)", tc.kind, loads)
		}
	}
	if acknowledged != 1 {
		t.Fatalf("acknowledged %d times, want 1", acknowledged)
	}
}

func TestPublicResponseCacheRechecksFreshnessAfterNotificationLoad(t *testing.T) {
	h := newHarness(t)
	h.blog.settings.CachePublicResponses = true
	now := time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC)
	advance := publicationClock(h, now)
	cacheExamplePost(t, h, "Original headline", now.Add(-time.Hour))
	cacheExamplePost(t, h, "Scheduled headline", now.Add(time.Second))
	h.app.ContentManager.LoadNotifications = nil
	miss := readBlog(h.app.Handler, "/", nil)
	requireStatus(t, miss, http.StatusOK)
	if len(h.blog.publicResponses.entries) != 1 || !strings.Contains(miss.Body.String(), "Original headline") {
		t.Fatal("did not warm the home page before publication")
	}
	h.app.ContentManager.LoadNotifications = func(*http.Request) ([]messages.Notification, func(http.ResponseWriter) error, error) {
		advance(now.Add(time.Second))
		return nil, nil, nil
	}
	hit := readBlog(h.app.Handler, "/", nil)
	requireStatus(t, hit, http.StatusOK)
	if !strings.Contains(hit.Body.String(), "Scheduled headline") {
		t.Fatal("served expired HTML after notification load")
	}
}

func TestPublicResponseCacheDiscardsInFlightRender(t *testing.T) {
	h := newHarness(t)
	h.blog.settings.CachePublicResponses = true
	started, finish := make(chan struct{}), make(chan struct{})
	handler := h.blog.publicReading(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-finish
		setPublicReadingHeaders(w.Header())
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "old content")
	})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- readBlog(handler, "/", nil) }()
	<-started
	h.blog.invalidatePublicContent()
	close(finish)
	requireStatus(t, <-done, http.StatusOK)
	if len(h.blog.publicResponses.entries) != 0 {
		t.Fatal("a render started before invalidation reentered the cache")
	}
}

func TestPublicResponseCacheBounds(t *testing.T) {
	now := time.Now()
	for _, size := range []int{1, publicResponseBodyLimit} {
		c := publicResponseCache{}
		limit := min(publicResponseLimit, publicResponseCacheLimit/size)
		key := func(i int) publicResponseKey { return publicResponseKey{url: strconv.Itoa(i)} }
		for i := range limit + 1 {
			if i == limit {
				if entry, _ := c.lookup(key(0), now); len(entry.body) != size {
					t.Fatal("initial cache entry missing")
				}
			}
			c.store(0, publicResponse{key: key(i), body: make([]byte, size), expires: now.Add(publicResponseTTL)})
		}
		if len(c.entries) != limit || c.bytes != size*limit || c.entries[key(0)] == nil || c.entries[key(1)] != nil {
			t.Fatal("cache exceeded its limit or evicted the wrong entry")
		}
		if entry, _ := c.lookup(key(0), now.Add(publicResponseTTL)); entry.body != nil || c.entries[key(0)] != nil {
			t.Fatal("expired entry still available")
		}
	}
}

func TestPublicResponseCacheKeepsNewerConcurrentEntry(t *testing.T) {
	c := publicResponseCache{}
	key := publicResponseKey{url: "/"}
	now := time.Now()
	c.store(0, publicResponse{key: key, body: []byte("newer"), expires: now.Add(publicResponseTTL)})
	c.store(0, publicResponse{key: key, body: []byte("older"), expires: now.Add(time.Second)})
	if entry, _ := c.lookup(key, now.Add(time.Second)); string(entry.body) != "newer" {
		t.Fatalf("lookup = %q, want the newer response", entry.body)
	}
}

type cacheBenchmarkWriter struct {
	header http.Header
	status int
}

func (w *cacheBenchmarkWriter) Header() http.Header    { return w.header }
func (w *cacheBenchmarkWriter) WriteHeader(status int) { w.status = status }
func (w *cacheBenchmarkWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return len(p), nil
}

func BenchmarkPublicResponseCache(b *testing.B) {
	for _, name := range []string{"uncached", "cold", "warm"} {
		b.Run(name, func(b *testing.B) {
			h := startHarness(b, harnessConfig(b, 10))
			if err := h.blog.access.setup.finish(b.Context()); err != nil {
				b.Fatal(err)
			}
			post := cacheExamplePost(b, h, "Benchmark post", time.Now().Add(-time.Hour))
			destination := "https://blog.example/post/s/" + post.Slug
			h.blog.settings.CachePublicResponses = name != "uncached"
			w := cacheBenchmarkWriter{header: make(http.Header)}
			h.app.Handler.ServeHTTP(&w, httptest.NewRequest(http.MethodGet, destination, nil))
			if w.status != http.StatusOK || (len(h.blog.publicResponses.entries) != 0) != h.blog.settings.CachePublicResponses {
				b.Fatal("benchmark warm-up did not exercise the expected path")
			}
			b.ReportAllocs()
			for b.Loop() {
				if name == "cold" {
					h.blog.publicResponses.invalidate()
				}
				clear(w.header)
				w.status = 0
				h.app.Handler.ServeHTTP(&w, httptest.NewRequest(http.MethodGet, destination, nil))
			}
		})
	}
}
