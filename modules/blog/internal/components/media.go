package components

import (
	"html/template"
	"io"
	"strings"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"golang.org/x/net/html"
)

// MediaReferences indexes rendered images and download links, not URL-like text
// in code blocks, comments, or unused Markdown link definitions.
func MediaReferences(source, contentPath, preview string) ([]string, error) {
	rendered, err := Render(source)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]bool)
	// Components report every upload, including optional hidden media.
	_, components, _ := Split(source)
	for _, component := range components.Components {
		for _, item := range component.Content.Media() {
			refs[media.URL(item.ID)] = true
		}
	}
	if preview != "" {
		refs["/images/"+preview] = true
	}
	tokens := html.NewTokenizer(strings.NewReader(string(rendered)))
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			result := make([]string, 0, len(refs))
			for ref := range refs {
				result = append(result, ref)
			}
			return result, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			for _, attr := range token.Attr {
				if ((token.Data == "img" || token.Data == "audio") && attr.Key == "src") || (token.Data == "a" && attr.Key == "href") {
					if ref := media.ReferenceURL(attr.Val, contentPath); ref != "" {
						refs[ref] = true
					}
				}
			}
		}
	}
}

// MarkMissingMedia replaces missing uploads in already-sanitized Markdown HTML.
// It preserves the stored source and never adds user-provided HTML.
func MarkMissingMedia(rendered template.HTML, missing map[string]bool) (template.HTML, error) {
	if len(missing) == 0 {
		return rendered, nil
	}
	tokens := html.NewTokenizer(strings.NewReader(string(rendered)))
	var out strings.Builder
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			if tokens.Err() == io.EOF {
				return template.HTML(out.String()), nil
			}
			return "", tokens.Err()
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			deleted := false
			if token.Data == "img" || token.Data == "a" || token.Data == "audio" {
				for _, attr := range token.Attr {
					if (attr.Key == "src" || attr.Key == "href") && missing[media.ReferenceURL(attr.Val, "/")] {
						deleted = true
					}
				}
			}
			if deleted {
				if token.Data == "img" {
					out.WriteString(`<span class="missing-image">Image deleted</span>`)
				} else if token.Data == "audio" {
					out.WriteString(`<p class="missing-image">Audio file deleted</p>`)
					token.Attr = []html.Attribute{{Key: "hidden", Val: ""}}
					out.WriteString(token.String())
				} else {
					for i, attr := range token.Attr {
						if attr.Key == "href" {
							token.Attr = append(token.Attr[:i], token.Attr[i+1:]...)
							break
						}
					}
					token.Attr = append(token.Attr, html.Attribute{Key: "aria-disabled", Val: "true"}, html.Attribute{Key: "title", Val: "File deleted"})
					out.WriteString(token.String())
				}
			} else {
				out.WriteString(token.String())
			}
		default:
			out.Write(tokens.Raw())
		}
	}
}
