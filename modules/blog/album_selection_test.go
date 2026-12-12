package blog

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAlbumSelection(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	first := mediaUpload(t, h.blog, "First")
	second := mediaUpload(t, h.blog, "Second")
	missing := strings.Repeat("f", 64) + ".png"
	const path = "/post/album-selection"
	for _, hx := range []bool{false, true} {
		response := h.request("POST", path, url.Values{"image": {second.ID, first.ID}}, hx)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		if !strings.Contains(body, "data-album-selection-ready") || strings.Index(body, second.ID) > strings.Index(body, first.ID) || strings.Count(body, "data-album-selection-image") != 2 || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("selection must preserve order and return non-cacheable confirmation", body)
		}
		response = h.request("POST", path, url.Values{"image": {first.ID, missing}}, hx)
		requireStatus(t, response, http.StatusOK)
		body = response.Body.String()
		if strings.Contains(body, "data-album-selection-ready") || !strings.Contains(body, `data-album-selection-missing value="`+missing+`"`) || strings.Contains(body, "data-album-selection-image") {
			t.Fatal("a stale selection must identify missing images without applying a partial batch", body)
		}
	}
	for _, values := range []url.Values{
		nil, {"image": {first.ID, first.ID}}, {"image": {"../private"}}, {"image": {first.ID, "<script>"}},
		{"image": make([]string, maxAlbumPhotos+1)},
	} {
		requireStatus(t, h.request("POST", path, values, true), http.StatusBadRequest)
	}
	var full []string
	for i := range maxAlbumPhotos {
		full = append(full, fmt.Sprintf("%064x.png", i))
	}
	response := h.request("POST", path, url.Values{"image": full}, true)
	requireStatus(t, response, http.StatusOK)
	if strings.Count(response.Body.String(), "data-album-selection-missing") != maxAlbumPhotos {
		t.Fatal("the full batch must be checked, including every missing photo")
	}
	requireStatus(t, h.request("POST", path, url.Values{"image": {strings.Repeat("x", 17000)}}, true), http.StatusRequestEntityTooLarge)
	r := httptest.NewRequest("POST", "https://blog.example"+path, strings.NewReader(url.Values{"image": {first.ID}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://attacker.example")
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)
	h.blog.images = failingImageStore{}
	response = h.request("POST", path, url.Values{"image": {first.ID}}, true)
	requireStatus(t, response, http.StatusInternalServerError)
	if strings.Contains(response.Body.String(), "private image storage failure") || strings.Contains(response.Body.String(), "data-album-selection-ready") {
		t.Fatal("storage failures must not expose internals or confirm a selection")
	}
	h.cookies = nil
	for _, hx := range []bool{false, true} {
		requireStatus(t, h.request("POST", path, url.Values{"image": {first.ID}}, hx), http.StatusForbidden)
	}
}

func TestAlbumSelectionRejectsPoster(t *testing.T) {
	h := usersHarness(t)
	photo := mediaUpload(t, h.blog, "Private admin image")
	registeredPoster(t, h)
	for _, hx := range []bool{false, true} {
		response := h.request("POST", "/post/album-selection", url.Values{"image": {photo.ID}}, hx)
		requireStatus(t, response, http.StatusForbidden)
		if strings.Contains(response.Body.String(), photo.ID) {
			t.Fatal("the Admin-only picker must not disclose images to Posters")
		}
	}
}

func TestImageSelection(t *testing.T) {
	h := usersHarness(t)
	photo := mediaUpload(t, h.blog, "Private image")
	const path = "/media/select"
	fields := url.Values{"image": {photo.ID}}
	check := func(values url.Values, status int, want string) {
		t.Helper()
		response := h.request(http.MethodPost, path, values, true)
		requireStatus(t, response, status)
		body := response.Body.String()
		if response.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(body, "<span data-image-selection-result ") ||
			!strings.Contains(body, want) || status != http.StatusOK && strings.Contains(body, `data-image-id=`) {
			t.Fatalf("expected selection feedback, got %v: %s", response.Header(), body)
		}
	}
	check(fields, http.StatusOK, `data-image-id="`+photo.ID+`"`)
	check(url.Values{"image": {strings.Repeat("f", 64) + ".png"}}, http.StatusNotFound, "no longer available")
	check(url.Values{"image": {photo.ID, photo.ID}}, http.StatusBadRequest, "Choose a valid image")
	check(url.Values{"image": {"../private"}}, http.StatusBadRequest, "Choose a valid image")
	h.blog.images = failingImageStore{}
	check(fields, http.StatusInternalServerError, "Unable to check this image. Try again.")
	adminCookies := h.cookies
	h.cookies = nil
	check(fields, http.StatusUnauthorized, `href="/login" target="_blank"`)
	h.cookies = adminCookies
	registeredPoster(t, h)
	check(fields, http.StatusForbidden, "don&#39;t have permission")
}
