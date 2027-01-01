package components

import (
	"fmt"
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestAlbumMarkdown(t *testing.T) {
	id := strings.Repeat("a", 64) + ".jpeg"
	line := `![A \[photo\] & <script> "caption"](/images/` + id + `)`
	source, err := JoinPostAlbum("Before\n\nAfter", line)
	if err != nil {
		t.Fatal(err)
	}
	body, album := splitPostAlbum(source)
	if body != "Before\n\nAfter" || strings.TrimSpace(album) != line {
		t.Fatalf("album did not round trip: %q %q", body, album)
	}
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	output := string(rendered)
	if !strings.Contains(output, `class="photo-album-grid"`) || !strings.Contains(output, `?variant=thumbnail`) || !strings.Contains(output, `A [photo] &amp; &lt;script&gt; &#34;caption&#34;`) || strings.Contains(output, `<script>`) {
		t.Fatal("album must render safe captions and thumbnails", output)
	}
	if !strings.Contains(output, `<figure><img`) || !strings.Contains(output, `</figcaption></figure></a>`) {
		t.Fatal("the photo and caption must share one linked figure", output)
	}
	if strings.Index(output, "After") > strings.Index(output, `class="photo-album"`) {
		t.Fatal("album must appear after the writing", output)
	}
	refs, err := MediaReferences(source, "/post/s/album", "")
	if err != nil || !slices.Contains(refs, "/images/"+id) {
		t.Fatal("album photos must participate in image tracking", refs, err)
	}
	for _, source := range []string{"~~~\n```photo-album\n" + line + "\n```\n~~~", "> ```photo-album\n> " + line + "\n> ```", "```go\n" + line + "\n```"} {
		body, album := splitPostAlbum(source)
		if body != source || album != "" {
			t.Fatal("ordinary code and quoted examples must remain writing", source)
		}
	}
	base, _ := url.Parse("https://blog.example/post/s/album")
	feed, err := renderFeed(source, base)
	if err != nil || !strings.Contains(string(feed), `href="https://blog.example/images/`+id) {
		t.Fatal("feeds must resolve album links", feed, err)
	}
}

func TestAlbumGridTemplate(t *testing.T) {
	first, second := strings.Repeat("a", 64)+".png", strings.Repeat("b", 64)+".jpeg"
	source, err := JoinPostAlbum("Writing", `![A & <photo> "caption"](/images/`+first+")\n![](/images/"+second+")")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "/post/id/album-test"} {
		t.Run("reader="+path, func(t *testing.T) {
			rendered, err := RenderWithCatalog(source, defaultCatalog, AlbumRenderer{URL: path})
			if err != nil {
				t.Fatal(err)
			}
			output := string(rendered)
			for _, want := range []string{
				`data-album-id="photo-album"`,
				`href="/images/` + first + `"`,
				`data-caption="A &amp; &lt;photo&gt; &#34;caption&#34;"`,
				`alt="A &amp; &lt;photo&gt; &#34;caption&#34;"`,
				`<figcaption>A &amp; &lt;photo&gt; &#34;caption&#34;</figcaption>`,
				`alt="Photo 2"`,
			} {
				if !strings.Contains(output, want) {
					t.Fatalf("missing %q in %s", want, output)
				}
			}
			if strings.Count(output, "<figcaption>") != 1 {
				t.Fatal("uncaptioned photos must not render an empty caption", output)
			}
			if path == "" {
				if strings.Contains(output, "hx-get=") || strings.Contains(output, "data-album-reader") {
					t.Fatal("plain Markdown and feeds must keep ordinary image links", output)
				}
			} else {
				for _, id := range []string{first, second} {
					if !strings.Contains(output, `hx-get="`+path+`?album=photo-album&amp;photo=`+id+`"`) {
						t.Fatal("saved album photos must request their viewer fragment", output)
					}
				}
			}
		})
	}
}

