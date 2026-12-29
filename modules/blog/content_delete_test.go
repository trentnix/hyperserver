package blog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func (h *harness) submitDelete(t *testing.T, path string, hx bool) *httptest.ResponseRecorder {
	t.Helper()
	return h.request("POST", path, url.Values{"version": {h.formVersion(t, path, hx)}}, hx)
}

func TestContentDeleteRequiresConfirmedVersion(t *testing.T) {
	for _, kind := range []string{"post", "page"} {
		for _, hx := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/htmx=%t", kind, hx), func(t *testing.T) {
				h := registeredBrowserHarness(t)
				h.login(t)
				ctx := t.Context()
				store := h.blog.posts.(*sqliteRepository)
				id, version, err := saveRevisionContent(ctx, store, kind, "", 0, Revision{Title: "Original"})
				if err != nil {
					t.Fatal(err)
				}
				path, review := "/post/delete/"+id, "/post/id/"+id
				if kind == "page" {
					path, review = "/pages/delete/"+id, "/page/renamed"
				}
				confirmed := h.formVersion(t, path, hx)
				for _, invalid := range []url.Values{nil, {"version": {"0"}}, {"version": {"invalid"}}, {"version": {confirmed, confirmed}}} {
					w := h.request("POST", path+"?version="+confirmed, invalid, hx)
					requireStatus(t, w, http.StatusBadRequest)
					body := w.Body.String()
					if !strings.Contains(body, `id="delete-title"`) || strings.Contains(body, `action="`+path+`"`) {
						t.Fatal("invalid confirmation must explain the error without offering another delete", body)
					}
					if !hx && !strings.Contains(body, `href="`+path+`"`) {
						t.Fatal("invalid standalone confirmation must allow reopening", body)
					}
				}

				// Another editor saves after the confirmation was opened.
				if kind == "page" {
					_, err = savePageFixture(store, ctx, Page{ID: id, Version: version, Title: "Updated", Slug: "renamed"})
				} else {
					_, err = savePostFixture(store, ctx, Post{ID: id, Version: version, Title: "Updated", Slug: "renamed", Draft: true})
				}
				if err != nil {
					t.Fatal(err)
				}
				w := h.request("POST", path, url.Values{"version": {confirmed}}, hx)
				requireStatus(t, w, http.StatusConflict)
				body := w.Body.String()
				if !strings.Contains(body, "Nothing was deleted.") || !strings.Contains(body, `href="`+review+`"`) || strings.Contains(body, `action="`+path+`"`) {
					t.Fatal("stale confirmation must offer review instead of another delete", body)
				}
				if hx && (strings.Contains(body, "<dialog") || !strings.Contains(body, `id="`+kind+`-delete-confirmation"`) || strings.Contains(body, "data-close-dialog")) {
					t.Fatal("stale confirmation must replace only the dialog contents", body)
				}
				history, err := store.ListRevisions(ctx, kind, id)
				if err != nil || len(history) != 2 || history[0].Title != "Updated" || history[1].Title != "Original" {
					t.Fatal("stale deletion changed history", history, err)
				}
				requireStatus(t, h.request("GET", review, nil, false), http.StatusOK)
				requireStatus(t, h.submitDelete(t, path, false), http.StatusSeeOther)
			})
		}
	}
}

// deleteRequest submits a newly created item with the browser's current URL.
func (h *harness) deleteRequest(path, current string, hx, history bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://blog.example"+path, strings.NewReader("version=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("HX-Current-URL", current)
	if hx {
		r.Header.Set("HX-Request", "true")
	}
	if history {
		r.Header.Set("HX-History-Restore-Request", "true")
	}
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	return w
}

