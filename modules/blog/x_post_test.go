package blog

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestXPostFormsAndHistory(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := registeredBrowserHarness(t)
			h.login(t)
			image := mediaUpload(t, h.blog, "X post screenshot").ID
			value := components.SocialPost{URL: "https://x.com/user/status/560070183650213889", Description: "Keep this context.", ImageID: image}
			input := writing.JSON(value)
			fields := url.Values{"title": {""}, "slug": {"x-post-review"}, "xPost": {input}, "componentOrder": {`["x-post"]`}}
			response := h.request("POST", "/post", fields, hx)
			requireStatus(t, response, http.StatusUnprocessableEntity)
			if !hx && !strings.Contains(html.UnescapeString(response.Body.String()), input) {
				t.Fatal("rejected save lost X post data")
			}
			fields.Set("title", "X post review")
			missing := value
			missing.ImageID = strings.Repeat("c", 64) + ".png"
			fields.Set("xPost", writing.JSON(missing))
			requireStatus(t, h.request("POST", "/post", fields, hx), http.StatusUnprocessableEntity)
			fields.Set("xPost", input)
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, h.request("POST", "/post", fields, hx), status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "x-post-review", true)
			if err != nil {
				t.Fatal(err)
			}
			public := func() int {
				response := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(response, httptest.NewRequest("GET", "https://blog.example/images/"+image+"?variant=display", nil))
				return response.Code
			}
			if public() != http.StatusNotFound {
				t.Fatal("a draft screenshot must remain private")
			}
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil || len(versions) != 1 {
				t.Fatal("missing revision", versions, err)
			}
			original, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, versions[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			post, err = setPostPublication(h.blog.posts, t.Context(), post.ID, true)
			if err != nil || public() != http.StatusOK {
				t.Fatal("a published screenshot must be available", err)
			}
			post.Markdown, post.Draft = "Component removed", true
			post, err = savePostFixture(h.blog.posts, t.Context(), post)
			if err != nil {
				t.Fatal(err)
			}
			usage, err := h.blog.mediaReferences.ReferencedMedia(t.Context(), image)
			if err != nil || public() != http.StatusNotFound || usage[image].Current || len(usage[image].History) == 0 {
				t.Fatal("a removed screenshot must remain in history without public access", usage, err)
			}
			if err := h.blog.restoreRevisionContent(adminWritingContext(t.Context()), "post", post.ID, post.Version, original); err != nil {
				t.Fatal(err)
			}
			restored, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil || restored.Markdown != original.Markdown {
				t.Fatal("revision restoration lost the X post", restored, err)
			}
			if _, err := setPostPublication(h.blog.posts, t.Context(), post.ID, true); err != nil {
				t.Fatal(err)
			}
			reader := requestArticle(h, "/post/s/x-post-review")
			requireStatus(t, reader, http.StatusOK)
			if !strings.Contains(reader.Body.String(), "x-post-component") || !strings.Contains(reader.Header().Get("Content-Security-Policy"), "script-src 'self';") {
				t.Fatal("reader must use the ordinary script policy", reader.Header())
			}
		})
	}
}

func TestXPostPermissions(t *testing.T) {
	h := usersHarness(t)
	admin, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.blog.persistPost(t.Context(), Post{Title: "Admin draft", Slug: "admin-draft", Markdown: "Private", Draft: true, AuthorID: admin.ID})
	if err != nil {
		t.Fatal(err)
	}
	poster := registeredPoster(t, h)
	fields := url.Values{"title": {"Poster X post"}, "xPost": {`{"url":"https://x.com/user/status/123"}`}, "componentOrder": {`["x-post"]`}}
	image := mediaUpload(t, h.blog, "Private X screenshot").ID
	if err := h.blog.mediaMetadata.RememberMedia(t.Context(), image, mediaMetadata{Filename: "screenshot.png", UploadedBy: admin.ID}); err != nil {
		t.Fatal(err)
	}
	value := components.SocialPost{URL: "https://x.com/user/status/123", ImageID: image}
	fields.Set("xPost", writing.JSON(value))
	for _, hx := range []bool{false, true} {
		requireStatus(t, h.request("POST", "/post", fields, hx), http.StatusUnprocessableEntity)
	}
	value.ImageID = mediaUpload(t, h.blog, "Poster X screenshot").ID
	if err := h.blog.mediaMetadata.RememberMedia(t.Context(), value.ImageID, mediaMetadata{Filename: "own-screenshot.png", UploadedBy: poster.ID}); err != nil {
		t.Fatal(err)
	}
	fields.Set("xPost", writing.JSON(value))
	requireStatus(t, h.request("POST", "/post", fields, false), http.StatusSeeOther)
	post, err := h.blog.posts.GetBySlug(t.Context(), "poster-x-post", true)
	if err != nil || post.AuthorID != poster.ID {
		t.Fatal("poster could not create their own X post component", post, err)
	}
	fields.Set("version", "1")
	for _, hx := range []bool{false, true} {
		requireStatus(t, h.request("POST", "/post/"+other.ID, fields, hx), http.StatusForbidden)
	}
}
