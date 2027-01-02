package blog

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func placementMarker(kind string) string { return "<!-- hyperserver:component " + kind + " -->" }

func requireEditorFragment(t *testing.T, body, tag, marker string) {
	t.Helper()
	body = strings.TrimSpace(body)
	context := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(body), context)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(body, "<"+tag) || len(nodes) != 1 || nodes[0].Data != tag ||
		!slices.ContainsFunc(nodes[0].Attr, func(a html.Attribute) bool { return a.Key == marker }) {
		t.Fatalf("expected a single <%s> with %s, got %.300s", tag, marker, body)
	}
}

func TestPlacedComponentsPreviewAndFeed(t *testing.T) {
	h := embedTestHarness(t)
	h.login(t)
	fields := url.Values{
		"title": {"Placed embed"}, "slug": {"placed-embed"}, "published": {"on"},
		"content": {"Introduction.\n\n" + placementMarker("embed") + "\n\nConclusion."},
		"embed":   {writing.JSON(components.Embed{URL: testEmbedURL, Title: "Placed chart"})}, "componentOrder": {`["embed"]`},
	}
	check := func(body string) {
		t.Helper()
		first, embed, last := strings.Index(body, "Introduction."), strings.Index(body, "Open Placed chart"), strings.Index(body, "Conclusion.")
		if first < 0 || embed <= first || last <= embed {
			t.Fatalf("embed rendered out of place: %s", body)
		}
	}
	preview := h.request("POST", "/post/preview", fields, false)
	requireStatus(t, preview, http.StatusOK)
	check(preview.Body.String())
	preview = h.request("POST", "/post/preview", fields, true)
	requireStatus(t, preview, http.StatusOK)
	requireEditorFragment(t, preview.Body.String(), "div", "data-writing-preview-result")
	check(preview.Body.String())
	requireStatus(t, h.request("POST", "/post", fields, false), http.StatusSeeOther)
	page := h.request("GET", "/post/s/placed-embed", nil, false)
	requireStatus(t, page, http.StatusOK)
	check(page.Body.String())
	response := h.request("GET", "/rss", nil, false)
	requireStatus(t, response, http.StatusOK)
	var rss feed
	if err := xml.Unmarshal(response.Body.Bytes(), &rss); err != nil || len(rss.Channel.Items) != 1 {
		t.Fatalf("expected the published post in the feed: %v", err)
	}
	check(rss.Channel.Items[0].Content)
}

func TestWritingLimitIncludesComponents(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	form := url.Values{
		"title": {"Ferry"}, "version": {"0"},
		"componentOrder": {`["expandable-details"]`},
		"details":        {`{"title":"Times","body":"Evenings"}`},
	}
	joined, err := components.Join("é", components.Form(form))
	if err != nil {
		t.Fatal(err)
	}
	body := "é" + strings.Repeat("x", components.MaxMarkdownBytes-len(joined))
	form.Set("content", body)
	requireStatus(t, h.request("POST", "/post/preview", form, true), http.StatusOK)
	form.Set("content", body+"x")
	for _, path := range []string{"/post/preview", "/post", "/pages"} {
		w := h.request("POST", path, form, true)
		requireStatus(t, w, http.StatusUnprocessableEntity)
		if !strings.Contains(w.Body.String(), markdownValidationMessage) {
			t.Errorf("%s did not explain the combined size limit", path)
		}
	}
	form.Del("componentOrder")
	preview := h.request("POST", "/post/preview", form, true)
	requireStatus(t, preview, http.StatusUnprocessableEntity)
	if !strings.Contains(preview.Body.String(), markdownValidationMessage) {
		t.Error("preview ignored components without an explicit order")
	}
}