// TestContentDeleteResponses covers list fragments, detail-page redirects, ordinary
// forms, repeat submissions, and invalid current URLs for both content types.
func TestContentDeleteResponses(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	h.login(t)
	for _, kind := range []string{"post", "page"} {
		listPath, prefix := "/post/manage", "/post"
		if kind == "page" {
			listPath, prefix = "/pages", "/pages"
		}
		for i, tc := range []struct {
			name, current      string
			hx, history, event bool
		}{
			{"list", "https://blog.example" + listPath, true, false, true},
			{"filtered list", "https://blog.example" + listPath + "?q=needle", true, false, true},
			{"ordinary form", "https://blog.example" + listPath, false, false, false},
			{"detail", "https://blog.example/post/s/example", true, false, false},
			{"missing current URL", "", true, false, false},
			{"malformed current URL", "%", true, false, false},
			{"history request", "https://blog.example" + listPath, true, true, false},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				slug := fmt.Sprintf("delete-%s-%d", kind, i)
				var id string
				if kind == "post" {
					p, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: slug, Title: "Needle post", Draft: true})
					if err != nil {
						t.Fatal(err)
					}
					id = p.ID
				} else {
					p, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: slug, Title: "Needle page"})
					if err != nil {
						t.Fatal(err)
					}
					id = p.ID
				}
				path := prefix + "/delete/" + id
				if tc.event {
					confirmation := h.request("GET", path, nil, true)
					if !strings.Contains(confirmation.Body.String(), `hx-sync="this:drop"`) || !strings.Contains(confirmation.Body.String(), `hx-disable="find button[type=submit]"`) {
						t.Fatal("delete submissions must drop duplicates without sharing the navigation scope")
					}
				}
				w := h.deleteRequest(path, tc.current, tc.hx, tc.history)
				if tc.event {
					requireStatus(t, w, http.StatusOK)
					if w.Header().Get("HX-Retarget") != "#management-results" || w.Header().Get("HX-Reswap") != "innerHTML show:none" || w.Header().Get("HX-Redirect") != "" || w.Header().Get("Location") != "" {
						t.Fatal("list deletion must update results without navigating", w.Header())
					}
					body := w.Body.String()
					if strings.Contains(body, `data-content-id="`+id+`"`) || !strings.Contains(body, `data-result-count=`) || !strings.Contains(body, `id="dialog-host" hx-swap-oob="innerHTML"`) || !strings.Contains(body, "deleted.") {
						t.Fatal("deletion must render the remaining results, notification, and dialog dismissal", body)
					}
					if tc.name == "filtered list" && !strings.Contains(body, "No "+kind+"s match your search.") {
						t.Fatal("deletion lost the active search")
					}
				} else {
					status, header := http.StatusSeeOther, "Location"
					if tc.hx && !tc.history {
						status, header = http.StatusOK, "HX-Redirect"
					}
					requireStatus(t, w, status)
					if w.Header().Get(header) != listPath || w.Header().Get("HX-Trigger") != "" {
						t.Fatal("deletion must redirect to the fixed management path", w)
					}
				}
				if w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("deletion response is cacheable")
				}
				repeated := h.deleteRequest(path, tc.current, tc.hx, tc.history)
				requireStatus(t, repeated, http.StatusNotFound)
				if repeated.Header().Get("HX-Trigger") != "" {
					t.Fatal("repeat deletion emitted a success event")
				}
			})
		}
	}
}

// TestContentDeleteListFailures leaves rows intact when authorization, page
// hierarchy rules, or storage prevent a deletion.
func TestContentDeleteListFailures(t *testing.T) {
	h := newHarness(t)
	post, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: "delete-protected", Title: "Protected", Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/post/delete/" + post.ID, "/pages/delete/" + h.projectsID} {
		w := h.deleteRequest(path, "https://blog.example/pages", true, false)
		if w.Header().Get("HX-Trigger") != "" {
			t.Fatal("anonymous deletion emitted success")
		}
	}
	if _, err := h.blog.posts.GetByID(t.Context(), post.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.blog.pageStore.GetPageByID(t.Context(), h.projectsID, true); err != nil {
		t.Fatal(err)
	}
	h.register(t)
	h.verify(t)
	h.login(t)
	if _, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "protected-child", Title: "Child", ParentID: h.projectsID}); err != nil {
		t.Fatal(err)
	}
	w := h.deleteRequest("/pages/delete/"+h.projectsID, "https://blog.example/pages", true, false)
	requireStatus(t, w, http.StatusConflict)
	if w.Header().Get("HX-Trigger") != "" || !strings.Contains(w.Body.String(), "Cannot delete page") {
		t.Fatal("blocked page deletion must keep its error dialog")
	}
	h.blog.posts = failedContentDelete{h.blog.posts}
	h.blog.pageStore = unavailablePages{}
	for _, tc := range []struct{ path, current string }{
		{"/post/delete/" + post.ID, "https://blog.example/post/manage"},
		{"/pages/delete/" + h.projectsID, "https://blog.example/pages"},
	} {
		w := h.deleteRequest(tc.path, tc.current, true, false)
		requireStatus(t, w, http.StatusInternalServerError)
		if w.Header().Get("HX-Trigger") != "" || strings.Contains(w.Body.String(), "private failure") {
			t.Fatal("failed deletion emitted success or exposed storage details")
		}
	}
}

type failedContentDelete struct{ repository }

func (failedContentDelete) Delete(context.Context, string, int64) error {
	return errors.New("private failure")
}

type failedManagementRead struct{ repository }

func (failedManagementRead) ListMetadata(context.Context) ([]Post, error) {
	return nil, errors.New("private list failure")
}

// TestContentDeletedRefreshFailure distinguishes a committed deletion from a failed refresh.
func TestContentDeletedRefreshFailure(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	h.login(t)
	p, err := savePostFixture(h.blog.posts, t.Context(), Post{Title: "Delete me", Slug: "delete-refresh", Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	h.blog.posts = failedManagementRead{h.blog.posts}
	w := h.deleteRequest("/post/delete/"+p.ID, "https://blog.example/post/manage", true, false)
	requireStatus(t, w, http.StatusInternalServerError)
	if !strings.Contains(w.Body.String(), "Content deleted, but the list could not be refreshed.") || strings.Contains(w.Body.String(), "private list failure") || w.Header().Get("HX-Retarget") != "" {
		t.Fatal("refresh failure must explain the committed deletion and retain the error target", w.Body.String())
	}
	if _, err := h.blog.posts.GetByID(t.Context(), p.ID, true); !errors.Is(err, errNotFound) {
		t.Fatal("deletion did not commit", err)
	}
}
