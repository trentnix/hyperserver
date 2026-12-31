package blog

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestEditorHTMLResponses(t *testing.T) {
	h := embedTestHarness(t)
	h.login(t)
	post := seriesPost(t, h, "Editor choice")
	for _, tc := range []struct{ path, marker string }{
		{"/post/related?q=Editor", "data-post-picker-metadata"},
		{"/post/series?choices=1&q=Editor", "data-post-picker-metadata"},
		{"/post/series?q=Editor", "data-series-search-response"},
		{"/post/series/" + post.ID, "data-series-selection-response"},
	} {
		w := h.request(http.MethodGet, tc.path, nil, false)
		requireStatus(t, w, http.StatusOK)
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), tc.marker) {
			t.Errorf("%s: expected an uncached HTML fragment with %s", tc.path, tc.marker)
		}
	}
	fields := url.Values{"id": {"embed"}, "source": {`{}`}}
	w := h.request(http.MethodPost, "/post/component-settings", fields, false)
	requireStatus(t, w, http.StatusUnprocessableEntity)
	if !strings.Contains(w.Body.String(), "data-component-settings-error") || !strings.Contains(w.Body.String(), "HTTPS embed URL") {
		t.Fatal("expected inline validation feedback")
	}
	requireStatus(t, h.request(http.MethodGet, "/post/files", nil, false), http.StatusNotFound)

	// The public frame enforces its origin policy regardless of Accept.
	target := url.Values{"title": {"Chart"}, "url": {"https://other.example.test/demo"}}
	r := httptest.NewRequest(http.MethodGet, embedFramePath+"?"+target.Encode(), nil)
	r.Header.Set("Accept", "application/json")
	w = httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)

	h.cookies = nil
	for _, path := range []string{"/post/related?q=Editor", "/post/series?q=Editor"} {
		w := h.request(http.MethodGet, path, nil, false)
		requireStatus(t, w, http.StatusUnauthorized)
		if strings.Contains(w.Body.String(), post.Title) {
			t.Fatalf("signed-out request exposed editor data: %s", path)
		}
	}
}

func TestPickerRenderFailure(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	for _, tc := range []struct{ view, path string }{
		{"postPickerChoices", "/post/related?q=post"},
		{"seriesSearchResults", "/post/series?q=series"},
		{"seriesSelection", "/post/series?collection=new"},
	} {
		view := h.blog.views[tc.view]
		delete(h.blog.views, tc.view)
		w := h.request(http.MethodGet, tc.path, nil, true)
		h.blog.views[tc.view] = view
		requireStatus(t, w, http.StatusInternalServerError)
		if w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") ||
			strings.TrimSpace(w.Body.String()) != "Unable to check the editor. Try again." {
			t.Errorf("%s: expected a private plain-text error, got %v %s", tc.path, w.Header(), w.Body)
		}
	}
}

func TestBrowserStaleEditorNavigation(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	if browser == "" {
		t.Skip("set HS_TEST_FIREFOX=firefox to check the editor across deployments")
	}
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/stale-editor.js", startPath: "/post/create", authenticated: true, earlyScript: true,
		setup: func(t *testing.T) *harness {
			h := registeredBrowserHarness(t)
			h.login(t)
			return h
		},
	})
}

func TestEditorVersionNavigation(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	post := seriesPost(t, h, "Editor version fixture")
	version := h.blog.site.editorVersion
	for _, path := range []string{"/post/create", "/post/update/" + post.ID + "?returnTo=%2Fposts", "/pages/create", "/pages/update/" + h.projectsID} {
		for _, header := range []string{"", "obsolete", version} {
			for _, history := range []bool{false, true} {
				r := httptest.NewRequest(http.MethodGet, "https://blog.example"+path, nil)
				r.Header.Set("HX-Request", "true")
				if history {
					r.Header.Set("HX-History-Restore-Request", "true")
				}
				if header != "" {
					r.Header.Set(editorVersionHeader, header)
				}
				for _, cookie := range h.cookies {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(w, r)
				requireStatus(t, w, http.StatusOK)
				if header != version {
					if w.Header().Get("HX-Redirect") != path || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
						t.Fatalf("stale editor request %s did not navigate: %v", path, w.Header())
					}
				} else if w.Header().Get("HX-Redirect") != "" || !strings.Contains(w.Body.String(), "data-post-components") {
					t.Fatalf("matching editor request %s did not render the editor: %v", path, w.Header())
				}
			}
		}
	}
	for _, path := range []string{"js/admin.js", "js/component-editors.js"} {
		requireStatus(t, h.request(http.MethodGet, "/assets/"+version+"/"+path, nil, false), http.StatusOK)
	}
}
