package components

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

const (
	// EmbedFramePath is the local route for the frame wrapper used by approved embeds.
	EmbedFramePath      = "/embed/frame"
	maxEmbedURLBytes    = 2048
	maxEmbedDescription = 2000
)

// Match DNS hostnames before using an origin as a CSP source expression.
var embedHostname = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func embedURL(raw string) (*url.URL, error) {
	tooLong := writing.Error("Use an embed URL of at most 2,048 bytes after escaping.")
	if len(raw) > maxEmbedURLBytes {
		return nil, tooLong
	}
	u, err := writing.LinkURL(raw)
	if err != nil || u.Scheme != "https" {
		return nil, writing.Error("Enter an HTTPS embed URL on the standard port.")
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 || !embedHostname.MatchString(host) {
		return nil, writing.Error("Enter an HTTPS embed URL with a valid DNS hostname.")
	}
	u.Host = host
	if len(u.String()) > maxEmbedURLBytes {
		return nil, tooLong
	}
	return u, nil
}

// EmbedOrigins is the set of normalized hostnames allowed to load in HTTPS frames.
type EmbedOrigins map[string]struct{}

// ParseEmbedOrigins accepts HTTPS origins on the standard port with no path
// beyond the root, query or fragment.
func ParseEmbedOrigins(values []string) (EmbedOrigins, error) {
	origins := make(EmbedOrigins, len(values))
	for _, value := range values {
		raw := strings.TrimSpace(value)
		u, err := embedURL(raw)
		if err != nil || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
			return nil, fmt.Errorf("blog.embedOrigins entry %q must be an HTTPS origin without a path, query, or fragment", value)
		}
		origins[u.Host] = struct{}{}
	}
	return origins, nil
}

// Embed stores an HTTPS destination, title and optional Markdown description.
type Embed struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

func embedDefinition() Definition {
	return Definition{
		Kind: "embed", Field: "embed", Payload: "embed",
		Name: "Embed", Summary: "An interactive page or widget", EmptyMessage: "Enter an embed URL and title or remove the embed.",
		TemplateFile: "templates/components/embed.html", Template: "blog.embedEditor", Icon: "blog.embedIcon", Script: "embed-editor.js",
		Parse:    func(source string) (Content, error) { return parseEmbed(source) },
		Renderer: EmbedRenderer{},
	}
}

func parseEmbed(source string) (*Embed, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var embed *Embed
	if err := writing.DecodeJSON(source, &embed); err != nil || embed == nil || !utf8.ValidString(source) {
		return nil, writing.Error("Unable to read the embed. Check its source before saving.")
	}
	if _, err := embed.Validate(); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(embed.Description) > maxEmbedDescription {
		return nil, writing.At(writing.Error("Use an embed description of at most 2,000 characters."), "embed.description")
	}
	if strings.TrimSpace(embed.Description) == "" {
		embed.Description = ""
	}
	return embed, nil
}

// Validate checks and normalizes the URL and title in place. The caller
// must check the returned host against [EmbedOrigins] before framing it.
func (e *Embed) Validate() (*url.URL, error) {
	u, err := embedURL(strings.TrimSpace(e.URL))
	if err != nil {
		return nil, writing.At(err, "embed.url")
	}
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || utf8.RuneCountInString(e.Title) > 240 {
		return nil, writing.At(writing.Error("Enter an embed title of at most 240 characters."), "embed.title")
	}
	e.URL = u.String()
	return u, nil
}

// FrameURL builds the local wrapper URL for a validated embed.
func (e Embed) FrameURL() string {
	return EmbedFramePath + "?" + url.Values{"title": {e.Title}, "url": {e.URL}}.Encode()
}

func (e *Embed) Empty() bool { return e == nil }

func (e *Embed) EditorSource() string { return writing.JSON(e) }

func (e *Embed) SearchText() string { return "\n" + e.Title + "\n" + e.Description }

func (e *Embed) Media() []Media { return nil }

func (e *Embed) Node() ast.Node { return &embedNode{Embed: *e} }

type embedNode struct {
	ast.BaseBlock
	Embed Embed
}

var embedKind = ast.NewNodeKind("Embed")

func (*embedNode) Kind() ast.NodeKind { return embedKind }

func (n *embedNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// EmbedRenderer adds an interactive frame only for hosts listed in Origins.
type EmbedRenderer struct{ Origins EmbedOrigins }

func (reader EmbedRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(embedKind, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		e := node.(*embedNode).Embed
		u, _ := url.Parse(e.URL) // The component parser validated and normalized the URL.
		title := html.EscapeString(e.Title)
		w.WriteString(`<section class="web-embed" aria-label="Embed">`)
		if e.Description != "" {
			w.WriteString(`<div class="web-embed-description">`)
			// Plain Goldmark omits raw HTML and does not render nested components.
			if err := writeComponentMarkdown([]byte(e.Description), w); err != nil {
				return ast.WalkStop, err
			}
			w.WriteString(`</div>`)
		}
		if _, allowed := reader.Origins[u.Host]; allowed {
			fmt.Fprintf(w, `<div class="web-embed-frame" data-reader-only><iframe src="%s" title="%s" loading="lazy" referrerpolicy="no-referrer"></iframe></div>`, html.EscapeString(e.FrameURL()), title)
		}
		fmt.Fprintf(w, `<p><a href="%s" target="_blank" rel="noopener noreferrer" hx-boost="false">Open %s</a></p></section>`, html.EscapeString(e.URL), title)
		return ast.WalkSkipChildren, nil
	})
}
