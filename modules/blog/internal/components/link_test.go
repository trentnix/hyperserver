package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestLinkComponent(t *testing.T) {
	link := Link{URL: "https://example.test/story?query=a&other=b", Title: `A <script>title</script>`, Description: `A "description"`, SiteName: "Example & site", ImageID: strings.Repeat("a", 64) + ".png"}
	for _, hidden := range []bool{false, true} {
		link.HideImage = hidden
		source, err := Join("Body", Input{"link": writing.JSON(link), "componentOrder": `["link-preview"]`})
		if err != nil {
			t.Fatal(err)
		}
		body, doc, err := Split(source)
		if err != nil || body != "Body" {
			t.Fatal("link did not round trip", doc, err)
		}
		requireContent(t, doc, "link-preview", &link)
		page := NewEditorForm(source, nil)
		if page.Fields["link"] != writing.JSON(link) {
			t.Fatal("editor discarded the link")
		}
		rendered, err := Render(source)
		if err != nil || strings.Contains(string(rendered), "<script>") || !strings.Contains(string(rendered), html.EscapeString(link.Title)) || !strings.Contains(string(rendered), `href="https://example.test/story?query=a&amp;other=b"`) || strings.Contains(string(rendered), "<img") == hidden {
			t.Fatal("unsafe or incorrect card", rendered, err)
		}
		refs, err := MediaReferences(source, "/post/s/link", "")
		if err != nil || !slices.Contains(refs, "/images/"+link.ImageID) {
			t.Fatal("hidden thumbnails must retain their saved reference", refs, err)
		}
		feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/link"})
		if err != nil || !strings.Contains(string(feed), "https://example.test/story") || !hidden && !strings.Contains(string(feed), "https://blog.example/images/"+link.ImageID) {
			t.Fatal("feed card needs absolute destinations", feed, err)
		}
		search := SearchText(source)
		if !strings.Contains(search, link.Title) || !strings.Contains(search, link.Description) || !strings.Contains(search, link.SiteName) || strings.Contains(search, link.ImageID) {
			t.Fatal("incorrect search text", search)
		}
	}
	for _, source := range []string{`null`, `{"url":"javascript:alert(1)","title":"Bad"}`, `{"url":"https://example.test/","title":""}`, `{"url":"https://example.test/","title":"Good","imageID":"https://attacker.test/track.png"}`, `{"url":"https://example.test/","title":"Good","unexpected":true}`} {
		if _, err := Join("Body", Input{"link": source}); err == nil {
			t.Fatal("invalid link accepted", source)
		}
	}
	file := Download{ID: strings.Repeat("b", 64) + ".txt", Label: "Notes"}
	source, err := Join("Body", Input{"downloads": downloadSource(t, file), "link": writing.JSON(link), "componentOrder": `["link-preview","file-downloads"]`})
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := Render(source)
	if err != nil || strings.Index(string(rendered), `class="link-preview"`) >= strings.Index(string(rendered), `class="file-downloads"`) {
		t.Fatal("link order was not preserved", rendered, err)
	}
}
