package components

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func requireContent(t *testing.T, doc Document, key string, want Content) {
	t.Helper()
	for _, component := range doc.Components {
		if component.Key() == key {
			if !reflect.DeepEqual(component.Content, want) {
				t.Fatalf("component %q = %#v, want %#v", key, component.Content, want)
			}
			return
		}
	}
	t.Fatalf("missing component %q", key)
}

func TestPostComponentsRoundTrip(t *testing.T) {
	photo := strings.Repeat("a", 64) + ".jpeg"
	file := Download{ID: strings.Repeat("b", 64) + ".pdf", Label: `A <script> & "guide"`, Description: "Long description\nwith another line", Size: 1024}
	album := `![Caption \[brackets\] \\ slash](/images/` + photo + `)`
	source, err := Join("Writing before components", Input{"album": album, "downloads": downloadSource(t, file)})
	if err != nil {
		t.Fatal(err)
	}
	page := NewEditorForm(source, nil)
	if page.BodyMarkdown != "Writing before components" || strings.TrimSpace(page.Fields["album"]) != album {
		t.Fatal("component source changed", page.BodyMarkdown, page.Fields["album"])
	}
	files, err := parseDownloads(page.Fields["downloads"])
	if err != nil || len(files) != 1 || files[0] != file {
		t.Fatal("download changed", files, err)
	}
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "&lt;script&gt;") || strings.Contains(string(rendered), "<script>") || !strings.Contains(string(rendered), `hx-boost="false" download`) {
		t.Fatal("unsafe download markup", rendered)
	}
	refs, err := MediaReferences(source, "/post/s/round-trip", "")
	if err != nil || len(refs) != 2 {
		t.Fatal("component reference extraction", refs, err)
	}
	// Removing downloads converts the album back to the existing readable format.
	legacy, err := Join(page.BodyMarkdown, Input{"album": page.Fields["album"]})
	if err != nil || !strings.Contains(legacy, "```photo-album") || strings.Contains(legacy, "post-components") {
		t.Fatal("legacy album regression", legacy, err)
	}
}

func TestComponentOrderCompatibility(t *testing.T) {
	photo := AlbumPhoto{ID: strings.Repeat("a", 64) + ".jpeg", Caption: "A saved photo"}
	file := Download{ID: strings.Repeat("b", 64) + ".txt", Label: "A saved file", Size: 17}
	legacy, err := json.Marshal(map[string]any{"version": 1, "album": []AlbumPhoto{photo}, "downloads": []Download{file}})
	if err != nil {
		t.Fatal(err)
	}
	oldSource := "Body\n\n```post-components\n" + string(legacy) + "\n```\n"
	page := NewEditorForm(oldSource, nil)
	if page.ComponentOrderJSON() != `["photo-album","file-downloads"]` {
		t.Fatal("legacy order changed", page.ComponentOrderJSON())
	}
	for _, order := range []string{`["file-downloads","photo-album"]`, `["photo-album","file-downloads"]`, ""} {
		source, err := Join(page.BodyMarkdown, Input{"album": page.Fields["album"], "downloads": page.Fields["downloads"], "componentOrder": order})
		if err != nil {
			t.Fatal(err)
		}
		_, doc, err := Split(source)
		if err != nil || doc.Version != 2 {
			t.Fatal("component upgrade lost content", doc, err)
		}
		requireContent(t, doc, "photo-album", Album{photo})
		requireContent(t, doc, "file-downloads", downloadsContent{file})
		rendered, err := Render(source)
		if err != nil {
			t.Fatal(err)
		}
		files := strings.Index(string(rendered), `class="file-downloads"`)
		album := strings.Index(string(rendered), `class="photo-album"`)
		if files < 0 || album < 0 || (files < album) != (order == `["file-downloads","photo-album"]`) {
			t.Fatal("rendered order differs", order, rendered)
		}
		search := SearchText(source)
		if (strings.Index(search, file.Label) < strings.Index(search, photo.Caption)) != (files < album) {
			t.Fatal("search text order differs from reader order")
		}
		reopened := NewEditorForm(source, nil)
		editors := reopened.EditorComponents()
		if len(editors) != len(defaultCatalog.definitions) || !slices.Equal(editors[:len(doc.Order())], doc.Order()) {
			t.Fatal("editor order differs from reader")
		}
	}
	for _, order := range []string{`["unknown"]`, `["photo-album","photo-album"]`, `{"type":"photo-album"}`, `[1]`, `[] trailing`} {
		if _, err := Join("Body", Input{"album": page.Fields["album"], "downloads": page.Fields["downloads"], "componentOrder": order}); err == nil {
			t.Fatal("invalid order accepted", order)
		}
	}
}