func TestWritingFeedbackFragments(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	markup := "<script>test</script>"
	preview := h.request("POST", "/post/preview", url.Values{"content": {"# Draft"},
		"componentOrder": {`["embed"]`}, "embed": {""}}, true)
	requireStatus(t, preview, http.StatusUnprocessableEntity)
	requireEditorFragment(t, preview.Body.String(), "div", "data-writing-preview-result")
	if body := preview.Body.String(); !strings.Contains(body, `role="alert"`) || !strings.Contains(body, "Enter an embed URL and title") {
		t.Fatal("preview validation must return scoped HTML feedback", body)
	}
	for _, tc := range []struct {
		id, source, message string
		status              int
	}{
		{"embed", writing.JSON(components.Embed{URL: testEmbedURL, Title: markup}), "", http.StatusNoContent},
		{"embed", "", "Enter an embed URL and title", http.StatusUnprocessableEntity},
		{markup, "", "Unknown component", http.StatusBadRequest},
	} {
		response := h.request("POST", "/post/component-settings", url.Values{"id": {tc.id}, "source": {tc.source}}, true)
		requireStatus(t, response, tc.status)
		body := response.Body.String()
		if tc.status == http.StatusNoContent {
			if body != "" {
				t.Fatal("successful validation must not send a replacement", body)
			}
			continue
		}
		requireEditorFragment(t, body, "p", "data-component-settings-error")
		if !strings.Contains(body, tc.message) || strings.Contains(body, markup) {
			t.Fatal("settings validation must return escaped inline feedback", body)
		}
	}
}

func TestWritingFeedbackAccess(t *testing.T) {
	h := embedTestHarness(t)
	for _, endpoint := range []struct{ path, view, tag, marker string }{
		{"/post/preview", "writingPreview", "div", "data-writing-preview-result"},
		{"/post/component-settings", "componentSettingsError", "p", "data-component-settings-error"},
	} {
		t.Run(endpoint.path, func(t *testing.T) {
			response := h.request(http.MethodPost, endpoint.path, url.Values{}, true)
			requireStatus(t, response, http.StatusUnauthorized)
			requireEditorFragment(t, response.Body.String(), endpoint.tag, endpoint.marker)
			if body := response.Body.String(); !strings.Contains(body, `href="/login" target="_blank"`) || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("expected an uncached sign-in prompt for the editor", body)
			}

			request := httptest.NewRequest(http.MethodPost, endpoint.path, nil)
			request.Header.Set("HX-Request", "true")
			request = user.AddUserToRequestContext(request, &user.User{ID: "non-writer", Email: "reader@example.test", Verified: true})
			guard := h.blog.requireEditorFeedback(func(http.ResponseWriter, *http.Request) { t.Error("non-writer reached the editor") }, endpoint.view)
			response = httptest.NewRecorder()
			guard.ServeHTTP(response, request)
			requireStatus(t, response, http.StatusForbidden)
			requireEditorFragment(t, response.Body.String(), endpoint.tag, endpoint.marker)
			if body := response.Body.String(); !strings.Contains(body, "permission") || strings.Contains(body, `href="/login"`) {
				t.Fatal("expected an access-denied message, not a sign-in prompt", body)
			}
		})
	}
}

func TestComponentPositionAcceptsDraftOverSaveLimit(t *testing.T) {
	h := embedTestHarness(t)
	h.login(t)
	body := strings.Repeat("x", components.MaxMarkdownBytes) + "\n\n" + placementMarker("embed")
	response := h.request("POST", "/post/component-position", url.Values{"content": {body}}, false)
	requireStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"embed":2`) {
		t.Fatalf("could not locate the marker in a draft over the save limit: %s", response.Body.String())
	}
}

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
	requireEditorFragment(t, w.Body.String(), "p", "data-component-settings-error")
	if !strings.Contains(w.Body.String(), "HTTPS embed URL") {
		t.Fatal("expected inline validation feedback")
	}
	requireStatus(t, h.request(http.MethodGet, "/post/files", nil, false), http.StatusNotFound)

	// The public frame enforces its origin policy regardless of Accept.
	target := url.Values{"title": {"Chart"}, "url": {"https://other.example.test/demo"}}
	r := httptest.NewRequest(http.MethodGet, components.EmbedFramePath+"?"+target.Encode(), nil)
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
	h := registeredHarness(t)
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

func TestEditorVersionNavigation(t *testing.T) {
	h := registeredHarness(t)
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