func TestAlbumGridPreviewPayload(t *testing.T) {
	photos := []AlbumPhoto{{ID: strings.Repeat("a", 64) + ".png", Caption: `[Caption] & "quoted" <script> \\ path`}}
	payload := AlbumSource(photos)
	source, err := JoinPostAlbum("Writing", payload)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := RenderWithCatalog(source, defaultCatalog, AlbumRenderer{Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`name="albumPreview" value="` + html.EscapeString(payload) + `" form="album-preview-payload"`,
		`hx-include="closest .photo-album"`,
		`hx-target="#album-reader-content"`,
	} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("missing %q in %s", want, rendered)
		}
	}
	for _, renderer := range []AlbumRenderer{{}, {URL: "/post/id/example"}} {
		rendered, err := RenderWithCatalog(source, defaultCatalog, renderer)
		if err != nil || strings.Contains(string(rendered), `name="albumPreview"`) {
			t.Fatalf("saved albums and feeds must not carry a preview payload: %s, %v", rendered, err)
		}
	}
}

func TestAlbumValidation(t *testing.T) {
	id := strings.Repeat("a", 64) + ".png"
	valid := "![](/images/" + id + ")"
	for name, source := range map[string]string{
		"external":     "![External](https://example.com/photo.png)",
		"unsafe":       "![Unsafe](javascript:alert(1))",
		"attributes":   `![Caption](/images/` + id + `" onerror="alert(1))`,
		"duplicate":    valid + "\n" + valid,
		"caption":      "![" + strings.Repeat("é", 501) + "](/images/" + id + ")",
		"invalid UTF8": "![\xff](/images/" + id + ")",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseAlbum(source); err == nil {
				t.Fatal("expected album validation failure")
			}
		})
	}
	var lines []string
	for index := range 51 {
		lines = append(lines, fmt.Sprintf("![](/images/%064x.png)", index))
	}
	if _, err := ParseAlbum(strings.Join(lines, "\n")); err == nil {
		t.Fatal("more than 50 photos accepted")
	}
	for _, source := range []string{"", valid, "\r\n" + valid + "\r\n"} {
		if _, err := ParseAlbum(source); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"```go\nUnfinished code", "<script>\nUnfinished HTML", "~~~\nUnfinished code"} {
		if _, err := JoinPostAlbum(body, valid); err == nil {
			t.Fatal("an unfinished block swallowed the album", body)
		}
	}
}

func TestAlbumFinalBlock(t *testing.T) {
	var earlier []string
	for index := range MaxAlbumPhotos {
		earlier = append(earlier, fmt.Sprintf("![Earlier %d](/images/%064x.png)", index, index))
	}
	body := "Writing\n\n```photo-album\n" + strings.Join(earlier, "\n") + "\n```\n\nFinal paragraph"
	id := strings.Repeat("f", 64) + ".jpeg"
	line := "![Managed photo](/images/" + id + ")"
	source, err := JoinPostAlbum(body, line)
	if err != nil {
		t.Fatal(err)
	}
	gotBody, gotAlbum := splitPostAlbum(source)
	if gotBody != body || strings.TrimSpace(gotAlbum) != line {
		t.Fatal("editing must preserve earlier blocks as writing and expose only the final album")
	}
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(rendered), "data-album-photo") != 1 || !strings.Contains(string(rendered), `data-caption="Managed photo"`) || !strings.Contains(string(rendered), "![Earlier 0]") {
		t.Fatal("earlier blocks must stay code without consuming the managed album limit", rendered)
	}
	refs, err := MediaReferences(source, "/post/s/album", "")
	if err != nil || !slices.Equal(refs, []string{"/images/" + id}) {
		t.Fatal("only the final album can protect or publish images", refs, err)
	}
	for _, source := range []string{body, "```photo-album\ninvalid album\n```", "> ```photo-album\n> " + line + "\n> ```", "~~~~\n```photo-album\n" + line + "\n```\n~~~~", "[Example][ref]\n\n```photo-album\n" + line + "\n```\n\n[ref]: https://example.com/"} {
		rendered, err := Render(source)
		if err != nil || strings.Contains(string(rendered), "data-album-photo") {
			t.Fatal("non-final, invalid, or nested albums must remain writing", rendered, err)
		}
	}
	trailing := "[Example][ref]\n\n```photo-album\n" + line + "\n```\n\n[ref]: https://example.com/"
	if body, album := splitPostAlbum(trailing); body != trailing || album != "" {
		t.Fatal("extracting an album must not discard trailing link definitions")
	}
}
