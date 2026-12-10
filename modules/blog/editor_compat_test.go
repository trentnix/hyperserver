package blog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestOpenEditorJSONCompatibility(t *testing.T) {
	h := embedTestHarness(t)
	h.login(t)
	first, second := seriesPost(t, h, "Rollout first"), seriesPost(t, h, "Rollout second")
	series, err := h.blog.writeSeries(adminWritingContext(t.Context()), Series{Title: "Rollout series"}, []string{first.ID})
	if err != nil {
		t.Fatal(err)
	}
	audio := testAudio(t, h)
	check := func(path, accept string, status int, want any) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "https://blog.example"+path, nil)
		r.Header.Set("Accept", accept)
		for _, cookie := range h.cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.app.Handler.ServeHTTP(w, r)
		requireStatus(t, w, status)
		if w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: expected uncached JSON, got %v", path, w.Header())
		}
		encoded, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		var got, expected any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(encoded, &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("%s: got %s, want %s", path, w.Body.Bytes(), encoded)
		}
	}
	check("/post/related?q=Rollout&ids="+first.ID, "*/*", http.StatusOK, map[string]any{
		"choices":  []map[string]string{{"id": second.ID, "title": second.Title, "kind": "Post"}},
		"selected": []map[string]string{{"id": first.ID, "title": first.Title, "kind": "Post"}},
	})
	check("/post/related?q=", "*/*", http.StatusOK, map[string]any{"choices": []any{}, "selected": []any{}})
	check("/post/series?q=Rollout+series", "*/*", http.StatusOK, []map[string]any{
		{"id": series.ID, "title": series.Title, "count": 1, "posts": []string{first.Title}},
	})
	check("/post/series?choices=1&q=Rollout", "*/*", http.StatusOK, map[string]any{
		"posts": []map[string]string{{"id": second.ID, "title": second.Title}}, "selected": []any{},
	})
	source := componentJSON(seriesContent{Title: series.Title, Posts: []string{first.ID, second.ID}})
	check("/post/series/"+second.ID+"?collection="+series.ID, "*/*", http.StatusOK, map[string]any{
		"id": series.ID, "version": series.Version, "source": source, "baseline": seriesBaseline(series.ID, source),
	})
	check("/post/files", "*/*", http.StatusOK, []postDownload{{ID: audio.ID, Label: "Review recording.mp3", Size: audio.Size}})
	for _, destination := range []string{testEmbedURL, "https://other.example.test/demo"} {
		path := embedFramePath + "?" + url.Values{"title": {"Chart"}, "url": {destination}}.Encode()
		check(path, "application/json", http.StatusOK, map[string]any{"url": destination, "allowed": destination == testEmbedURL})
	}
	check(embedFramePath+"?title=Chart", "application/json", http.StatusBadRequest, map[string]string{"message": "Enter an HTTPS embed URL and title to preview it."})
	fields := url.Values{"id": {"embed"}, "source": {`{}`}}
	response := h.request(http.MethodPost, "/post/component-settings", fields, false)
	requireStatus(t, response, http.StatusUnprocessableEntity)
	var failure map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || !strings.Contains(failure["error"], "HTTPS embed URL") || response.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("legacy validation must return the specific JSON error: %v %v", response, err)
	}
	h.cookies = nil
	check("/post/files", "*/*", http.StatusUnauthorized, map[string]string{"code": "authentication_required", "error": "Sign in again to add files or link previews."})
	for _, path := range []string{"/post/related?q=Rollout", "/post/series?q=Rollout"} {
		response := h.request(http.MethodGet, path, nil, false)
		requireStatus(t, response, http.StatusForbidden)
		if strings.Contains(response.Body.String(), series.Title) {
			t.Fatalf("signed-out request exposed editor data: %s", path)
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
