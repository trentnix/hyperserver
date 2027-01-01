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

func TestComparisonFormsHistoryAndMedia(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := registeredBrowserHarness(t)
			h.login(t)
			value := components.Comparison{BeforeID: mediaUpload(t, h.blog, "Before").ID, AfterID: mediaUpload(t, h.blog, "After").ID, BeforeLabel: "Original", AfterLabel: "Revised", Caption: "Keep this comparison."}
			fields := url.Values{"title": {""}, "slug": {"comparison-review"}, "comparison": {writing.JSON(value)}, "componentOrder": {`["image-comparison"]`}}
			rejected := h.request("POST", "/post", fields, hx)
			requireStatus(t, rejected, http.StatusUnprocessableEntity)
			if !hx && !strings.Contains(html.UnescapeString(rejected.Body.String()), writing.JSON(value)) {
				t.Fatal("validation discarded the comparison")
			}
			fields.Set("title", "Comparison review")
			missing := value
			missing.AfterID = strings.Repeat("c", 64) + ".png"
			fields.Set("comparison", writing.JSON(missing))
			requireStatus(t, h.request("POST", "/post", fields, hx), http.StatusUnprocessableEntity)
			fields.Set("comparison", writing.JSON(value))
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, h.request("POST", "/post", fields, hx), status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "comparison-review", true)
			if err != nil {
				t.Fatal(err)
			}
			public := func(id string) int {
				response := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(response, httptest.NewRequest("GET", "https://blog.example/images/"+id+"?variant=display", nil))
				return response.Code
			}
			for _, id := range []string{value.BeforeID, value.AfterID} {
				if public(id) != http.StatusNotFound {
					t.Fatal("draft comparison exposed an image")
				}
			}
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil || len(versions) != 1 {
				t.Fatal("comparison revision missing", versions, err)
			}
			original, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, versions[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			post, err = setPostPublication(h.blog.posts, t.Context(), post.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{value.BeforeID, value.AfterID} {
				if public(id) != http.StatusOK {
					t.Fatal("published comparison lost an image reference")
				}
			}
			post.Markdown, post.Draft = "Comparison removed", true
			post, err = savePostFixture(h.blog.posts, t.Context(), post)
			if err != nil {
				t.Fatal(err)
			}
			usage, err := h.blog.mediaReferences.ReferencedMedia(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{value.BeforeID, value.AfterID} {
				if public(id) != http.StatusNotFound || usage[id].Current || len(usage[id].History) == 0 {
					t.Fatal("removed comparison must retain history without public access", usage[id])
				}
			}
			if err := h.blog.restoreRevisionContent(adminWritingContext(t.Context()), "post", post.ID, post.Version, original); err != nil {
				t.Fatal(err)
			}
			restored, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil || restored.Markdown != original.Markdown {
				t.Fatal("restoring history lost the comparison", restored, err)
			}
		})
	}
}

func TestComparisonPosterCannotUsePrivateImages(t *testing.T) {
	h := usersHarness(t)
	admin, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	before := mediaUpload(t, h.blog, "Private before").ID
	after := mediaUpload(t, h.blog, "Private after").ID
	for _, id := range []string{before, after} {
		if err := h.blog.mediaMetadata.RememberMedia(t.Context(), id, mediaMetadata{Filename: "private.png", UploadedBy: admin.ID}); err != nil {
			t.Fatal(err)
		}
	}
	poster := registeredPoster(t, h)
	fields := url.Values{"title": {"Comparison"}, "slug": {"poster-comparison"}, "comparison": {writing.JSON(components.Comparison{BeforeID: before, AfterID: after})}, "componentOrder": {`["image-comparison"]`}}
	for _, hx := range []bool{false, true} {
		requireStatus(t, h.request("POST", "/post", fields, hx), http.StatusUnprocessableEntity)
	}
	// Ownership of both images, rather than only the visible side, is required.
	before = mediaUpload(t, h.blog, "Poster before").ID
	if err := h.blog.mediaMetadata.RememberMedia(t.Context(), before, mediaMetadata{Filename: "before.png", UploadedBy: poster.ID}); err != nil {
		t.Fatal(err)
	}
	fields.Set("comparison", writing.JSON(components.Comparison{BeforeID: before, AfterID: after}))
	requireStatus(t, h.request("POST", "/post", fields, false), http.StatusUnprocessableEntity)
	after = mediaUpload(t, h.blog, "Poster after").ID
	if err := h.blog.mediaMetadata.RememberMedia(t.Context(), after, mediaMetadata{Filename: "after.png", UploadedBy: poster.ID}); err != nil {
		t.Fatal(err)
	}
	fields.Set("comparison", writing.JSON(components.Comparison{BeforeID: before, AfterID: after}))
	requireStatus(t, h.request("POST", "/post", fields, false), http.StatusSeeOther)
}
