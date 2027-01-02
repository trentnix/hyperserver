package components

import (
	"bytes"
	"html/template"
	"io"
	"net/url"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
)

// MaxMarkdownBytes limits the UTF-8 source including serialized components.
const MaxMarkdownBytes = 256 * 1024

// Component fields use plain Markdown without the document's component transformers.
var writeComponentMarkdown = goldmark.New(goldmark.WithParserOptions(parser.WithASTTransformers(
	util.Prioritized(markdownImages{}, 100),
))).Convert

// Render converts Markdown with the default catalog. Goldmark omits raw HTML
// and filters unsafe URL schemes. Component renderers must escape user input.
func Render(source string) (template.HTML, error) {
	return RenderWithCatalog(source, defaultCatalog)
}

// RenderWithCatalog renders Markdown with the supplied component definitions.
// Overrides take precedence over catalog renderers. All renderers must produce
// HTML safe for direct inclusion in a template.
func RenderWithCatalog(source string, catalog Catalog, overrides ...renderer.NodeRenderer) (template.HTML, error) {
	var out bytes.Buffer
	var renderers []util.PrioritizedValue
	for index, definition := range catalog.definitions {
		renderers = append(renderers, util.Prioritized(definition.Renderer, 100+index))
	}
	for _, override := range overrides {
		renderers = append(renderers, util.Prioritized(override, 0))
	}
	transformers := []util.PrioritizedValue{
		util.Prioritized(markdownImages{}, 90),
		util.Prioritized(componentsTransformer{catalog: catalog}, 110),
		util.Prioritized(markdownHeadingIDs{}, 115),
	}
	if _, supported := catalog.Find("photo-album"); supported {
		transformers = append(transformers, util.Prioritized(albumTransformer{}, 100))
	}
	for index, definition := range catalog.definitions {
		if definition.TransformDocument != nil {
			transformers = append(transformers, util.Prioritized(definition.TransformDocument, 120+index))
		}
	}
	engine := goldmark.New(
		goldmark.WithParserOptions(parser.WithASTTransformers(transformers...)),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(renderers...)),
	)
	if err := engine.Convert([]byte(source), &out); err != nil {
		return "", err
	}
	return template.HTML(out.String()), nil
}

// PrepareFeedHTML adapts rendered article HTML for a feed. It resolves
// relative URLs, including fragment links, against the absolute postURL.
func PrepareFeedHTML(rendered template.HTML, postURL *url.URL) (template.HTML, error) {
	return ResolveURLs(rendered, postURL, false)
}

// ResolveURLs adapts trusted, rendered HTML for a feed or revision preview.
// It drops reader-only controls, replaces supported video frames with links
// and resolves relative links and images against base. If keepLocalFragments
// is true, links starting with # stay within the current document.
//
// Use [ResolveReaderURLs] for interactive article pages.
func ResolveURLs(rendered template.HTML, base *url.URL, keepLocalFragments bool) (template.HTML, error) {
	tokens := html.NewTokenizer(strings.NewReader(string(rendered)))
	var out strings.Builder
	readerOnly := 0
	for {
		kind := tokens.Next()
		if readerOnly > 0 {
			if kind == html.StartTagToken && tokens.Token().Data == "div" {
				readerOnly++
			}
			if kind == html.EndTagToken && tokens.Token().Data == "div" {
				readerOnly--
			}
			if kind != html.ErrorToken {
				continue
			}
		}
		switch kind {
		case html.ErrorToken:
			if tokens.Err() == io.EOF {
				return template.HTML(out.String()), nil
			}
			return "", tokens.Err()
		case html.EndTagToken:
			token := tokens.Token()
			if token.Data != "iframe" && token.Data != "audio" {
				out.Write(tokens.Raw())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			if token.Data == "div" {
				for _, attr := range token.Attr {
					if attr.Key == "data-reader-only" {
						readerOnly = 1
						break
					}
				}
				if readerOnly > 0 {
					continue
				}
			}
			if token.Data == "audio" {
				continue // The audio fallback link works in feed readers without media controls.
			}
			if token.Data == "iframe" {
				for _, attr := range token.Attr {
					if attr.Key != "src" {
						continue
					}
					if video, err := ParseVideoURL(attr.Val); err == nil {
						link := html.Token{Type: html.StartTagToken, Data: "a", Attr: []html.Attribute{{Key: "href", Val: video.ViewingURL()}}}
						out.WriteString(link.String() + "Open on " + video.Provider + "</a>")
					}
				}
				continue
			}
			resolveLink(&token, base, keepLocalFragments)
			out.WriteString(token.String())
		default:
			out.Write(tokens.Raw())
		}
	}
}

// ResolveReaderURLs makes relative links and images on an alternate route
// resolve against the article's permalink path, such as "/post/s/example".
// It preserves interactive markup, root-relative URLs and local fragment links.
// The browser resolves path segments against the permalink directory.
// The input must already be safe to render as HTML.
func ResolveReaderURLs(rendered template.HTML, path string) (template.HTML, error) {
	base := &url.URL{Path: path}
	tokens := html.NewTokenizer(strings.NewReader(string(rendered)))
	var out strings.Builder
	for kind := tokens.Next(); kind != html.ErrorToken; kind = tokens.Next() {
		// Token decodes entities in the tokenizer buffer. Copy untouched markup
		// from the original input so even attribute escaping stays intact.
		size := len(tokens.Raw())
		raw := rendered[:size]
		rendered = rendered[size:]
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			token := tokens.Token()
			if resolveLink(&token, base, true) {
				out.WriteString(token.String())
				continue
			}
		}
		out.WriteString(string(raw))
	}
	if tokens.Err() != io.EOF {
		return "", tokens.Err()
	}
	return template.HTML(out.String()), nil
}

// A colon in a relative path such as "12:30/notes" does not start a URL scheme.
var urlScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

func resolveLink(token *html.Token, base *url.URL, keepLocalFragments bool) bool {
	for i, attr := range token.Attr {
		if !(token.Data == "a" && attr.Key == "href" || token.Data == "img" && attr.Key == "src") {
			continue
		}
		if attr.Val == "" || keepLocalFragments && token.Data == "a" && strings.HasPrefix(attr.Val, "#") {
			return false
		}
		if base.Host != "" {
			ref, err := url.Parse(attr.Val)
			if err != nil || ref.IsAbs() {
				return false
			}
			token.Attr[i].Val = base.ResolveReference(ref).String()
		} else {
			if strings.HasPrefix(attr.Val, "/") || urlScheme.MatchString(attr.Val) {
				return false
			}
			// Leave dot segments and repeated slashes for the browser. Query-only
			// references need the whole permalink, not just its directory.
			prefix := base.EscapedPath()
			if attr.Val[0] != '?' && attr.Val[0] != '#' {
				prefix = prefix[:strings.LastIndexByte(prefix, '/')+1]
			}
			token.Attr[i].Val = prefix + attr.Val
		}
		return true
	}
	return false
}
