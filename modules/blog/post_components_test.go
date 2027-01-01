package blog

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
)

func TestComponentOrderFormsAndHistory(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := newHarness(t)
			h.register(t)
			h.verify(t)
			h.login(t)
			file := testDownload(t, h, "ordered.txt", "Component order survives history")
			photo := mediaUpload(t, h.blog, "Ordered photo")
			fields := url.Values{"title": {"Ordered components"}, "slug": {"ordered-components"}, "content": {"Body"}, "album": {"![Photo](/images/" + photo.ID + ")"}, "downloads": {downloadSource(t, file)}, "componentOrder": {`["file-downloads","photo-album"]`}}
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, h.request("POST", "/post", fields, hx), status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "ordered-components", true)
			if err != nil {
				t.Fatal(err)
			}
			check := func(writing string, order []string) {
				t.Helper()
				_, doc, err := components.Split(writing)
				if err != nil || !slices.Equal(doc.Order(), order) {
					t.Fatal("saved order changed", doc.Order(), err)
				}
			}
			check(post.Markdown, []string{"file-downloads", "photo-album"})
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil {
				t.Fatal(err)
			}
			original := versions[0]
			// Invalid writing retains both the component values and submitted order.
			fields.Set("title", "")
			w := h.request("POST", "/post", fields, false)
			requireStatus(t, w, http.StatusUnprocessableEntity)
			matches := regexp.MustCompile(`name="componentOrder" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
			if len(matches) != 2 || html.UnescapeString(matches[1]) != fields.Get("componentOrder") {
				t.Fatal("validation discarded component order")
			}
			if strings.Index(w.Body.String(), `data-post-component="file-downloads"`) > strings.Index(w.Body.String(), `data-post-component="photo-album"`) {
				t.Fatal("ordinary editor changed order")
			}
			fields.Set("title", "Ordered components")
			fields.Set("componentOrder", `["photo-album","file-downloads"]`)
			requireStatus(t, h.submitEditor(t, "/post/"+post.ID, fields, hx), status)
			current, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			check(current.Markdown, []string{"photo-album", "file-downloads"})
			// A loaded historical editor uses the historical order and a baseline
			// containing the current order. Explicit restoration restores the order.
			selected, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, original.ID)
			if err != nil {
				t.Fatal(err)
			}
			check(selected.Markdown, []string{"file-downloads", "photo-album"})
			if err := h.blog.restoreRevisionContent(adminWritingContext(t.Context()), "post", post.ID, current.Version, selected); err != nil {
				t.Fatal(err)
			}
			restored, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			check(restored.Markdown, []string{"file-downloads", "photo-album"})
			usage, err := h.blog.mediaReferences.ReferencedMedia(t.Context(), file.ID, photo.ID)
			if err != nil || !usage[file.ID].Current || !usage[photo.ID].Current {
				t.Fatal("ordering lost media references", usage, err)
			}
		})
	}
}

func TestEmptyComponentsCannotBeSaved(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := registeredBrowserHarness(t)
			h.login(t)
			for _, component := range []struct{ kind, field string }{
				{"photo-album", "album"}, {"file-downloads", "downloads"}, {"pdf-preview", "pdf"},
				{"related-posts", "related"},
				{"embed", "embed"},
				{"expandable-details", "details"},
				{"callout", "callout"},
				{"table-of-contents", "tableOfContents"},
				{"link-preview", "link"}, {"video", "video"}, {"audio", "audio"}, {"social-post", "socialPost"}, {"x-post", "xPost"}, {"bluesky-post", "blueskyPost"}, {"threads-post", "threadsPost"}, {"facebook-post", "facebookPost"}, {"image-comparison", "comparison"},
			} {
				t.Run(component.kind, func(t *testing.T) {
					fields := url.Values{
						"title": {"Empty component review"}, "slug": {"empty-" + component.kind}, "content": {"Keep this writing."},
						"componentOrder": {`["` + component.kind + `"]`}, component.field: {""},
					}
					checkError := func(path string) {
						t.Helper()
						w := h.request("POST", path, fields, hx)
						requireStatus(t, w, http.StatusUnprocessableEntity)
						if !strings.Contains(w.Body.String(), `data-error-fields="`+component.field+`"`) || !strings.Contains(w.Body.String(), "remove") || w.Header().Get("HX-Trigger") != "" {
							t.Fatal("empty component must identify the field without reporting a save", w.Body.String())
						}
						if !hx {
							page := html.UnescapeString(w.Body.String())
							if !strings.Contains(page, `name="componentOrder" value='`+fields.Get("componentOrder")+`'`) && !strings.Contains(page, `name="componentOrder" value="`+fields.Get("componentOrder")+`"`) {
								t.Fatal("ordinary error lost the added empty component")
							}
							if !strings.Contains(page, fields.Get("content")) {
								t.Fatal("ordinary error lost submitted writing")
							}
						}
					}
					checkError("/post")
					if _, err := h.blog.posts.GetBySlug(t.Context(), fields.Get("slug"), true); !errors.Is(err, errNotFound) {
						t.Fatal("empty component created a post", err)
					}
					// Removing the component allows the same writing to save.
					fields.Set("componentOrder", `[]`)
					status := http.StatusSeeOther
					if hx {
						status = http.StatusOK
					}
					requireStatus(t, h.request("POST", "/post", fields, hx), status)
					post, err := h.blog.posts.GetBySlug(t.Context(), fields.Get("slug"), true)
					if err != nil || post.Markdown != fields.Get("content") {
						t.Fatal("removing an empty component must save only the body", post, err)
					}
					versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
					if err != nil {
						t.Fatal(err)
					}
					fields.Set("version", "1")
					fields.Set("content", "Keep these unsaved edits.")
					fields.Set("published", "on")
					fields.Set("componentOrder", `["`+component.kind+`"]`)
					checkError("/post/" + post.ID)
					current, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
					if err != nil || current != post {
						t.Fatal("empty component changed saved content or publication", current, err)
					}
					history, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
					if err != nil || !reflect.DeepEqual(history, versions) {
						t.Fatal("empty component created a revision", history, err)
					}
				})
			}
		})
	}
}
