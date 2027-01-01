package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestComparisonComponent(t *testing.T) {
	value := Comparison{BeforeID: strings.Repeat("a", 64) + ".png", AfterID: strings.Repeat("b", 64) + ".jpeg", BeforeLabel: `Original <image> & "source"`, AfterLabel: "Revised", Title: `<script>Title</script>`, Caption: "A comparison & context.\nA second line.", BeforeAlt: `Before "edits"`, AfterAlt: "After edits"}
	source, err := Join("Body", Input{"comparison": writing.JSON(value), "video": `{"url":"https://youtu.be/M7lc1UVf-VE"}`, "componentOrder": `["image-comparison","video"]`})
	if err != nil {
		t.Fatal(err)
	}
	body, components, err := Split(source)
	if err != nil || body != "Body" || len(components.Components) != 2 || components.Components[0].Content.EditorSource() != writing.JSON(value) {
		t.Fatal("comparison did not round trip", components, err)
	}
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{html.EscapeString(value.Title), html.EscapeString(value.Caption), html.EscapeString(value.BeforeAlt), `>` + html.EscapeString(value.BeforeLabel) + `</span>`, `aria-valuetext="` + html.EscapeString("50% "+value.BeforeLabel+", 50% "+value.AfterLabel) + `"`, `type="range"`, "/images/" + value.AfterID + "?variant=display"} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("reader missing %q: %s", want, rendered)
		}
	}
	if strings.Contains(string(rendered), "<script>") || strings.Index(string(rendered), "image-comparison") > strings.Index(string(rendered), "video-component") {
		t.Fatal("unsafe content or incorrect component order", rendered)
	}
	feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example"})
	if err != nil || strings.Count(string(feed), "<img") != 2 || !strings.Contains(string(feed), "https://blog.example/images/"+value.BeforeID) || !strings.Contains(string(feed), html.EscapeString(value.BeforeLabel)) || strings.Contains(string(feed), `type="range"`) || strings.Contains(string(feed), "comparison-divider") {
		t.Fatal("feed must retain both absolute image URLs without controls", feed, err)
	}
	refs, err := MediaReferences(source, "/post/s/comparison", "")
	if err != nil || len(refs) != 2 || !slices.Contains(refs, "/images/"+value.BeforeID) || !slices.Contains(refs, "/images/"+value.AfterID) {
		t.Fatal("both images must retain their references", refs, err)
	}
	search := SearchText(source)
	if !strings.Contains(search, value.Caption) || !strings.Contains(search, value.AfterAlt) || !strings.Contains(search, value.BeforeLabel) || strings.Contains(search, value.BeforeID) {
		t.Fatal("search must use authored text", search)
	}
	for _, raw := range []string{
		`null`, `{}`, `{"beforeID":"` + value.BeforeID + `"}`, `{"beforeID":"/images/` + value.BeforeID + `","afterID":"` + value.AfterID + `"}`,
		`{"beforeID":"` + value.BeforeID + `","afterID":"` + value.AfterID + `","html":"bad"}`, writing.JSON(Comparison{BeforeID: value.BeforeID, AfterID: value.BeforeID}),
		writing.JSON(Comparison{BeforeID: value.BeforeID, AfterID: value.AfterID, Title: strings.Repeat("a", 241)}),
		writing.JSON(Comparison{BeforeID: value.BeforeID, AfterID: value.AfterID, Caption: strings.Repeat("a", 1001)}),
		writing.JSON(Comparison{BeforeID: value.BeforeID, AfterID: value.AfterID, AfterAlt: strings.Repeat("a", 501)}),
		writing.JSON(Comparison{BeforeID: value.BeforeID, AfterID: value.AfterID, BeforeLabel: strings.Repeat("界", 81)}),
		writing.JSON(Comparison{BeforeID: value.BeforeID, AfterID: value.AfterID, AfterLabel: strings.Repeat("a", 81)}),
	} {
		if _, err := Join("Body", Input{"comparison": raw}); err == nil {
			t.Fatal("invalid comparison accepted", raw)
		}
	}
	if _, err := Join("Body", Input{"componentOrder": `["image-comparison"]`}); !slices.Equal(writing.Fields(err), []string{"comparison"}) {
		t.Fatal("an empty comparison must identify its field", err)
	}
}

func TestComparisonLabels(t *testing.T) {
	for _, test := range []struct {
		name, before, after, wantBefore, wantAfter string
	}{
		{"existing content", "", "", "Before", "After"},
		{"blank labels", " \t", "\n ", "Before", "After"},
		{"custom labels", ` Original <image> `, "Revised", "Original <image>", "Revised"},
		{"maximum label", strings.Repeat("界", 80), "", strings.Repeat("界", 80), "After"},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := Comparison{BeforeID: strings.Repeat("a", 64) + ".png", AfterID: strings.Repeat("b", 64) + ".jpeg", BeforeLabel: test.before, AfterLabel: test.after}
			source, err := Join("", Input{"comparison": writing.JSON(value)})
			if err != nil {
				t.Fatal(err)
			}
			rendered, err := Render(source)
			if err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{test.wantBefore, test.wantAfter} {
				for _, want := range []string{`alt="` + html.EscapeString(label) + `"`, `>` + html.EscapeString(label) + `</span>`} {
					if !strings.Contains(string(rendered), want) {
						t.Fatalf("missing label or fallback description %q: %s", want, rendered)
					}
				}
			}
		})
	}
}
