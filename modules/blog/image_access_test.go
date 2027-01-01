package blog

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
)

// TestImageAccessLifecycle exercises access before HTTP conditional processing,
// including drafts, publication, shared references, deletion, and administrator access.
func TestImageAccessLifecycle(t *testing.T) {
	h := newHarness(t)
	id, err := h.blog.images.Put(t.Context(), testImageUpload("image/png", testPNG(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method string, headers map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/images/"+id, nil)
		for key, value := range headers {
			r.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		h.app.Handler.ServeHTTP(w, r)
		return w
	}
	checkPrivate := func() {
		t.Helper()
		for _, method := range []string{"GET", "HEAD"} {
			for _, headers := range []map[string]string{nil, {"If-None-Match": "*"}, {"Range": "bytes=0-7"}, {"If-Modified-Since": "Wed, 21 Oct 2099 07:28:00 GMT"}} {
				w := request(method, headers)
				requireStatus(t, w, http.StatusNotFound)
				if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" || bytes.Equal(w.Body.Bytes(), testPNG(t)) {
					t.Fatal("private response exposed cache validators or image bytes", w.Header())
				}
			}
		}
	}
	checkPrivate() // Upload alone grants no public access.
	h.register(t)
	h.login(t)
	requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusNotFound)
	h.verify(t)
	admin := h.request("GET", "/images/"+id, nil, false)
	requireStatus(t, admin, http.StatusOK)
	if admin.Header().Get("Cache-Control") != "no-store" || !bytes.Equal(admin.Body.Bytes(), testPNG(t)) {
		t.Fatal("administrator preview was missing or cacheable")
	}
	p, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: "draft-image", Title: "Draft", Draft: true, Markdown: "![Draft](/images/" + id + ")"})
	if err != nil {
		t.Fatal(err)
	}
	checkPrivate()
	if p, err = setPostPublication(h.blog.posts, t.Context(), p.ID, true); err != nil {
		t.Fatal(err)
	}
	public := request("GET", nil)
	requireStatus(t, public, http.StatusOK)
	if public.Header().Get("Cache-Control") != "public, no-cache" {
		t.Fatal("public response does not require revalidation")
	}
	etag := public.Header().Get("ETag")
	requireStatus(t, request("GET", map[string]string{"If-None-Match": etag}), http.StatusNotModified)
	if p, err = setPostPublication(h.blog.posts, t.Context(), p.ID, false); err != nil {
		t.Fatal(err)
	}
	checkPrivate()
	requireStatus(t, request("GET", map[string]string{"If-None-Match": etag, "Range": "bytes=0-7"}), http.StatusNotFound)
	shared, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: "shared-image", Title: "Shared", PreviewImage: id})
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(t, request("GET", nil), http.StatusOK)
	if err := h.blog.posts.Delete(t.Context(), shared.ID, shared.Version); err != nil {
		t.Fatal(err)
	}
	checkPrivate()
	// Editing the last public reference revokes access without deleting the file.
	p.Draft, p.PreviewImage, p.Markdown = false, id, ""
	if p, err = savePostFixture(h.blog.posts, t.Context(), p); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, request("GET", nil), http.StatusOK)
	p.PreviewImage = ""
	if p, err = savePostFixture(h.blog.posts, t.Context(), p); err != nil {
		t.Fatal(err)
	}
	checkPrivate()
	requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusOK)
}

