// Package components parses, validates and renders Markdown and blog components.
//
// [Split] separates stored Markdown into an editable body and a [Document].
// [Join] combines the body with submitted [Form] fields. Check the size of
// the combined source against [MaxMarkdownBytes] before saving or previewing.
// Pass the stored source directly to [Render].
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

// Definition describes how the blog edits, stores and renders a component kind.
// Parse reads editor input. Decode, when provided, reads the stored payload instead.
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

// Content supplies the different representations of a component's payload.
type Content interface {
	// Empty reports whether the component has no content to save.
	Empty() bool
	// EditorSource returns the value for the component's form field.
	EditorSource() string
	// SearchText supplies the component text used by blog search.
	SearchText() string
	// Media includes all referenced uploads, even those hidden from readers.
	Media() []Media
	// Node builds the Goldmark node consumed by the component's renderer.
	Node() ast.Node
}

// Media identifies an upload referenced by a component.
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

// ForFeed returns a copy that uses each component's feed renderer when available.
func (catalog Catalog) ForFeed() Catalog {
	feed := slices.Clone(catalog.definitions)
	for i, definition := range feed {
		if definition.FeedRenderer != nil {
			feed[i].Renderer = definition.FeedRenderer
		}
	}
	return Catalog{definitions: feed}
}

// Find looks up a component kind by its exact stored name.
func (catalog Catalog) Find(kind string) (Definition, bool) {
	for _, definition := range catalog.definitions {
		if definition.Kind == kind {
			return definition, true
		}
	}
	return Definition{}, false
}

// Instance accepts a kind or a kind followed by a colon and a 32-digit
// lowercase hexadecimal instance ID.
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

// Component pairs a stored kind and optional instance ID with its decoded content.
type Component struct {
	ID      string
	Type    string
	payload string
	Content Content
}

// Key returns the instance ID when present, otherwise the component kind.
func (component Component) Key() string {
	if component.ID != "" {
		return component.ID
	}
	return component.Type
}

// Field returns the instance ID or the kind's editor field name.
func (catalog Catalog) Field(component Component) string {
	if component.ID != "" {
		return component.ID
	}
	definition, _ := catalog.Find(component.Type)
	return definition.Field
}

// MarshalJSON encodes the component under its definition's payload key.
// Empty components cannot be stored.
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
