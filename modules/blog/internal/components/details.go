package components

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// Details displays a Markdown body under an expandable heading.
type Details struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func detailsDefinition() Definition {
	return Definition{
		Kind: "expandable-details", Field: "details", Payload: "details",
		Name: "Expandable details", Summary: "Markdown readers can expand", EmptyMessage: "Enter a title and details or remove the component.",
		TemplateFile: "templates/components/details.html", Template: "blog.detailsEditor", Icon: "blog.detailsIcon", Script: "markdown-component-editor.js",
		Parse:        func(source string) (Content, error) { return parseDetails(source) },
		Renderer:     detailsRenderer{},
		FeedRenderer: detailsRenderer{expanded: true},
	}
}

func parseDetails(source string) (*Details, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var details *Details
	if err := writing.DecodeJSON(source, &details); err != nil || details == nil || !utf8.ValidString(source) {
		return nil, writing.Error("Unable to read the expandable details. Check its source before saving.")
	}
	details.Title = strings.TrimSpace(details.Title)
	if details.Title == "" || utf8.RuneCountInString(details.Title) > 240 {
		return nil, writing.Error("Enter a title of at most 240 characters for the expandable details.")
	}
	if strings.TrimSpace(details.Body) == "" || utf8.RuneCountInString(details.Body) > 20000 {
		return nil, writing.Error("Enter details of at most 20,000 characters.")
	}
	return details, nil
}

func (d *Details) Empty() bool { return d == nil }

func (d *Details) EditorSource() string { return writing.JSON(d) }

func (d *Details) SearchText() string { return "\n" + d.Title + "\n" + d.Body }

func (d *Details) Media() []Media { return nil }

func (d *Details) Node() ast.Node { return &detailsNode{Details: *d} }

type detailsNode struct {
	ast.BaseBlock
	Details Details
}

var detailsKind = ast.NewNodeKind("ExpandableDetails")

func (*detailsNode) Kind() ast.NodeKind { return detailsKind }

func (n *detailsNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type detailsRenderer struct{ expanded bool }

func (r detailsRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(detailsKind, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		details := node.(*detailsNode).Details
		title := html.EscapeString(details.Title)
		if r.expanded {
			fmt.Fprintf(w, `<div><p><strong>%s</strong></p>`, title)
		} else {
			fmt.Fprintf(w, `<details class="expandable-details"><summary>%s</summary><div class="expandable-details-body">`, title)
		}
		// Plain Markdown keeps nested component fences as code and omits raw HTML.
		if err := writeComponentMarkdown([]byte(details.Body), w); err != nil {
			return ast.WalkStop, err
		}
		w.WriteString(`</div>`)
		if !r.expanded {
			w.WriteString(`</details>`)
		}
		return ast.WalkSkipChildren, nil
	})
}