// TestPageImageAccess follows the complete ancestry and profile's current URLs.
func TestPageImageAccess(t *testing.T) {
	h := newHarness(t)
	id, err := h.blog.images.Put(t.Context(), testImageUpload("image/png", testPNG(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(status int) {
		t.Helper()
		requireStatus(t, h.request("GET", "/images/"+id, nil, false), status)
	}
	parent, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "parent", Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "child", Title: "Child", ParentID: parent.ID, Published: true, PreviewImage: id})
	if err != nil {
		t.Fatal(err)
	}
	check(http.StatusNotFound)
	parent.Published = true
	if parent, err = savePageFixture(h.blog.pageStore, t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	check(http.StatusOK)
	parent.Published = false
	if parent, err = savePageFixture(h.blog.pageStore, t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	check(http.StatusNotFound)
	child.ParentID, child.PreviewImage, child.Markdown = "", "", "![Image](../images/"+id+")"
	if child, err = savePageFixture(h.blog.pageStore, t.Context(), child); err != nil {
		t.Fatal(err)
	}
	check(http.StatusOK)
	if err := h.blog.pageStore.DeletePage(t.Context(), child.ID, child.Version); err != nil {
		t.Fatal(err)
	}
	check(http.StatusNotFound)
	for _, field := range []string{"portrait", "favicon"} {
		p := Profile{Name: "Profile", Version: h.blog.profile.Current().Version}
		switch field {
		case "portrait":
			p.ImageURL = "/images/" + id
		case "favicon":
			p.FaviconURL = "https://blog.example/images/" + id + "?v=1"
		}
		if err := h.blog.persistProfile(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		check(http.StatusOK)
		if err := h.blog.persistProfile(t.Context(), Profile{Name: "Profile", Version: h.blog.profile.Current().Version}); err != nil {
			t.Fatal(err)
		}
		check(http.StatusNotFound)
	}
}

func TestFormerProfileBackgroundIsPrivate(t *testing.T) {
	h := newHarness(t)
	image := mediaUpload(t, h.blog, "Former background")
	path := "/images/" + image.ID
	h.register(t)
	h.verify(t)
	h.login(t)
	fields := profileFields("Updated profile")
	fields.Set("backgroundURL", path)
	requireStatus(t, h.request("POST", "/profile", fields, false), http.StatusSeeOther)
	used, err := h.blog.profileStore.(*sqliteRepository).ReferencedMedia(t.Context(), image.ID)
	if err != nil || len(used) != 0 {
		t.Fatalf("former background usage = %v, error = %v", used, err)
	}
	requireStatus(t, h.request("POST", "/auth/logout", nil, false), http.StatusSeeOther)
	requireStatus(t, h.request("GET", path, nil, false), http.StatusNotFound)
}

// TestImageReferenceParsing grants access for rendered references only. Escaping,
// relative paths, query strings, and foreign hosts cannot confuse the lookup.
func TestImageReferenceParsing(t *testing.T) {
	for _, tc := range []struct {
		source, path, want string
	}{
		{"![Image](/images/a.png)", "/post/s/title", "/images/a.png"},
		{"[Download](../../images/a.png?size=2#part)", "/post/s/title", "/images/a.png"},
		{"![Image](/images/%61.png)", "/page/example", "/images/a.png"},
		{"![Image](/images/&#97;.png)", "/page/example", "/images/a.png"},
		{"![Image][pic]\n\n[pic]: /images/a.png", "/", "/images/a.png"},
		{"![Image](https://other.example/images/a.png)", "/", "//other.example/images/a.png"},
		{"![Image](//blog.example/images/a.png)", "/", "//blog.example/images/a.png"},
		{"![Image](https://BLOG.example:443/images/a.png)", "/", "//blog.example/images/a.png"},
		{"`![Image](/images/a.png)`", "/", ""},
		{"```\n![Image](/images/a.png)\n```", "/", ""},
		{"[unused]: /images/a.png", "/", ""},
		{"<!-- ![Image](/images/a.png) -->", "/", ""},
		{"<img src='/images/a.png'>", "/", ""},
		{"/images/a.png", "/", ""},
		{"![Image](https://user:password@blog.example/images/a.png)", "/", ""},
		{"![Image](https:/images/a.png)", "/", ""},
		{"![Image](http:///images/a.png)", "/", ""},
	} {
		refs, err := components.MediaReferences(tc.source, tc.path, "")
		if err != nil || (tc.want == "" && len(refs) != 0) || (tc.want != "" && !slices.Equal(refs, []string{tc.want})) {
			t.Errorf("%q: refs=%v error=%v, want %q", tc.source, refs, err, tc.want)
		}
	}
	h := newHarness(t)
	id, err := h.blog.images.Put(t.Context(), testImageUpload("image/png", testPNG(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: "external", Title: "External", Markdown: "![Image](https://other.example/images/" + id + ")"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://other.example/images/"+id, nil)
	r.Header.Set("X-Forwarded-Host", "other.example")
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusNotFound)
	p.Markdown = "![Image](https://blog.example/images/" + id + ")"
	if p, err = savePostFixture(h.blog.posts, t.Context(), p); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusOK)
	// A wildcard listener without a public origin still supports root-relative
	// uploads, but must not trust a request host to authorize absolute references.
	h.blog.app.Config.HTTP.PublicOrigin = ""
	h.blog.app.Config.HTTP.ListenHost = "0.0.0.0"
	requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusNotFound)
	p.Markdown = "![Image](/images/" + id + ")"
	if p, err = savePostFixture(h.blog.posts, t.Context(), p); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusOK)
}

// TestImageReferenceDefaultPorts checks trusted URL aliases across public content
// and profile images. A different host or nondefault port must not grant access.
func TestImageReferenceDefaultPorts(t *testing.T) {
	for _, tc := range []struct {
		origin, authority string
		public            bool
	}{
		{"https://blog.example", "//blog.example:443", true},
		{"https://blog.example:443", "//BLOG.example:443", true},
		{"https://blog.example:443", "//blog.example", true},
		{"http://blog.example", "//blog.example:80", true},
		{"http://blog.example:80", "//blog.example:80", true},
		{"https://blog.example", "//blog.example:80", false},
		{"http://blog.example", "//blog.example:443", false},
		{"https://blog.example", "//blog.example:8443", false},
		{"https://blog.example", "//other.example:443", false},
		{"https://blog.example:8443", "//blog.example:443", false},
		{"https://blog.example:8443", "//blog.example", false},
		{"https://blog.example:8443", "//blog.example:8443", true},
	} {
		t.Run(tc.origin+tc.authority, func(t *testing.T) {
			h := newHarness(t)
			id, err := h.blog.images.Put(t.Context(), testImageUpload("image/png", testPNG(t)), nil)
			if err != nil {
				t.Fatal(err)
			}
			h.blog.app.Config.HTTP.PublicOrigin = tc.origin
			ref := tc.authority + "/images/" + id
			status := http.StatusNotFound
			if tc.public {
				status = http.StatusOK
			}
			post, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: "port-test", Title: "Port test", Markdown: "![Image](" + ref + ")"})
			if err != nil {
				t.Fatal(err)
			}
			requireStatus(t, h.request("GET", "/images/"+id, nil, false), status)
			if err := h.blog.posts.Delete(t.Context(), post.ID, post.Version); err != nil {
				t.Fatal(err)
			}
			page, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "port-test", Title: "Port test", Published: true, Markdown: "![Image](" + ref + ")"})
			if err != nil {
				t.Fatal(err)
			}
			requireStatus(t, h.request("GET", "/images/"+id, nil, false), status)
			if err := h.blog.pageStore.DeletePage(t.Context(), page.ID, page.Version); err != nil {
				t.Fatal(err)
			}
			profile := h.blog.profile.Current()
			for _, field := range []*string{&profile.ImageURL, &profile.FaviconURL} {
				*field = ref
				profile.Version = h.blog.profile.Current().Version
				if err := h.blog.persistProfile(t.Context(), profile); err != nil {
					t.Fatal(err)
				}
				requireStatus(t, h.request("GET", "/images/"+id, nil, false), status)
				*field = ""
			}
			profile.Version = h.blog.profile.Current().Version
			if err := h.blog.persistProfile(t.Context(), profile); err != nil {
				t.Fatal(err)
			}
			requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusNotFound)
		})
	}
}

