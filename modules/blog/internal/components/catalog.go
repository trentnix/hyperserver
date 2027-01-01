// Package components parses, validates and renders Markdown and embedded blog components.
package components

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
)

// The blog owns its component catalog. Definitions are immutable application
// metadata, not a process-wide plugin registry or a framework extension point.
type Definition struct {
	Kind, Field, Payload                 string
	Name, Summary, EmptyMessage          string
	TemplateFile, Template, Icon, Script string
	Parse                                func(string) (Content, error)
	Decode                               func(string) (Content, error)
	AliasFor                             string // Original stored kinds share the canonical component choice.
	Renderer                             renderer.NodeRenderer
	FeedRenderer                         renderer.NodeRenderer
	TransformDocument                    parser.ASTTransformer
	EditorData                           func(EditorData) any
}

type Content interface {
	Empty() bool
	EditorSource() string
	SearchText() string
	Media() []Media
	Node() ast.Node
}

type Media struct {
	ID string
	// Bytes is present when saving must verify the recorded file size.
	Bytes *int64
}

// Catalog holds immutable component definitions shared by all renderers.
type Catalog struct {
	definitions []Definition
}

var defaultCatalog = Catalog{definitions: []Definition{
	albumDefinition(),
	downloadsDefinition(),
	pdfDefinition(),
	linkDefinition(),
	actionLinkDefinition(),
	videoDefinition(),
	embedDefinition(),
	audioDefinition(),
	eventDefinition(),
	socialPostDefinition(),
	legacySocialPostDefinition(xProvider()),
	legacySocialPostDefinition(blueskyProvider()),
	legacySocialPostDefinition(threadsProvider()),
	legacySocialPostDefinition(facebookProvider()),
	comparisonDefinition(),
	detailsDefinition(),
	calloutDefinition(),
	tableOfContentsDefinition(),
	relatedDefinition(),
	timelineDefinition(),
}}

// Default returns the built-in definitions in editor order.
func Default() Catalog { return defaultCatalog }

// Definitions returns a copy for template preparation.
func (catalog Catalog) Definitions() []Definition { return slices.Clone(catalog.definitions) }

func (catalog Catalog) ForFeed() Catalog {
	feed := slices.Clone(catalog.definitions)
	for i, definition := range feed {
		if definition.FeedRenderer != nil {
			feed[i].Renderer = definition.FeedRenderer
		}
	}
	return Catalog{definitions: feed}
}

func (catalog Catalog) Find(kind string) (Definition, bool) {
	for _, definition := range catalog.definitions {
		if definition.Kind == kind {
			return definition, true
		}
	}
	return Definition{}, false
}

func (catalog Catalog) Instance(id string) (Definition, bool) {
	kind, suffix, extra := strings.Cut(id, ":")
	if extra {
		if len(suffix) != 32 || suffix != strings.ToLower(suffix) {
			return Definition{}, false
		}
		if _, err := hex.DecodeString(suffix); err != nil {
			return Definition{}, false
		}
	}
	return catalog.Find(kind)
}

// A decoded component keeps its typed content. Only its definition knows the
// envelope key, so another component never expands a shared tagged union.
type Component struct {
	ID      string
	Type    string
	payload string
	Content Content
}

func (component Component) Key() string {
	if component.ID != "" {
		return component.ID
	}
	return component.Type
}

func (catalog Catalog) Field(component Component) string {
	if component.ID != "" {
		return component.ID
	}
	definition, _ := catalog.Find(component.Type)
	return definition.Field
}

func (component Component) MarshalJSON() ([]byte, error) {
	if component.payload == "" || component.Content == nil || component.Content.Empty() {
		return nil, fmt.Errorf("cannot encode an empty component")
	}
	fields := map[string]any{"type": component.Type, component.payload: component.Content}
	if component.ID != "" {
		fields["id"] = component.ID
	}
	return json.Marshal(fields)
}

func (definition Definition) decode(source string) (Content, error) {
	if definition.Decode != nil {
		return definition.Decode(source)
	}
	return definition.Parse(source)
}
