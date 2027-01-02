package blog

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
)

func TestArticleLinksAcrossRoutes(t *testing.T) {
	h := newHarness(t)
	const body = "[Earlier](first) ![Map](map.png) [Section](#section)"
	seriesPost(t, h, "First")
	post, err := h.blog.persistPost(t.Context(), Post{Title: "Second", Markdown: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.blog.persistPage(t.Context(), Page{Title: "Guide", Markdown: body, Published: true, ChildrenDisplay: "hidden"}); err != nil {
		t.Fatal(err)
	}
	about, err := h.blog.pageStore.GetPageBySlug(t.Context(), "about", true)
	if err != nil {
		t.Fatal(err)
	}
	about.Markdown = body
	if _, err := h.blog.persistPage(t.Context(), about); err != nil {
		t.Fatal(err)
	}
	for path, prefix := range map[string]string{
		"/post/s/second": "", "/": "/post/s/", "/post/id/" + post.ID: "/post/s/",
		"/page/guide": "", "/project/s/guide": "/page/", "/page/about": "/", "/about": "",
	} {
		for _, hx := range []bool{false, true} {
			w := h.request("GET", path, nil, hx)
			requireStatus(t, w, http.StatusOK)
			for _, want := range []string{`href="` + prefix + `first">Earlier`, `src="` + prefix + `map.png"`, `href="#section">Section`} {
				if !strings.Contains(w.Body.String(), want) {
					t.Errorf("%s HTMX=%t: missing %s", path, hx, want)
				}
			}
		}
	}
}

func TestMarkdownImagePreview(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	source := "Café 🌱\n\n{size=compact}![One][picture]\n\n![Two](javascript:example)\n\n[picture]: /diagram.png"
	response := h.request("POST", "/post/preview", url.Values{"content": {source}, "imageSettings": {""}}, false)
	requireStatus(t, response, http.StatusOK)
	got := response.Body.String()
	first := strconv.Itoa(strings.Index(source, "![One]"))
	second := strconv.Itoa(strings.Index(source, "![Two]"))
	want := `<img src="/diagram.png" alt="One" data-markdown-image="` + first + `" data-markdown-image-size="compact">` +
		`<img src="" alt="Two" data-markdown-image="` + second + `">`
	if got != want {
		t.Fatalf("image-only preview = %q, want %q", got, want)
	}
}

func TestPrepareMarkdownImport(t *testing.T) {
	h := registeredHarness(t)
	request := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "https://blog.example/post/markdown-import", strings.NewReader(body))
		r.Header.Set("Content-Type", "text/plain; charset=utf-8")
		for _, cookie := range h.cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.app.Handler.ServeHTTP(w, r)
		return w
	}
	requireStatus(t, request("Hello"), http.StatusForbidden)
	h.login(t)
	for _, body := range []string{"", " \r\n ", "\xff", "hello\x00world"} {
		requireStatus(t, request(body), http.StatusUnprocessableEntity)
	}
	for _, body := range []string{
		"Text\n\n```post-components\n{\"version\":2,\"components\":[]}\n```",
		"Text\n\n```photo-album\n\n```",
		"Text\n\n<!-- hyperserver:component event -->",
	} {
		response := request(body)
		requireStatus(t, response, http.StatusUnprocessableEntity)
		if !strings.Contains(response.Body.String(), "Remove the blog component") {
			t.Fatalf("expected a component import error, got %s", response.Body)
		}
	}
	requireStatus(t, request(strings.Repeat("a", components.MaxMarkdownBytes+1)), http.StatusRequestEntityTooLarge)
	requireStatus(t, request(strings.Repeat("a", components.MaxMarkdownBytes)), http.StatusOK)
	response := request("![Image](assets/image.png)")
	requireStatus(t, response, http.StatusOK)
	if response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Body.String(), `"path":"assets/image.png"`) {
		t.Fatalf("unexpected Markdown import response: %s %s", response.Header(), response.Body)
	}
}

const readingExample = "## Café &amp; setup\n\n```go\nif ready {\n\tstart()\n}\n```\n\n" +
	"    curl --silent --show-error --fail-with-body --request GET --header 'Accept: text/html' --output /tmp/reading-tools-preview.html http://127.0.0.1:8086/post/s/reading-tools-review\n\n" +
	"## Café &amp; setup\n\n> ## Quoted text\n"

func TestMarkdownHeadingLinks(t *testing.T) {
	rendered, err := components.Render(readingExample)
	if err != nil {
		t.Fatal(err)
	}
	for _, markup := range []string{
		`<h2 id="section-café-setup">Café &amp; setup</h2>`,
		`<h2 id="section-café-setup-2">Café &amp; setup</h2>`,
		`<h2>Quoted text</h2>`,
	} {
		if !strings.Contains(string(rendered), markup) {
			t.Fatalf("expected %s in %s", markup, rendered)
		}
	}
}

func TestTableOfContentsRendering(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	body := "## Route &amp; timing\n\n" + placementMarker("table-of-contents") + "\n\n" +
		"### Bring **water**\n\n## Route &amp; timing\n\n### Café [hours](/about)\n\n" +
		"#### Extra detail\n\n> ## Quoted heading"
	fields := url.Values{
		"title": {"TOC review"}, "slug": {"toc-review"}, "published": {"on"}, "content": {body},
		"tableOfContents": {"{}"}, "componentOrder": {`["table-of-contents"]`},
	}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusSeeOther)
	response := h.request(http.MethodGet, "/post/s/toc-review", nil, false)
	requireStatus(t, response, http.StatusOK)
	page := response.Body.String()
	for _, markup := range []string{
		`<h2 id="section-route-timing">Route &amp; timing</h2>`,
		`href="#section-route-timing">Route &amp; timing</a><ul><li><a href="#section-bring-water">Bring water</a>`,
		`<h2 id="section-route-timing-2">`,
		`href="#section-café-hours">Café hours</a>`,
	} {
		if !strings.Contains(page, markup) {
			t.Fatalf("expected %s in the post", markup)
		}
	}
	start := strings.Index(page, `<nav class="post-toc"`)
	if start < 0 {
		t.Fatal("the post must contain a table of contents")
	}
	end := start + strings.Index(page[start:], "</nav>")
	nav := page[start:end]
	if strings.Contains(nav, "Extra detail") || strings.Contains(nav, "Quoted heading") || strings.Contains(nav, `href="/about"`) {
		t.Fatalf("unexpected outline contents: %s", nav)
	}
	feed := h.request(http.MethodGet, "/rss", nil, false)
	requireStatus(t, feed, http.StatusOK)
	if !strings.Contains(feed.Body.String(), "https://blog.example/post/s/toc-review#section-route-timing") {
		t.Fatal("RSS must link to the matching section in the post")
	}
}
