package blog

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/pkg/services/session"
)

func TestPublishDraftPreview(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(strconv.FormatBool(hx), func(t *testing.T) {
			h := usersHarness(t)
			p, err := h.blog.persistPost(t.Context(), Post{Title: "Preview draft", Summary: "Summary", Markdown: "Stored writing.", Tags: "example", Draft: true})
			if err != nil {
				t.Fatal(err)
			}
			path := "/post/publish/" + p.ID
			preview := h.request("GET", "/post/s/"+p.Slug, nil, hx)
			requireStatus(t, preview, http.StatusOK)
			if !strings.Contains(preview.Body.String(), `action="`+path+`"`) || !strings.Contains(preview.Body.String(), `name="version" value="1"`) {
				t.Fatal("draft preview lacks a versioned publish form")
			}
			// Prime public caches before publishing.
			h.request("GET", "/posts", nil, false)
			h.request("GET", "/posts/recent", nil, false)
			h.request("GET", "/rss", nil, false)
			response := h.request("POST", path, url.Values{"version": {"1"}, "title": {"Injected title"}, "content": {"Injected body"}}, hx)
			status, header := http.StatusSeeOther, "Location"
			if hx {
				status, header = http.StatusOK, "HX-Redirect"
			}
			requireStatus(t, response, status)
			if response.Header().Get(header) != "/post/s/"+p.Slug {
				t.Fatal("publish did not redirect to the post")
			}
			published, err := h.blog.posts.GetByID(t.Context(), p.ID, false)
			if err != nil || published.Draft || published.Published.IsZero() || published.Version != p.Version+1 {
				t.Fatalf("draft was not published: %+v, %v", published, err)
			}
			if published.Title != p.Title || published.Markdown != p.Markdown || published.Summary != p.Summary || published.Tags != p.Tags || published.AuthorID != p.AuthorID {
				t.Fatal("publishing changed stored writing or ownership")
			}
			requireStatus(t, h.request("POST", path, url.Values{"version": {"1"}}, hx), http.StatusConflict)
			if strings.Contains(h.request("GET", "/post/s/"+p.Slug, nil, hx).Body.String(), "action-publish") {
				t.Fatal("published post still offers Publish")
			}
			h.cookies = make(map[string]*http.Cookie)
			for _, path := range []string{"/post/s/" + p.Slug, "/posts", "/posts/recent", "/rss"} {
				response := h.request("GET", path, nil, false)
				requireStatus(t, response, http.StatusOK)
				if !strings.Contains(response.Body.String(), p.Title) {
					t.Fatalf("published post missing from %s", path)
				}
			}
		})
	}
}

func TestPublishDraftFailures(t *testing.T) {
	for _, test := range []struct {
		name    string
		version string
		status  int
	}{
		{"missing version", "", http.StatusBadRequest},
		{"invalid version", "bad", http.StatusBadRequest},
		{"stale version", "1", http.StatusConflict},
		{"scheduled", "1", http.StatusConflict},
		{"storage failure", "1", http.StatusInternalServerError},
		{"anonymous", "1", http.StatusForbidden},
		{"other writer", "1", http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := usersHarness(t)
			p := Post{Title: "Private writing", Markdown: "Keep private.", Draft: true}
			if test.name == "scheduled" {
				p.Draft, p.Published = false, time.Now().Add(24*time.Hour)
			}
			p, err := h.blog.persistPost(t.Context(), p)
			if err != nil {
				t.Fatal(err)
			}
			if test.name == "storage failure" {
				h.blog.posts = failingRepository{h.blog.posts}
			}
			if test.name == "stale version" {
				p.Title = "Newer writing"
				p, err = h.blog.persistPost(t.Context(), p)
				if err != nil {
					t.Fatal(err)
				}
			}
			if test.name == "other writer" {
				registeredPoster(t, h)
			}
			if test.name == "anonymous" {
				h.cookies = make(map[string]*http.Cookie)
			}
			for _, hx := range []bool{false, true} {
				response := h.request("POST", "/post/publish/"+p.ID, url.Values{"version": {test.version}}, hx)
				requireStatus(t, response, test.status)
				if response.Header().Get("HX-Redirect") != "" || strings.Contains(response.Body.String(), "private storage failure") {
					t.Fatal("failed publication redirected or exposed storage details")
				}
			}
			stored, err := h.blog.posts.GetByID(t.Context(), p.ID, true)
			if err != nil || stored != p {
				t.Fatal("rejected publication changed the post", err)
			}
		})
	}
}