// TestProfileImageIPv6DefaultPort keeps IPv6 brackets when building URL aliases.
func TestProfileImageIPv6DefaultPort(t *testing.T) {
	h := newHarness(t)
	id, err := h.blog.images.Put(t.Context(), testImageUpload("image/png", testPNG(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, origin := range []string{"https://[::1]", "https://[::1]:443", "http://[::1]"} {
		h.blog.app.Config.HTTP.PublicOrigin = origin
		port := "443"
		if strings.HasPrefix(origin, "http:") {
			port = "80"
		}
		profile := Profile{Name: "Profile", ImageURL: "//[::1]:" + port + "/images/" + id}
		profile.Version = h.blog.profile.Current().Version
		if err := h.blog.persistProfile(t.Context(), profile); err != nil {
			t.Fatal(err)
		}
		requireStatus(t, h.request("GET", "/images/"+id, nil, false), http.StatusOK)
	}
}

func TestAuthorImageHistoryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, source, preview string
		allowed               bool
	}{
		{"preview", "Body", "saved.png", true},
		{"image", "![Saved](/images/saved.png)", "", true},
		{"download", "[Download](/images/saved.png)", "", true},
		{"encoded URL", "![Saved](/images/%73aved.png)", "", true},
		{"code", "`![Not an image](/images/saved.png)`", "", false},
		{"foreign host", "![Foreign](https://other.example/images/saved.png)", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			store := h.blog.posts.(*sqliteRepository)
			p, err := savePostFixture(store, t.Context(), Post{Title: "Historical image", Slug: "history", AuthorID: "owner", Draft: true, Markdown: tc.source, PreviewImage: tc.preview})
			if err != nil {
				t.Fatal(err)
			}
			p.Markdown, p.PreviewImage = "Removed", ""
			if _, err := savePostFixture(store, t.Context(), p); err != nil {
				t.Fatal(err)
			}
			for _, author := range []string{"owner", "other", ""} {
				got, err := store.MediaInAuthorsPosts(t.Context(), author, "/images/saved.png")
				if err != nil || got != (tc.allowed && author == "owner") {
					t.Fatalf("author %q: allowed=%t, error=%v", author, got, err)
				}
			}
			revisions, err := store.ListRevisions(t.Context(), "post", p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteRevision(t.Context(), "post", p.ID, revisions[len(revisions)-1].ID); err != nil {
				t.Fatal(err)
			}
			if got, err := store.MediaInAuthorsPosts(t.Context(), "owner", "/images/saved.png"); err != nil || got {
				t.Fatalf("deleted revision still grants access: %t %v", got, err)
			}
		})
	}
}

type failedImageAccess struct{ mediaAccessRepository }

func (failedImageAccess) MediaIsPublic(context.Context, ...string) (bool, error) {
	return false, errors.New("private visibility lookup failure")
}

// TestImageAccessFailure fails closed without revealing storage details or validators.
func TestImageAccessFailure(t *testing.T) {
	h := newHarness(t)
	h.blog.mediaAccess = failedImageAccess{}
	w := h.request("GET", "/images/"+strings.Repeat("a", 64)+".png", nil, false)
	requireStatus(t, w, http.StatusInternalServerError)
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" || strings.Contains(w.Body.String(), "private visibility") {
		t.Fatal("visibility failure exposed details or cached data")
	}
}

