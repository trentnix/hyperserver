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

// MaxRelatedLinks limits the total posts and pages in one related content block.
const MaxRelatedLinks = 12

// RelatedPagePrefix distinguishes page references from bare post IDs.
const RelatedPagePrefix = "page:"

// Related stores an ordered list of post and page references. Supply either
// Links or the older post-only Posts field.
type Related struct {
	Title string   `json:"title,omitempty"`
	Posts []string `json:"posts,omitempty"` // Existing post-only components.
	Links []string `json:"links,omitempty"` // In order. Page IDs carry the page: prefix.
}

func relatedDefinition() Definition {
	return Definition{
		Kind: "related-posts", Field: "related", Payload: "related",
		Name: "Related content", Summary: "Links to other posts and pages", EmptyMessage: "Choose a post or page or remove the related content component.",
		TemplateFile: "templates/components/related.html", Template: "blog.relatedEditor", Icon: "blog.relatedIcon", Script: "related-editor.js",
		Parse: func(source string) (Content, error) { return parseRelated(source) }, Renderer: RelatedRenderer{},
		EditorData: func(data EditorData) any {
			return PickerData{
				ID: "post-related", Name: "related", Source: data.Source, TitleLabel: "Heading",
				SearchURL: "/post/related", SignInURL: data.SignInURL, MaxPosts: MaxRelatedLinks,
				OptionalTitle: true, IncludePages: true,
			}
		},
	}
}

func parseRelated(source string) (*Related, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var value *Related
	if err := writing.DecodeJSON(source, &value); err != nil || value == nil || !utf8.ValidString(source) {
		return nil, writing.Error("Unable to read the related links. Check their source before saving.")
	}
	if value.Posts != nil && value.Links != nil {
		return nil, writing.Error("Use a single list of related links.")
	}
	refs := value.RelatedReferences()
	if len(refs) < 1 || len(refs) > MaxRelatedLinks {
		return nil, writing.Error("Choose between 1 and 12 links.")
	}
	if utf8.RuneCountInString(value.Title) > 240 {
		return nil, writing.Error("Keep the related content heading within 240 characters.")
	}
	seen := make(map[string]bool, len(refs))
	for _, id := range refs {
		if !ValidRelatedLink(id) || value.Posts != nil && !writing.ValidID(id) || seen[id] {
			return nil, writing.Error("Choose each post or page once using a valid ID.")
		}
		seen[id] = true
	}
	return value, nil
}

// ValidRelatedLink checks ID syntax only. Callers check existence and access.
func ValidRelatedLink(id string) bool {
	return writing.ValidID(strings.TrimPrefix(id, RelatedPagePrefix))
}

// RelatedContentID prefixes a nonempty page ID and leaves post IDs unchanged.
func RelatedContentID(kind, id string) string {
	if kind == "page" && id != "" {
		return RelatedPagePrefix + id
	}
	return id
}

// RelatedReferences returns the stored links in display order, falling back
// to Posts when Links is absent. The returned slice belongs to value.
func (value *Related) RelatedReferences() []string {
	if value.Links != nil {
		return value.Links
	}
	return value.Posts
}

func (value *Related) Empty() bool { return value == nil || len(value.RelatedReferences()) == 0 }

func (value *Related) EditorSource() string {
	if value == nil {
		return ""
	}
	return writing.JSON(value)
}

func (value *Related) SearchText() string { return "\n" + value.Title }

func (*Related) Media() []Media { return nil }

func (value *Related) Node() ast.Node { return &relatedNode{Related: *value} }

type relatedNode struct {
	ast.BaseBlock
	Related Related
}

var relatedKind = ast.NewNodeKind("RelatedPosts")

func (*relatedNode) Kind() ast.NodeKind { return relatedKind }

func (n *relatedNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// RelatedLink contains the title and path resolved for a reader.
type RelatedLink struct{ Title, Path string }

// RelatedRenderer displays references in author order. The caller supplies
// only links visible to the reader. Missing references are skipped.
type RelatedRenderer struct{ Links map[string]RelatedLink }

func (reader RelatedRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(relatedKind, func(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		value := node.(*relatedNode).Related
		var links strings.Builder
		for _, id := range value.RelatedReferences() {
			if link, found := reader.Links[id]; found {
				fmt.Fprintf(&links, `<li><a href="%s">%s</a></li>`, html.EscapeString(link.Path), html.EscapeString(link.Title))
			}
		}
		if links.Len() > 0 {
			title := strings.TrimSpace(value.Title)
			if title == "" {
				title = "Related content"
			}
			fmt.Fprintf(writer, `<nav class="related-posts" aria-label="%s"><h3>%s</h3><ul>%s</ul></nav>`, html.EscapeString(title), html.EscapeString(title), links.String())
		}
		return ast.WalkSkipChildren, nil
	})
}

// RelatedReferences extracts distinct references from stored Markdown.
// It returns no references if the component block cannot be decoded.
func RelatedReferences(source string) []string {
	_, components, _ := Split(source)
	return DocumentReferences(components)
}

// RelatedReferencesProvider lets a component declare links to other posts and pages.
type RelatedReferencesProvider interface{ RelatedReferences() []string }

// DocumentReferences returns distinct content IDs in order of first appearance.
func DocumentReferences(components Document) []string {
	var ids []string
	seen := make(map[string]bool)
	for _, component := range components.Components {
		if references, ok := component.Content.(RelatedReferencesProvider); ok {
			for _, id := range references.RelatedReferences() {
				if !seen[id] {
					ids = append(ids, id)
					seen[id] = true
				}
			}
		}
	}
	return ids
}
