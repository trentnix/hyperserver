package blog

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
)

func TestAlbumAuthoringAndVisibility(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(fmt.Sprint(hx), func(t *testing.T) {
			h := newHarness(t)
			h.register(t)
			h.verify(t)
			h.login(t)
			photo := mediaUpload(t, h.blog, "Album photo")
			line := "![Album caption](/images/" + photo.ID + ")"
			fields := url.Values{"title": {"Album post"}, "slug": {"album-post"}, "content": {"Post body"}, "album": {line}}
			w := h.request("POST", "/post", fields, hx)
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, w, status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "album-post", true)
			if err != nil || !strings.Contains(post.Markdown, line) {
				t.Fatal("album was not saved", post, err)
			}
			publicRequest := func(path string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				return w
			}
			requireStatus(t, publicRequest("/images/"+photo.ID), http.StatusNotFound)
			if err := h.blog.removeMedia(t.Context(), photo.ID, photo.Version(), true); err != errMediaUsed {
				t.Fatal("draft album did not protect upload", err)
			}
			editor := h.request("GET", "/post/update/"+post.ID, nil, hx).Body.String()
			if !strings.Contains(editor, `>Post body</textarea>`) || !strings.Contains(editor, line+"\n</textarea>") {
				t.Fatal("editor must separate the body from the album", editor)
			}
			if !hx && (strings.Count(editor, `id="album-reader"`) != 1 || strings.Contains(editor, `id="album-reader-template"`)) {
				t.Fatal("the page must contain one persistent reader dialog without a mounting template")
			}
			post, err = setPostPublication(h.blog.posts, t.Context(), post.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			requireStatus(t, publicRequest("/images/"+photo.ID+"?variant=thumbnail"), http.StatusOK)
			requireStatus(t, publicRequest("/images/"+photo.ID), http.StatusOK)
			for _, partial := range []bool{false, true} {
				w := h.request("GET", "/post/s/album-post", nil, partial)
				requireStatus(t, w, http.StatusOK)
				if !strings.Contains(w.Body.String(), `data-album-photo`) {
					t.Fatal("album missing from post")
				}
			}
			post.Markdown = "No album"
			post, err = h.blog.persistPost(t.Context(), post)
			if err != nil {
				t.Fatal(err)
			}
			requireStatus(t, publicRequest("/images/"+photo.ID), http.StatusNotFound)
			if err := h.blog.removeMedia(t.Context(), photo.ID, photo.Version(), false); err != errMediaHistory {
				t.Fatal("historical album did not protect upload", err)
			}
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil || len(versions) != 2 {
				t.Fatal("album missing from history", versions, err)
			}
			snapshot, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, versions[1].ID)
			if err != nil || !strings.Contains(snapshot.Markdown, line) {
				t.Fatal("saved album content missing", snapshot, err)
			}
		})
	}
}

func TestAlbumFormErrors(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(fmt.Sprint(hx), func(t *testing.T) {
			h := newHarness(t)
			h.register(t)
			h.verify(t)
			h.login(t)
			photo := mediaUpload(t, h.blog, "Album form")
			line := "![Keep caption](/images/" + photo.ID + ")"
			for _, album := range []string{line, "invalid album"} {
				w := h.request("POST", "/post", url.Values{"title": {""}, "content": {"Keep writing"}, "album": {album}}, hx)
				requireStatus(t, w, http.StatusUnprocessableEntity)
				if !hx && (!strings.Contains(w.Body.String(), album+"</textarea>") || !strings.Contains(w.Body.String(), `>Keep writing</textarea>`)) {
					t.Fatal("ordinary validation lost submitted writing or album", w.Body.String())
				}
			}
			missing := "![](/images/" + strings.Repeat("f", 64) + ".jpeg)"
			w := h.request("POST", "/post", url.Values{"title": {"Missing photo"}, "content": {"Keep writing"}, "album": {missing}}, hx)
			requireStatus(t, w, http.StatusUnprocessableEntity)
			if !strings.Contains(w.Body.String(), errMissingMedia.Error()) {
				t.Fatal("missing album upload was not rejected")
			}
		})
	}
}

func TestAlbumOrder(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	const path = "/post/album-order"
	photos := []components.AlbumPhoto{{ID: strings.Repeat("a", 64) + ".png", Caption: `Unsaved [caption] \\ "<script>"`}, {ID: strings.Repeat("b", 64) + ".png"}}
	source := components.AlbumSource(photos)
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
		{"single photo", url.Values{"albumOrder": {components.AlbumSource(photos[:1])}}, http.StatusUnprocessableEntity},
		{"external image", url.Values{"albumOrder": {"![](https://example.com/photo.png)"}}, http.StatusUnprocessableEntity},
		{"duplicate image", url.Values{"albumOrder": {source + "\n" + source}}, http.StatusUnprocessableEntity},
		{"long caption", url.Values{"albumOrder": {components.AlbumSource([]components.AlbumPhoto{{ID: photos[0].ID, Caption: strings.Repeat("x", 501)}, photos[1]})}}, http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) { requireStatus(t, h.request("POST", path, test.values, true), test.status) })
	}
	var full []components.AlbumPhoto
	for i := range 51 {
		full = append(full, components.AlbumPhoto{ID: fmt.Sprintf("%064x.png", i), Caption: strings.Repeat("🌳", 500)})
	}
	response := h.request("POST", path, url.Values{"albumOrder": {components.AlbumSource(full[:50])}}, true)
	requireStatus(t, response, http.StatusOK)
	if strings.Count(response.Body.String(), "<li ") != 50 {
		t.Fatal("a full album must render every photo")
	}
	requireStatus(t, h.request("POST", path, url.Values{"albumOrder": {components.AlbumSource(full)}}, true), http.StatusUnprocessableEntity)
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
	source := components.AlbumSource([]components.AlbumPhoto{{ID: private.ID}, {ID: strings.Repeat("c", 64) + ".png"}})
	requireStatus(t, h.request("POST", "/post/album-order", url.Values{"albumOrder": {source}}, true), http.StatusOK)
	for _, variant := range []string{"", "?variant=thumbnail", "?variant=original"} {
		requireStatus(t, h.request("GET", "/images/"+private.ID+variant, nil, false), http.StatusNotFound)
	}
}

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
		{"image": make([]string, components.MaxAlbumPhotos+1)},
	} {
		requireStatus(t, h.request("POST", path, values, true), http.StatusBadRequest)
	}
	var full []string
	for i := range components.MaxAlbumPhotos {
		full = append(full, fmt.Sprintf("%064x.png", i))
	}
	response := h.request("POST", path, url.Values{"image": full}, true)
	requireStatus(t, response, http.StatusOK)
	if strings.Count(response.Body.String(), "data-album-selection-missing") != components.MaxAlbumPhotos {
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