func TestPosterPublishesOwnDraft(t *testing.T) {
	h := usersHarness(t)
	poster := registeredPoster(t, h)
	p, err := h.blog.persistPost(t.Context(), Post{Title: "My draft", Markdown: "My writing.", Draft: true, AuthorID: poster.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.request("GET", "/post/s/"+p.Slug, nil, false).Body.String(), "action-publish") {
		t.Fatal("Poster cannot publish their draft from its preview")
	}
	requireStatus(t, h.request("POST", "/post/publish/"+p.ID, url.Values{"version": {"1"}}, false), http.StatusSeeOther)
	stored, err := h.blog.posts.GetByID(t.Context(), p.ID, false)
	if err != nil || stored.AuthorID != poster.ID {
		t.Fatal("Poster publication failed or changed ownership", err)
	}
}

func TestPublishingAndRecoveryPaths(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	h.login(t)
	post := url.Values{"title": {"First <script>"}, "slug": {"first-post"}, "summary": {"Summary & details"}, "content": {"# Hello\n<script>alert(1)</script>\n\n[bad](javascript:alert(1))"}}
	w := h.request("POST", "/post", post, true)
	requireStatus(t, w, http.StatusOK)
	if w.Header().Get("HX-Redirect") != "/post/s/first-post" {
		t.Fatal("missing HTMX redirect")
	}
	w = h.request("GET", "/post/s/first-post", nil, false)
	requireStatus(t, w, http.StatusOK)
	if strings.Contains(w.Body.String(), "<script>alert(1)") || strings.Contains(w.Body.String(), `href="javascript:`) || !strings.Contains(w.Body.String(), "First &lt;script&gt;") {
		t.Fatal("post HTML is unsafe")
	}
	match := regexp.MustCompile(`/post/update/([A-Za-z0-9]+)`).FindStringSubmatch(w.Body.String())
	if len(match) != 2 {
		t.Fatal("missing edit link")
	}
	id := match[1]
	h.publish(t, "first-post")
	requireStatus(t, h.request("POST", "/post", post, true), http.StatusConflict)
	post.Set("title", "")
	w = h.submitEditor(t, "/post/"+id, post, true)
	requireStatus(t, w, http.StatusUnprocessableEntity)
	if strings.Contains(w.Body.String(), "post-form") {
		t.Fatal("validation replaces the editor and loses its draft")
	}
	post.Set("title", "Edited")
	post.Set("published", "on")
	requireStatus(t, h.submitEditor(t, "/post/"+id, post, false), http.StatusSeeOther)
	w = h.request("GET", "/rss", nil, false)
	requireStatus(t, w, http.StatusOK)
	var feed feed
	if err := xml.Unmarshal(w.Body.Bytes(), &feed); err != nil || len(feed.Channel.Items) != 1 || feed.Channel.Items[0].Title != "Edited" {
		t.Fatalf("invalid RSS: %v", err)
	}
	if feed.Channel.Items[0].Link != "https://blog.example/post/s/first-post" {
		t.Fatal("incorrect public feed URL")
	}
	requireStatus(t, h.request("POST", "/post/preview", url.Values{"content": {strings.Repeat("x", components.MaxMarkdownBytes+1)}}, false), http.StatusRequestEntityTooLarge)
	requireStatus(t, h.submitDelete(t, "/post/delete/"+id, false), http.StatusSeeOther)
	requireStatus(t, h.request("POST", "/post/"+id, post, false), http.StatusNotFound)
	requireStatus(t, h.request("GET", "/post/id/"+id, nil, false), http.StatusNotFound)
}

type failingRepository struct{ repository }

func (failingRepository) Save(context.Context, Post, []string) (Post, error) {
	return Post{}, errors.New("private storage failure")
}

func TestSaveFailurePreservesDraft(t *testing.T) {
	h := newHarness(t)
	m := &module{
		app: h.app.ApplicationServer, views: h.blog.views, settings: h.blog.settings,
		access: h.blog.access, posts: failingRepository{}, tags: h.blog.tags,
		series: h.blog.series, media: h.blog.media,
	}
	for _, hx := range []bool{false, true} {
		r := httptest.NewRequest("POST", "/post", strings.NewReader(url.Values{"title": {"Unsaved title"}, "content": {"Unsaved Markdown"}}.Encode()))
		r = r.WithContext(adminWritingContext(r.Context()))
		r = session.AddSessionManagerToRequestContext(r, h.app.Sessions)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if hx {
			r.Header.Set("HX-Request", "true")
		}
		w := httptest.NewRecorder()
		m.save(w, r)
		requireStatus(t, w, http.StatusInternalServerError)
		if strings.Contains(w.Body.String(), "private storage") {
			t.Fatal("storage details exposed")
		}
		if !hx && !strings.Contains(w.Body.String(), "Unsaved Markdown") {
			t.Fatal("ordinary failure lost the draft")
		}
		if hx && strings.Contains(w.Body.String(), "post-form") {
			t.Fatal("HTMX failure replaced the editor")
		}
		if !strings.Contains(w.Body.String(), `data-error-fields=""`) {
			t.Fatal("storage failure must not mark fields invalid")
		}
	}
}

func TestPublishingAuthorizationAndCSRF(t *testing.T) {
	h := newHarness(t)
	paths := []string{"/post", "/post/example", "/post/delete/example", "/post/preview", "/post/component-settings", "/post/images/upload"}
	for _, path := range paths {
		status := http.StatusForbidden
		if path == "/post/images/upload" {
			status = http.StatusUnauthorized
		}
		requireStatus(t, h.request("POST", path, url.Values{}, false), status)
	}
	h.register(t)
	h.login(t)
	for _, path := range paths {
		requireStatus(t, h.request("POST", path, url.Values{}, false), http.StatusForbidden)
	}
	h.verify(t)
	r := httptest.NewRequest("POST", "https://blog.example/post", strings.NewReader("title=Hello&content=World"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://attacker.example")
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)
}
