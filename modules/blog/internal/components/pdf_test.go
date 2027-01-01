package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestPDFComponent(t *testing.T) {
	file := Download{ID: strings.Repeat("a", 64) + ".pdf", Label: `A <document> "title"`, Description: "A <script>description</script>", Size: 1200}
	source, err := Join("Body", Input{"componentOrder": `["pdf-preview"]`, "pdf": downloadSource(t, file)})
	if err != nil {
		t.Fatal(err)
	}
	body, doc, err := Split(source)
	if err != nil || body != "Body" {
		t.Fatal("PDF did not round trip", doc, err)
	}
	requireContent(t, doc, "pdf-preview", pdfContent{file})
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`class="pdf-preview"`, `<iframe`, `?preview=1`, `title="` + html.EscapeString(file.Label) + `"`, html.EscapeString(file.Description), ` download `} {
		if !strings.Contains(string(rendered), part) {
			t.Fatal("missing PDF markup", part, rendered)
		}
	}
	if strings.Contains(string(rendered), "<script>") {
		t.Fatal("unescaped component text")
	}
	refs, err := MediaReferences(source, "/post/s/pdf", "")
	if err != nil || !slices.Equal(refs, []string{"/files/" + file.ID}) {
		t.Fatal("preview and download must share one canonical reference", refs, err)
	}
	feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/pdf"})
	if err != nil || strings.Contains(string(feed), "iframe") || !strings.Contains(string(feed), "https://blog.example/files/"+file.ID+"?preview=1") || !strings.Contains(string(feed), "Download") {
		t.Fatal("feed needs absolute links without a viewer", feed, err)
	}
	search := SearchText(source)
	if !strings.Contains(search, file.Label) || !strings.Contains(search, file.Description) || strings.Contains(search, file.ID) {
		t.Fatal("PDF search text", search)
	}
	for _, invalid := range []string{
		downloadSource(t, Download{ID: strings.Repeat("b", 64) + ".txt", Label: "Not a PDF"}),
		downloadSource(t, file, Download{ID: strings.Repeat("b", 64) + ".pdf", Label: "Second PDF"}),
		`[{"id":"https://external.example/file.pdf","label":"External"}]`,
	} {
		if _, err := Join("Body", Input{"pdf": invalid}); err == nil {
			t.Fatal("invalid PDF component accepted", invalid)
		}
	}
}

func TestPDFDownloadLink(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		t.Run(map[bool]string{false: "visible by default", true: "hidden"}[hidden], func(t *testing.T) {
			file := Download{ID: strings.Repeat("a", 64) + ".pdf", Label: "Document", HideDownload: hidden}
			source, err := Join("Body", Input{"pdf": downloadSource(t, file)})
			if err != nil {
				t.Fatal(err)
			}
			_, doc, err := Split(source)
			if err != nil {
				t.Fatal("download link setting did not round trip", doc, err)
			}
			requireContent(t, doc, "pdf-preview", pdfContent{file})
			if !hidden && strings.Contains(source, "hideDownload") {
				t.Fatal("default must use the original saved format")
			}
			page := NewEditorForm(source, nil)
			if page.Fields["pdf"] != downloadSource(t, file) {
				t.Fatal("editor discarded the download link setting", page.Fields["pdf"])
			}
			rendered, err := Render(source)
			if err != nil || strings.Contains(string(rendered), " download ") == hidden || !strings.Contains(string(rendered), ">Open PDF</a>") || !strings.Contains(string(rendered), "<iframe") {
				t.Fatal("incorrect PDF actions", rendered, err)
			}
			refs, err := MediaReferences(source, "/post/s/pdf", "")
			if err != nil || !slices.Equal(refs, []string{"/files/" + file.ID}) {
				t.Fatal("Open PDF must retain the canonical file reference", refs, err)
			}
			feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/pdf"})
			if err != nil || strings.Contains(string(feed), ">Download</a>") == hidden || !strings.Contains(string(feed), ">Open PDF</a>") {
				t.Fatal("feed discarded the download link setting", feed, err)
			}
			// The setting only affects PDF previews, even when the same file is also a download.
			source, err = Join("Body", Input{"downloads": downloadSource(t, file)})
			if err != nil {
				t.Fatal(err)
			}
			rendered, err = Render(source)
			if err != nil || !strings.Contains(string(rendered), " download ") {
				t.Fatal("file downloads must remain downloadable", rendered, err)
			}
		})
	}
}

func TestPDFPresentation(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "native by default", true: "presentation"}[enabled], func(t *testing.T) {
			file := Download{ID: strings.Repeat("a", 64) + ".pdf", Label: `Slides <one> "two"`, Size: 1200, Presentation: enabled, HideDownload: true}
			source, err := Join("Body", Input{"pdf": downloadSource(t, file)})
			if err != nil {
				t.Fatal(err)
			}
			_, doc, err := Split(source)
			if err != nil {
				t.Fatal("PDF presentation setting did not round trip", doc, err)
			}
			requireContent(t, doc, "pdf-preview", pdfContent{file})
			if !enabled && strings.Contains(source, "presentation") {
				t.Fatal("existing PDFs must keep their saved format")
			}
			page := NewEditorForm(source, nil)
			if page.Fields["pdf"] != downloadSource(t, file) {
				t.Fatal("editor lost the presentation setting")
			}
			rendered, err := Render(source)
			if err != nil || strings.Contains(string(rendered), "data-pdf-presentation") != enabled || strings.Contains(string(rendered), "Slides <one>") || strings.Contains(string(rendered), " download ") {
				t.Fatal("incorrect presentation rendering", rendered, err)
			}
			if enabled && (!strings.Contains(string(rendered), "data-pdf-fullscreen") || !strings.Contains(string(rendered), "<noscript><iframe")) {
				t.Fatal("presentation needs controls and a native fallback", rendered)
			}
			refs, err := MediaReferences(source, "/post/s/slides", "")
			if err != nil || !slices.Equal(refs, []string{"/files/" + file.ID}) {
				t.Fatal("presentation changed file references", refs, err)
			}
			feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/slides"})
			if err != nil || strings.Contains(string(feed), "canvas") || strings.Contains(string(feed), "iframe") || strings.Contains(string(feed), "data-pdf-presentation") || !strings.Contains(string(feed), "https://blog.example/files/"+file.ID+"?preview=1") {
				t.Fatal("feed needs a PDF link without presentation controls", feed, err)
			}
		})
	}
}
