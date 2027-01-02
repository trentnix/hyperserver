package components

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// Link stores a link preview and an optional local image reference.
type Link struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	SiteName    string `json:"siteName,omitempty"`
	ImageID     string `json:"imageID,omitempty"`
	HideImage   bool   `json:"hideImage,omitempty"`
}

func validateLink(link *Link) error {
	if link == nil {
		return nil
	}
	if _, err := writing.LinkURL(link.URL); err != nil {
		return err
	}
	if strings.TrimSpace(link.Title) == "" || !utf8.ValidString(link.Title) || utf8.RuneCountInString(link.Title) > 240 {
		return writing.Error("Give the link a title of at most 240 characters.")
	}
	if !utf8.ValidString(link.Description) || utf8.RuneCountInString(link.Description) > 1000 || !utf8.ValidString(link.SiteName) || utf8.RuneCountInString(link.SiteName) > 200 {
		return writing.Error("Keep the description under 1,000 characters and the site name under 200 characters.")
	}
	if link.ImageID != "" && !media.ValidImageID(link.ImageID) {
		return writing.Error("Choose an uploaded image for the link preview.")
	}
	return nil
}

func parseLink(source string) (*Link, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var link *Link
	if err := writing.DecodeJSON(source, &link); err != nil || link == nil || !utf8.ValidString(source) {
		return nil, writing.Error("Unable to read the link preview. Check its source before saving.")
	}
	return link, validateLink(link)
}

type linkNode struct {
	ast.BaseBlock
	Link Link
}

var linkKind = ast.NewNodeKind("LinkPreview")

func (*linkNode) Kind() ast.NodeKind { return linkKind }

func (n *linkNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type linkRenderer struct{}

func (linkRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(linkKind, func(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		link := node.(*linkNode).Link
		u, _ := writing.LinkURL(link.URL) // Component validation runs before creating this node.
		domain := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		fmt.Fprintf(writer, `<section class="link-preview" aria-label="Link preview"><a class="link-preview-card" href="%s" hx-boost="false" rel="noopener"><span class="link-preview-details"><span class="link-preview-domain">%s</span><strong class="link-preview-title">%s</strong>`, html.EscapeString(link.URL), html.EscapeString(domain), html.EscapeString(link.Title))
		if link.Description != "" {
			fmt.Fprintf(writer, `<span class="link-preview-description">%s</span>`, html.EscapeString(link.Description))
		}
		if link.SiteName != "" {
			fmt.Fprintf(writer, `<span class="link-preview-site">%s</span>`, html.EscapeString(link.SiteName))
		}
		writer.WriteString(`</span>`)
		if link.ImageID != "" && !link.HideImage {
			fmt.Fprintf(writer, `<img src="/images/%s?variant=thumbnail" alt="" loading="lazy">`, link.ImageID)
		}
		writer.WriteString(`</a></section>`)
		return ast.WalkSkipChildren, nil
	})
}

func linkDefinition() Definition {
	return Definition{
		Kind: "link-preview", Field: "link", Payload: "link",
		Name: "Link preview", Summary: "A card with a title, description, and image", EmptyMessage: "Enter a link or remove the link preview.",
		TemplateFile: "templates/components/link.html", Template: "blog.linkEditor", Icon: "blog.linkIcon", Script: "link-editor.js",
		Parse:    func(source string) (Content, error) { return parseLink(source) },
		Renderer: linkRenderer{},
	}
}

func (value *Link) Empty() bool { return value == nil }

func (value *Link) EditorSource() string {
	if value.Empty() {
		return ""
	}
	return writing.JSON(value)
}

func (value *Link) SearchText() string {
	return "\n" + value.Title + "\n" + value.Description + "\n" + value.SiteName
}

func (value *Link) Media() []Media {
	if value.ImageID == "" {
		return nil
	}
	return []Media{{ID: value.ImageID}}
}

func (value *Link) Node() ast.Node { return &linkNode{Link: *value} }
