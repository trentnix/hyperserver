package components

import (
	"bytes"
	"html/template"
	"io"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
)

const MaxMarkdownBytes = 256 * 1024

// Component fields use plain Markdown without the document's component transformers.
var writeComponentMarkdown = goldmark.New(goldmark.WithParserOptions(parser.WithASTTransformers(
	util.Prioritized(markdownImages{}, 100),
))).Convert

// Render is the trust boundary for rendered blog content. Goldmark omits raw
// HTML and unsafe URL schemes. Previews and published pages use the same renderer.
func Render(source string) (template.HTML, error) {
	return RenderWithCatalog(source, defaultCatalog)
}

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

// PrepareFeedHTML resolves feed links against the published post, including fragment-only links.
func PrepareFeedHTML(rendered template.HTML, postURL *url.URL) (template.HTML, error) {
	return ResolveURLs(rendered, postURL, false)
}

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
			for i, attr := range token.Attr {
				if attr.Val == "" || !(token.Data == "a" && attr.Key == "href" || token.Data == "img" && attr.Key == "src") {
					continue
				}
				if keepLocalFragments && token.Data == "a" && strings.HasPrefix(attr.Val, "#") {
					continue
				}
				ref, err := url.Parse(attr.Val)
				if err == nil && !ref.IsAbs() {
					token.Attr[i].Val = base.ResolveReference(ref).String()
				}
			}
			out.WriteString(token.String())
		default:
			out.Write(tokens.Raw())
		}
	}
}
