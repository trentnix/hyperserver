package components

import (
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestTableOfContentsNeedsTwoHeadings(t *testing.T) {
	source, err := Join("## First section\n\n## Second section\n\n#### Just one match", Input{"tableOfContents": `{"levels":[4]}`})
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := Render(source)
	if err != nil || strings.Contains(string(rendered), "post-toc") {
		t.Fatalf("one heading must not render a table of contents: %s, %v", rendered, err)
	}
}

func TestTableOfContentsLevelSettings(t *testing.T) {
	for _, tc := range []struct {
		source, saved string
	}{
		{`{}`, `{}`}, {`{"levels":[3,2]}`, `{}`}, {`{"levels":[6,4,1]}`, `{"levels":[1,4,6]}`},
		{`{"levels":[]}`, ""}, {`{"levels":null}`, ""}, {`{"levels":[0,7]}`, ""},
		{`{"levels":[2,2]}`, ""}, {`{"levels":[2.5]}`, ""}, {`{"other":true}`, ""},
	} {
		t.Run(tc.source, func(t *testing.T) {
			settings, err := parseTableOfContents(tc.source)
			if tc.saved == "" {
				if err == nil {
					t.Fatal("invalid levels were accepted")
				}
				return
			}
			if err != nil || settings.EditorSource() != tc.saved {
				t.Fatalf("expected %s, got %+v, %v", tc.saved, settings, err)
			}
		})
	}
}

func TestTableOfContentsSelectedLevels(t *testing.T) {
	const secondID = "table-of-contents:00000000000000000000000000000002"
	body := placementMarker("table-of-contents") + "\n\n# Before leaving\n\n## Equipment\n\n### Essentials\n\n#### Bring water\n\n###### Check the seal\n\n" +
		placementMarker(secondID) + "\n\n## At the trailhead\n\n#### Map check"
	source, err := Join(body, Input{
		"componentOrder":  writing.JSON([]string{"table-of-contents", secondID}),
		"tableOfContents": `{"levels":[1,3,4,6]}`, secondID: `{"levels":[2,4]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	outlines := strings.Split(string(rendered), `<nav class="post-toc"`)
	if len(outlines) != 3 {
		t.Fatalf("expected two outlines, got %s", rendered)
	}
	first, _, _ := strings.Cut(outlines[1], "</nav>")
	second, _, _ := strings.Cut(outlines[2], "</nav>")
	if !strings.Contains(first, `href="#section-essentials">Essentials</a><ul><li><a href="#section-bring-water">Bring water</a><ul><li><a href="#section-check-the-seal">Check the seal</a>`) ||
		!strings.Contains(first, `</ul></li><li><a href="#section-map-check">Map check</a>`) || strings.Contains(first, "Equipment") {
		t.Fatalf("unexpected first outline: %s", first)
	}
	if !strings.Contains(second, `href="#section-equipment">Equipment</a><ul><li><a href="#section-bring-water">Bring water</a>`) ||
		strings.Contains(second, "Essentials") || strings.Contains(second, "Before leaving") {
		t.Fatalf("unexpected second outline: %s", second)
	}
}
