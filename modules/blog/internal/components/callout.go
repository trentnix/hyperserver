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

// Callout highlights a Markdown passage with an optional title and style.
type Callout struct {
	Title string `json:"title,omitempty"`
	Body  string `json:"body"`
	Style string `json:"style,omitempty"`
}

func calloutDefinition() Definition {
	return Definition{
		Kind: "callout", Field: "callout", Payload: "callout",
		Name: "Callout", Summary: "Highlight a note", EmptyMessage: "Enter callout text or remove the component.",
		TemplateFile: "templates/components/callout.html", Template: "blog.calloutEditor", Icon: "blog.calloutIcon", Script: "markdown-component-editor.js",
		Parse:    func(source string) (Content, error) { return parseCallout(source) },
		Renderer: calloutRenderer{},
	}
}

func parseCallout(source string) (*Callout, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var callout *Callout
	if err := writing.DecodeJSON(source, &callout); err != nil || callout == nil || !utf8.ValidString(source) {
		return nil, writing.Error("Unable to read the callout. Check its source before saving.")
	}
	callout.Title = strings.TrimSpace(callout.Title)
	if utf8.RuneCountInString(callout.Title) > 240 {
		return nil, writing.Error("Use a callout heading of at most 240 characters.")
	}
	if strings.TrimSpace(callout.Body) == "" || utf8.RuneCountInString(callout.Body) > 20000 {
		return nil, writing.Error("Enter callout text of at most 20,000 characters.")
	}
	switch callout.Style {
	case "", "slate", "caution", "success":
		return callout, nil
	default:
		return nil, writing.Error("Choose an available callout style.")
	}
}

func (c *Callout) Empty() bool { return c == nil }

func (c *Callout) EditorSource() string { return writing.JSON(c) }

func (c *Callout) SearchText() string { return "\n" + c.Title + "\n" + c.Body }

func (c *Callout) Media() []Media { return nil }

func (c *Callout) Node() ast.Node { return &calloutNode{Callout: *c} }

type calloutNode struct {
	ast.BaseBlock
	Callout Callout
}

var calloutKind = ast.NewNodeKind("Callout")

func (*calloutNode) Kind() ast.NodeKind { return calloutKind }

func (n *calloutNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type calloutRenderer struct{}

func (calloutRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(calloutKind, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		callout := node.(*calloutNode).Callout
		w.WriteString(`<div class="post-callout" role="note"`)
		if callout.Style != "" {
			fmt.Fprintf(w, ` data-callout-style="%s"`, html.EscapeString(callout.Style))
		}
		w.WriteString(`>`)
		if callout.Title != "" {
			fmt.Fprintf(w, `<p class="post-callout-heading"><strong>%s</strong></p>`, html.EscapeString(callout.Title))
		}
		if err := writeComponentMarkdown([]byte(callout.Body), w); err != nil {
			return ast.WalkStop, err
		}
		w.WriteString(`</div>`)
		return ast.WalkSkipChildren, nil
	})
}
