package blog

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestAlbumPreview(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	first := strings.Repeat("a", 64) + ".png"
	second := strings.Repeat("b", 64) + ".png"
	source := components.AlbumSource([]components.AlbumPhoto{{ID: first, Caption: `Unsaved [caption] \\ "<script>"`}, {ID: second, Caption: "Second"}})
	path := "/post/album-preview?photo=" + second
	for _, hx := range []bool{false, true} {
		response := h.request("POST", path, url.Values{"albumPreview": {source}}, hx)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		for _, want := range []string{"Photo 2 of 2", `id="album-reader-count" hx-swap-oob="innerHTML"`, `hx-target="#album-reader-content"`, `hx-post="/post/album-preview?photo=`, `name="albumPreview"`, `hx-include="#album-reader [name=albumPreview]"`, "&lt;script&gt;"} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %s: %s", want, body)
			}
		}
		if strings.Contains(body, "<script>") || strings.Contains(body, "hx-get=") || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("preview must return escaped, non-cacheable POST navigation")
		}
		if strings.Contains(body, "album-viewer-tools") {
			t.Fatal("photo fragments must not replace the persistent toolbar")
		}
	}
	for _, test := range []struct {
		name, path string
		values     url.Values
		status     int
	}{
		{"missing source", path, nil, http.StatusBadRequest},
		{"duplicate source", path, url.Values{"albumPreview": {source, source}}, http.StatusBadRequest},
		{"missing photo", "/post/album-preview", url.Values{"albumPreview": {source}}, http.StatusBadRequest},
		{"duplicate photo", path + "&photo=" + first, url.Values{"albumPreview": {source}}, http.StatusBadRequest},
		{"unselected photo", path, url.Values{"albumPreview": {components.AlbumSource([]components.AlbumPhoto{{ID: first}})}}, http.StatusNotFound},
		{"empty album", path, url.Values{"albumPreview": {""}}, http.StatusNotFound},
		{"invalid photo", path, url.Values{"albumPreview": {"![foreign](https://example.com/photo.png)"}}, http.StatusUnprocessableEntity},
		{"duplicate image", path, url.Values{"albumPreview": {source + "\n" + source}}, http.StatusUnprocessableEntity},
		{"long caption", path, url.Values{"albumPreview": {components.AlbumSource([]components.AlbumPhoto{{ID: second, Caption: strings.Repeat("x", 501)}})}}, http.StatusUnprocessableEntity},
	} {
		t.Run(test.name, func(t *testing.T) { requireStatus(t, h.request("POST", test.path, test.values, true), test.status) })
	}
	var photos []components.AlbumPhoto
	for i := range 51 {
		photos = append(photos, components.AlbumPhoto{ID: fmt.Sprintf("%064x.png", i), Caption: strings.Repeat("🌳", 500)})
	}
	requireStatus(t, h.request("POST", "/post/album-preview?photo="+photos[0].ID, url.Values{"albumPreview": {components.AlbumSource(photos[:50])}}, true), http.StatusOK)
	requireStatus(t, h.request("POST", "/post/album-preview?photo="+photos[0].ID, url.Values{"albumPreview": {components.AlbumSource(photos)}}, true), http.StatusUnprocessableEntity)
	requireStatus(t, h.request("POST", path, url.Values{"albumPreview": {strings.Repeat("x", 1024*1024)}}, true), http.StatusRequestEntityTooLarge)
	// Previewing does not create a post, even when the request includes post fields.
	requireStatus(t, h.request("POST", path, url.Values{"albumPreview": {source}, "title": {"Must not save"}, "slug": {"must-not-save"}}, true), http.StatusOK)
	requireStatus(t, h.request("GET", "/post/s/must-not-save", nil, false), http.StatusNotFound)
	r := httptest.NewRequest("POST", "https://blog.example"+path, strings.NewReader(url.Values{"albumPreview": {source}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://attacker.example")
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)
	h.cookies = nil
	for _, hx := range []bool{false, true} {
		requireStatus(t, h.request("POST", path, url.Values{"albumPreview": {source}}, hx), http.StatusForbidden)
	}
}

func TestAlbumPreviewDoesNotGrantImageAccess(t *testing.T) {
	h := usersHarness(t)
	private := mediaUpload(t, h.blog, "Private admin upload")
	registeredPoster(t, h)
	source := components.AlbumSource([]components.AlbumPhoto{{ID: private.ID, Caption: "Submitted caption"}})
	requireStatus(t, h.request("POST", "/post/album-preview?photo="+private.ID, url.Values{"albumPreview": {source}}, true), http.StatusOK)
	for _, variant := range []string{"", "?variant=thumbnail", "?variant=original"} {
		requireStatus(t, h.request("GET", "/images/"+private.ID+variant, nil, false), http.StatusNotFound)
	}
}

func TestAlbumViewer(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	first := mediaUpload(t, h.blog, "First viewer photo")
	second := mediaUpload(t, h.blog, "Second viewer photo")
	album := "![First <script>alert(1)</script>](/images/" + first.ID + ")\n![Second photo](/images/" + second.ID + ")"
	source, err := components.Join("Writing", components.Input{"album": album})
	if err != nil {
		t.Fatal(err)
	}
	post, err := h.blog.persistPost(t.Context(), Post{Title: "Viewer", Slug: "viewer", Markdown: source, Published: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	page, err := h.blog.persistPage(t.Context(), Page{Title: "Viewer page", Slug: "viewer-page", Markdown: source, Published: true, ChildrenDisplay: "hidden"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := h.blog.persistPage(t.Context(), Page{Title: "Child album", Slug: "child-album", ParentID: page.ID, Markdown: source, Published: true, ChildrenDisplay: "hidden"})
	if err != nil {
		t.Fatal(err)
	}
	h.cookies = nil
	query := "?" + url.Values{"album": {"photo-album"}, "photo": {first.ID}}.Encode()
	for _, path := range []string{"/post/s/" + post.Slug, "/post/id/" + post.ID, page.URL(), child.URL()} {
		for _, hx := range []bool{false, true} {
			response := h.request("GET", path+query, nil, hx)
			requireStatus(t, response, http.StatusOK)
			body := response.Body.String()
			for _, want := range []string{"Photo 1 of 2", "First &lt;script&gt;alert(1)&lt;/script&gt;", `hx-get="`, `photo=` + second.ID, `aria-current="true"`, `data-album-thumbnail`} {
				if !strings.Contains(body, want) {
					t.Fatalf("%s missing %s: %s", path, want, body)
				}
			}
			if strings.Contains(body, "<script>") || strings.Contains(body, "<html") || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("viewer must return escaped, non-cacheable HTML only")
			}
		}
	}
	for _, query := range []string{"?album=photo-album", "?album=photo-album&photo=bad", "?album=photo-album&album=other&photo=" + first.ID, "?album=photo-album&photo=" + first.ID + "&photo=" + second.ID} {
		requireStatus(t, h.request("GET", "/post/s/viewer"+query, nil, true), http.StatusBadRequest)
	}
	for _, query := range []string{"?album=unknown&photo=" + first.ID, "?album=photo-album&photo=" + strings.Repeat("f", 64) + ".png"} {
		requireStatus(t, h.request("GET", "/post/s/viewer"+query, nil, true), http.StatusNotFound)
	}
	post.Draft = true
	if _, err := h.blog.persistPost(t.Context(), post); err != nil {
		t.Fatal(err)
	}
	page.Published = false
	if _, err := h.blog.persistPage(t.Context(), page); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/post/s/viewer", page.URL(), child.URL()} {
		for _, hx := range []bool{false, true} {
			requireStatus(t, h.request("GET", path+query, nil, hx), http.StatusNotFound)
		}
	}
	h.cookies = make(map[string]*http.Cookie)
	h.login(t)
	for _, path := range []string{"/post/s/viewer", page.URL(), child.URL()} {
		requireStatus(t, h.request("GET", path+query, nil, true), http.StatusOK)
	}
}

func TestAlbumViewerUsesPostPermissions(t *testing.T) {
	h := usersHarness(t)
	admin, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	photo := mediaUpload(t, h.blog, "Private album")
	source, err := components.JoinPostAlbum("Private writing", "![Private caption](/images/"+photo.ID+")")
	if err != nil {
		t.Fatal(err)
	}
	poster := registeredPoster(t, h)
	query := "?album=photo-album&photo=" + photo.ID
	for _, author := range []string{admin.ID, poster.ID} {
		for _, draft := range []bool{true, false} {
			p, err := h.blog.persistPost(t.Context(), Post{Title: "Private", Markdown: source, AuthorID: author, Draft: draft, Published: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			status := http.StatusNotFound
			if author == poster.ID {
				status = http.StatusOK
			}
			for _, hx := range []bool{false, true} {
				requireStatus(t, h.request("GET", "/post/id/"+p.ID+query, nil, hx), status)
			}
		}
	}
}

func TestAlbumViewerSelectsComponentInstance(t *testing.T) {
	h := registeredBrowserHarness(t)
	first := mediaUpload(t, h.blog, "First album")
	second := mediaUpload(t, h.blog, "Second album")
	extra := "photo-album:" + strings.Repeat("a", 32)
	source, err := components.Join(placementMarker(extra)+"\n\n"+placementMarker("photo-album"), components.Input{
		"album":          "![First album](/images/" + first.ID + ")",
		extra:            "![Second album](/images/" + second.ID + ")",
		"componentOrder": writing.JSON([]string{"photo-album", extra}),
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := h.blog.persistPost(t.Context(), Post{Title: "Albums", Markdown: source, Published: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	path := "/post/id/" + p.ID
	page := h.request("GET", path, nil, false)
	requireStatus(t, page, http.StatusOK)
	if !strings.Contains(page.Body.String(), "album=photo-album%3A"+strings.Repeat("a", 32)) {
		t.Fatal("album opening links must identify their component instance")
	}
	for _, selected := range []struct{ id, image, caption string }{{"photo-album", first.ID, "First album"}, {extra, second.ID, "Second album"}} {
		query := "?" + url.Values{"album": {selected.id}, "photo": {selected.image}}.Encode()
		response := h.request("GET", path+query, nil, true)
		requireStatus(t, response, http.StatusOK)
		if !strings.Contains(response.Body.String(), "Photo 1 of 1") || !strings.Contains(response.Body.String(), selected.caption) {
			t.Fatal("viewer selected the wrong album after component placement")
		}
	}
	requireStatus(t, h.request("GET", path+"?album=photo-album&photo="+second.ID, nil, true), http.StatusNotFound)
}