func TestUnknownOrderedComponentsPreserved(t *testing.T) {
	for _, envelope := range []string{
		`{"version":99,"components":[]}`,
		`{"version":2,"components":[{"type":"video","url":"keep this source"}]}`,
		`{"version":2,"components":[{"type":"photo-album","photos":[{"id":"invalid"}]}]}`,
		`{"version":2,"components":[{"type":"file-downloads","files":[],"extra":"keep"}]}`,
	} {
		source := "```post-components\n" + envelope + "\n```\n"
		page := NewEditorForm(source, nil)
		if page.BodyMarkdown != source || page.Fields["album"] != "" || page.Fields["downloads"] != "" {
			t.Fatal("unsupported component source was discarded")
		}
		if _, err := Join(source, Input{}); err == nil {
			t.Fatal("unsupported component saved silently")
		}
	}
}

func TestPostComponentsMalformedAndNested(t *testing.T) {
	entry := Download{ID: strings.Repeat("a", 64) + ".txt", Label: "Download", Size: 10}
	valid, err := Join("Body", Input{"downloads": downloadSource(t, entry)})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		"```post-components\n{\"version\":2,\"unknown\":\"must stay\"}\n```\n",
		"```post-components\nnot JSON\n```\n",
		"```post-components\n{\"version\":1,\"extra\":true}\n```\n",
		"```photo-album\nmalformed legacy photo source\n```\n",
	} {
		page := NewEditorForm(source, nil)
		if page.BodyMarkdown != source || page.Fields["downloads"] != "" || page.Fields["album"] != "" {
			t.Fatal("unsupported data discarded")
		}
		if _, err := Join(source, Input{}); err == nil {
			t.Fatal("unsupported components saved silently")
		}
		rendered, err := Render(source)
		if err != nil || !strings.Contains(string(rendered), "<pre><code") {
			t.Fatal("unsafe reader fallback", rendered, err)
		}
	}
	for _, source := range []string{
		"````markdown\n" + valid + "````\n",
		"> " + strings.ReplaceAll(strings.TrimSpace(valid), "\n", "\n> ") + "\n",
		valid + "\nWriting after a component example",
	} {
		body, doc, err := Split(source)
		if err != nil || body != source || len(doc.Components) != 0 {
			t.Fatal("ordinary example treated as component", err)
		}
		refs, err := MediaReferences(source, "/", "")
		if err != nil || len(refs) != 0 {
			t.Fatal("example indexed as attachment", refs, err)
		}
	}
	for _, body := range []string{"```go\nunfinished", "<script>\nunclosed"} {
		if _, err := Join(body, Input{"downloads": downloadSource(t, entry)}); err == nil {
			t.Fatal("component swallowed by body")
		}
	}
}

func downloadSource(t *testing.T, entries ...Download) string {
	t.Helper()
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEmptyComponentArraysCannotBeSaved(t *testing.T) {
	for _, input := range []Input{
		{"componentOrder": `["photo-album"]`, "album": " \n"},
		{"componentOrder": `["file-downloads"]`, "downloads": `[]`},
		{"componentOrder": `["file-downloads"]`, "downloads": `null`},
		{"componentOrder": `["pdf-preview"]`, "pdf": `[]`},
		{"componentOrder": `["pdf-preview"]`, "pdf": `null`},
		{"componentOrder": `["audio"]`},
	} {
		if _, err := Join("", input); err == nil {
			t.Fatal("added empty component was silently dropped", input["componentOrder"])
		}
	}
}
