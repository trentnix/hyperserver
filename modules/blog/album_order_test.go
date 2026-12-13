package blog

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAlbumOrder(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	const path = "/post/album-order"
	photos := []albumPhoto{{ID: strings.Repeat("a", 64) + ".png", Caption: `Unsaved [caption] \\ "<script>"`}, {ID: strings.Repeat("b", 64) + ".png"}}
	source := albumSource(photos)
	for _, hx := range []bool{false, true} {
		response := h.request("POST", path, url.Values{"albumOrder": {source}}, hx)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		for _, want := range []string{`data-album-order-list`, `data-album-index="0"`, `data-album-index="1"`, `aria-describedby="album-order-instructions album-order-caption-0"`, `class="album-order-caption" hidden`, `method="dialog"`, "&lt;script&gt;", `data-album-order-done`} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %s: %s", want, body)
			}
		}
		if strings.Contains(body, "<script>") || strings.Index(body, photos[0].ID) > strings.Index(body, photos[1].ID) || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("reordering must preserve the submitted order and escape non-cacheable output")
		}
	}
	for _, test := range []struct {
		name   string
		values url.Values
		status int
	}{
		{"missing", nil, http.StatusBadRequest},
		{"duplicate field", url.Values{"albumOrder": {source, source}}, http.StatusBadRequest},
		{"empty", url.Values{"albumOrder": {""}}, http.StatusUnprocessableEntity},
		{"single photo", url.Values{"albumOrder": {albumSource(photos[:1])}}, http.StatusUnprocessableEntity},
		{"external image", url.Values{"albumOrder": {"![](https://example.com/photo.png)"}}, http.StatusUnprocessableEntity},
		{"duplicate image", url.Values{"albumOrder": {source + "\n" + source}}, http.StatusUnprocessableEntity},
		{"long caption", url.Values{"albumOrder": {albumSource([]albumPhoto{{ID: photos[0].ID, Caption: strings.Repeat("x", 501)}, photos[1]})}}, http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) { requireStatus(t, h.request("POST", path, test.values, true), test.status) })
	}
	var full []albumPhoto
	for i := range 51 {
		full = append(full, albumPhoto{ID: fmt.Sprintf("%064x.png", i), Caption: strings.Repeat("🌳", 500)})
	}
	response := h.request("POST", path, url.Values{"albumOrder": {albumSource(full[:50])}}, true)
	requireStatus(t, response, http.StatusOK)
	if strings.Count(response.Body.String(), "<li ") != 50 {
		t.Fatal("a full album must render every photo")
	}
	requireStatus(t, h.request("POST", path, url.Values{"albumOrder": {albumSource(full)}}, true), http.StatusUnprocessableEntity)
	requireStatus(t, h.request("POST", path, url.Values{"albumOrder": {strings.Repeat("x", 1024*1024)}}, true), http.StatusRequestEntityTooLarge)
	requireStatus(t, h.request("POST", path, url.Values{"albumOrder": {source}, "title": {"Must not save"}, "slug": {"must-not-save"}}, true), http.StatusOK)
	requireStatus(t, h.request("GET", "/post/s/must-not-save", nil, false), http.StatusNotFound)
	r := httptest.NewRequest("POST", "https://blog.example"+path, strings.NewReader(url.Values{"albumOrder": {source}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://attacker.example")
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)
	h.cookies = nil
	requireStatus(t, h.request("POST", path, url.Values{"albumOrder": {source}}, false), http.StatusForbidden)
	signedOut := h.request("POST", path, url.Values{"albumOrder": {source}}, true)
	requireStatus(t, signedOut, http.StatusUnauthorized)
	if !strings.Contains(signedOut.Body.String(), `data-album-order-error`) || !strings.Contains(signedOut.Body.String(), `href="/login" target="_blank"`) {
		t.Fatal("expected scoped sign-in feedback", signedOut.Body.String())
	}
}

func TestAlbumOrderDoesNotGrantImageAccess(t *testing.T) {
	h := usersHarness(t)
	private := mediaUpload(t, h.blog, "Private admin upload")
	registeredPoster(t, h)
	source := albumSource([]albumPhoto{{ID: private.ID}, {ID: strings.Repeat("c", 64) + ".png"}})
	requireStatus(t, h.request("POST", "/post/album-order", url.Values{"albumOrder": {source}}, true), http.StatusOK)
	for _, variant := range []string{"", "?variant=thumbnail", "?variant=original"} {
		requireStatus(t, h.request("GET", "/images/"+private.ID+variant, nil, false), http.StatusNotFound)
	}
}
