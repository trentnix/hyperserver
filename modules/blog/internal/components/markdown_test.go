package components

import (
	"html/template"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestMarkdownImageSize(t *testing.T) {
	const limitImageHeight = "{size=limit-height}"
	for _, tc := range []struct {
		name, source, want, size string
	}{
		{"default", "![Diagram](/image.png)", `<img src="/image.png" alt="Diagram" data-markdown-image="">`, ""},
		{"limited", limitImageHeight + "![Diagram](/image.png)", `<img`, "limit-height"},
		{"unicode", "Café 🌱 " + limitImageHeight + "![Diagram](/image.png)", `Café 🌱 <img`, "limit-height"},
		{"linked reference", "[" + limitImageHeight + "![Diagram][figure]](/page/example)\n\n[figure]: /image.png", `<a href="/page/example"><img`, "limit-height"},
		{"escaped", `\` + limitImageHeight + "![Diagram](/image.png)", limitImageHeight + "<img", ""},
		{"separated", limitImageHeight + " ![Diagram](/image.png)", limitImageHeight + " <img", ""},
		{"code", "`" + limitImageHeight + "![Diagram](/image.png)`", "<code>" + limitImageHeight, ""},
		{"compact", "{size=compact}![Diagram](/image.png)", `<img`, "compact"},
		{"medium", "{size=medium}![Diagram](/image.png)", `<img`, "medium"},
		{"width only", "{size=custom max-width=480}![Diagram](/image.png)", `style="--markdown-image-max-width:480px;"`, "custom"},
		{"height only", "{size=custom max-height=4096}![Diagram](/image.png)", `style="--markdown-image-max-height:4096px;"`, "custom"},
		{"both limits", "{size=custom max-width=260 max-height=540}![Diagram](/image.png)", `style="--markdown-image-max-width:260px;--markdown-image-max-height:540px;"`, "custom"},
		{"too large", "{size=custom max-width=4097}![Diagram](/image.png)", `{size=custom max-width=4097}<img`, ""},
		{"style declaration", "{size=custom max-width=400px;color:red}![Diagram](/image.png)", `{size=custom max-width=400px;color:red}<img`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			html, err := Render(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			got := string(html)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("rendered %s, want %s", got, tc.want)
			}
			if tc.size == "" && strings.Contains(got, `data-markdown-image-size=`) ||
				tc.size != "" && (!strings.Contains(got, `data-markdown-image-size="`+tc.size+`"`) || strings.Contains(got, "{size=")) {
				t.Fatalf("unexpected size marker rendering: %s", got)
			}
		})
	}
}

func TestMarkdownImportImages(t *testing.T) {
	const uploaded = "/images/uploaded.png"
	const definition = `[figure]: a/../image%20file.png 'A "quote" &amp; more'`
	for _, tc := range []struct {
		name, source, want string
		paths              []string
	}{
		{
			name:   "sized linked image with Unicode and an angled path",
			source: "Café 🌱 [`{size=compact}`{size=custom max-height=480}![A \\[label\\]](<./figures/first image.png> 'Title')](/about)",
			want:   "Café 🌱 [`{size=compact}`{size=custom max-height=480}![A \\[label\\]](<" + uploaded + "> 'Title')](/about)",
			paths:  []string{"figures/first image.png"},
		},
		{
			name:   "reference forms and a link to the same reference",
			source: "[Read][figure]\n\n![Photo][figure] ![figure][] ![figure]\n\n" + definition,
			want:   "[Read][figure]\n\n![Photo](<" + uploaded + `> "A &#34;quote&#34; &amp; more") ![figure](<` + uploaded + `> "A &#34;quote&#34; &amp; more") ![figure](<` + uploaded + `> "A &#34;quote&#34; &amp; more")` + "\n\n" + definition,
			paths:  []string{"image file.png", "image file.png", "image file.png"},
		},
		{
			name:   "blockquote with multiline image",
			source: "> ![A\n> label](\n> path/photo.png\n> \"My title\"\n> )",
			want:   "> ![A\n> label](\n> <" + uploaded + ">\n> \"My title\"\n> )",
			paths:  []string{"path/photo.png"},
		},
		{
			name:   "escaped path, query, and fragment",
			source: `![File](folder/picture\(a\).png?variant=thumbnail&test=1#section)`,
			want:   "![File](<" + uploaded + "?variant=thumbnail&amp;test=1#section>)",
			paths:  []string{"folder/picture(a).png"},
		},
		{
			name:   "site and remote images, links, code, and raw HTML",
			source: "![Remote](https://example.com/file.png) ![Site](/images/a.png) ![CDN](//example.com/a.png) [Link](file.png) `![Code](file.png)` <img src=\"file.png\">\n\n```\n![Example](file.png)\n```",
		},
		{
			name:   "image in alt text is not displayed",
			source: "![Parent ![Child](child.png)](parent.png)",
			want:   "![Parent ![Child](child.png)](<" + uploaded + ">)",
			paths:  []string{"parent.png"},
		},
		{
			name:   "reference at end of file",
			source: "[figure]: x.png\n\n![figure]",
			want:   "[figure]: x.png\n\n![figure](<" + uploaded + ">)",
			paths:  []string{"x.png"},
		},
		{
			name:   "directory destinations are local references",
			source: "![Current](.) ![Parent](..) ![Directory](folder/)",
			want:   "![Current](<" + uploaded + ">) ![Parent](<" + uploaded + ">) ![Directory](<" + uploaded + ">)",
			paths:  []string{".", "..", "folder/"},
		},
		{
			name:   "component format example inside a quote",
			source: "> ```post-components\n> Example\n> ```\n>\n> <!-- hyperserver:component event -->",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edits, err := ImportImages([]byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			var result strings.Builder
			var paths []string
			cursor := 0
			for _, edit := range edits {
				result.WriteString(tc.source[cursor:edit.Start] + edit.Before + uploaded + edit.After)
				cursor = edit.End
				paths = append(paths, edit.Path)
			}
			result.WriteString(tc.source[cursor:])
			want := tc.want
			if want == "" {
				want = tc.source
			}
			if result.String() != want || !slices.Equal(paths, tc.paths) {
				t.Fatalf("got %q, paths %q\nwant %q, paths %q", result.String(), paths, want, tc.paths)
			}
		})
	}
}

func renderFeed(source string, base *url.URL) (template.HTML, error) {
	rendered, err := RenderWithCatalog(source, Default().ForFeed())
	if err != nil {
		return "", err
	}
	return PrepareFeedHTML(rendered, base)
}

func TestReaderURLsPreserveInteractiveMarkup(t *testing.T) {
	const controls = `<div data-reader-only><audio controls src="/clip"></audio><iframe src="https://example.org"></iframe></div>`
	const unchanged = `<a href="//cdn.example/a">CDN</a><a href="https://example.org/">Site</a><a href="">Blocked</a>`
	const link = `<a href="other?x=1&amp;y=2#part">Café</a>`
	got, err := ResolveReaderURLs(controls+link+unchanged, "/post/s/hello")
	if err != nil || got != controls+`<a href="/post/s/other?x=1&amp;y=2#part">Café</a>`+unchanged {
		t.Fatalf("reader HTML=%q, error=%v", got, err)
	}
}

func TestReaderURLsLeavePathResolutionToBrowser(t *testing.T) {
	for _, tc := range []struct{ markdown, want string }{
		{`[Earlier](12:30/../first)`, `href="/post/s/12:30/../first"`},
		{`![Map](2027-01-01T18:30:00Z.jpg)`, `src="/post/s/2027-01-01T18:30:00Z.jpg"`},
		{`[Open](web+app:guide)`, `href="web+app:guide"`},
		{`[Earlier](%2e%2e/../first)`, `href="/post/s/%2e%2e/../first"`},
		{`![Map](../..//another)`, `src="/post/s/../..//another"`},
		{`[Options](?view=all#posts)`, `href="/post/s/hello?view=all#posts"`},
	} {
		rendered, err := Render(tc.markdown)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ResolveReaderURLs(rendered, "/post/s/hello")
		if err != nil || !strings.Contains(string(got), tc.want) {
			t.Errorf("%s: HTML=%q, error=%v, want %s", tc.markdown, got, err, tc.want)
		}
	}
}

// TestFeedHTML keeps feed references equivalent to links on the post page.
func TestFeedHTML(t *testing.T) {
	base, _ := url.Parse("https://blog.example/post/s/hello")
	for _, tc := range []struct{ markdown, want string }{
		{`![photo](/images/one)`, `src="https://blog.example/images/one"`},
		{`[root](/about)`, `href="https://blog.example/about"`},
		{`[relative](other?x=1&y=2#part)`, `href="https://blog.example/post/s/other?x=1&amp;y=2#part"`},
		{`[fragment](#part)`, `href="https://blog.example/post/s/hello#part"`},
		{`[query](?a=1&amp;b=2)`, `href="https://blog.example/post/s/hello?a=1&amp;b=2"`},
		{`![external](//cdn.example/a.png)`, `src="https://cdn.example/a.png"`},
		{`[absolute](https://other.example/a)`, `href="https://other.example/a"`},
		{`[mail](mailto:reader@example.test)`, `href="mailto:reader@example.test"`},
		{`[escaped](/a%20b?q=%22x%22)`, `href="https://blog.example/a%20b?q=%22x%22"`},
		{`[bad](javascript:alert%281%29)`, `href=""`},
		{`![bad](javascript:alert%281%29)`, `src=""`},
		{`[bad](jav&#x61;script:alert%281%29)`, `href=""`},
		{"`[code](/about)`", `<code>[code](/about)</code>`},
	} {
		t.Run(tc.markdown, func(t *testing.T) {
			got, err := renderFeed(tc.markdown, base)
			if err != nil || !strings.Contains(string(got), tc.want) {
				t.Fatalf("feed HTML=%q, error=%v, want %q", got, err, tc.want)
			}
		})
	}
	got, err := renderFeed(`<script>alert(1)</script>`, base)
	if err != nil || strings.Contains(string(got), "<script>") {
		t.Fatalf("raw HTML was enabled: %q, %v", got, err)
	}
}
