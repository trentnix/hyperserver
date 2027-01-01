package components

import (
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestRelatedComponent(t *testing.T) {
	id := strings.Repeat("A", 26)
	value := Related{Title: `More <script> & reading`, Posts: []string{id}}
	source, err := Join("Body", Input{"related": writing.JSON(value), "componentOrder": `["related-posts"]`})
	if err != nil {
		t.Fatal(err)
	}
	page := NewEditorForm(source, nil)
	if page.Fields["related"] != writing.JSON(value) || !strings.Contains(SearchText(source), value.Title) || strings.Contains(SearchText(source), id) {
		t.Fatal("component must preserve its content and index authored text only")
	}
	if refs, err := MediaReferences(source, "/post/s/example", ""); err != nil || len(refs) != 0 {
		t.Fatal("post links must not become media references", refs, err)
	}
	for _, invalid := range []string{"{}", "null", `{"posts":[]}`, `{"posts":["../bad"]}`, `{"posts":["` + id + `","` + id + `"]}`, `{"posts":["` + id + `"],"unknown":true}`, writing.JSON(Related{Title: strings.Repeat("x", 241), Posts: value.Posts})} {
		if _, err := parseRelated(invalid); err == nil {
			t.Fatalf("accepted invalid component: %s", invalid)
		}
	}
	for _, invalid := range []Related{
		{Posts: []string{id}, Links: []string{RelatedPagePrefix + id}},
		{Posts: []string{RelatedPagePrefix + id}},
		{Links: []string{"post:" + id}},
		{Links: []string{RelatedPagePrefix + id, RelatedPagePrefix + id}},
	} {
		if _, err := parseRelated(writing.JSON(invalid)); err == nil {
			t.Fatalf("accepted invalid related links: %+v", invalid)
		}
	}
	bounded := Related{}
	for i := range MaxRelatedLinks + 1 {
		bounded.Posts = append(bounded.Posts, strings.Repeat(string(rune('A'+i)), 26))
	}
	if _, err := parseRelated(writing.JSON(bounded)); err == nil {
		t.Fatal("accepted more than 12 posts")
	}
	bounded.Posts = bounded.Posts[:MaxRelatedLinks]
	if _, err := parseRelated(writing.JSON(bounded)); err != nil {
		t.Fatal("rejected the selection limit", err)
	}
	reader := RelatedRenderer{Links: map[string]RelatedLink{id: {Title: `A <b>title</b>`, Path: "/post/s/target"}}}
	rendered, err := RenderWithCatalog(source, defaultCatalog, reader)
	if err != nil || !strings.Contains(string(rendered), "A &lt;b&gt;title&lt;/b&gt;") || strings.Contains(string(rendered), "<script>") || strings.Contains(string(rendered), "<b>") {
		t.Fatal("unsafe link rendering", rendered, err)
	}
	if rendered, err := Render(source); err != nil || strings.Contains(string(rendered), "related-posts") {
		t.Fatal("pure rendering must omit unresolved references", rendered, err)
	}
}