// TestImageReferenceTransactions verifies that content and references roll back
// together and that deleting an owner removes its reference rows.
func TestImageReferenceTransactions(t *testing.T) {
	h := newHarness(t)
	store := h.blog.posts.(*sqliteRepository)
	for _, kind := range []string{"post", "page"} {
		t.Run(kind, func(t *testing.T) {
			var id string
			var version int64
			save := func(source string) error {
				if kind == "post" {
					p, err := savePostFixture(store, t.Context(), Post{ID: id, Version: version, Slug: "post", Title: "Post", Markdown: source})
					if err == nil {
						id, version = p.ID, p.Version
					}
					return err
				}
				p, err := savePageFixture(store, t.Context(), Page{ID: id, Version: version, Slug: "page", Title: "Page", Published: true, Markdown: source})
				if err == nil {
					id, version = p.ID, p.Version
				}
				return err
			}
			if err := save("![Original](/images/original.png)"); err != nil {
				t.Fatal(err)
			}
			table := "blog_" + kind + "_media"
			if _, err := store.db.Exec("CREATE TRIGGER fail_image_reference BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(ABORT, 'test reference failure'); END"); err != nil {
				t.Fatal(err)
			}
			if err := save("![Replacement](/images/replacement.png)"); err == nil {
				t.Fatal("reference failure reported success")
			}
			if _, err := store.db.Exec("DROP TRIGGER fail_image_reference"); err != nil {
				t.Fatal(err)
			}
			var source string
			if err := store.db.QueryRow("SELECT markdown FROM blog_"+kind+"_current WHERE id=?", id).Scan(&source); err != nil || source != "![Original](/images/original.png)" {
				t.Fatal("failed index update changed content", source, err)
			}
			for _, ref := range []string{"original", "replacement"} {
				public, err := store.MediaIsPublic(t.Context(), "/images/"+ref+".png")
				if err != nil || public != (ref == "original") {
					t.Fatal("failed update changed access", ref, public, err)
				}
			}
			var err error
			if kind == "post" {
				err = store.Delete(t.Context(), id, version)
			} else {
				err = store.DeletePage(t.Context(), id, version)
			}
			if err != nil {
				t.Fatal(err)
			}
			var count int
			if err := store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
				t.Fatal("delete left reference rows", count, err)
			}
		})
	}
}
