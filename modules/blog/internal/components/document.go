package components

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

const unsupportedComponents = writing.Error("An unsupported component is preserved in the Markdown. Update or remove it before saving.")

// Document holds the components stored with a writing revision. Version 2
// records display order, version 3 adds placement markers and version 4
// supports instance IDs.
type Document struct {
	Version    int         `json:"version"`
	Components []Component `json:"components"`
}

// Order returns component keys in stored order.
func (p Document) Order() []string {
	order := make([]string, 0, len(p.Components))
	for _, component := range p.Components {
		order = append(order, component.Key())
	}
	return order
}

func finalComponentsBlock(document ast.Node, source []byte) *ast.FencedCodeBlock {
	block, ok := document.LastChild().(*ast.FencedCodeBlock)
	if !ok || string(block.Language(source)) != "post-components" {
		return nil
	}
	return block
}

func (catalog Catalog) parse(source string) (Document, error) {
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal([]byte(source), &header); err != nil || !utf8.ValidString(source) {
		return Document{}, unsupportedComponents
	}
	var raw []json.RawMessage
	switch header.Version {
	case 1:
		var legacy struct {
			Version   int          `json:"version"`
			Album     []AlbumPhoto `json:"album,omitempty"`
			Downloads []Download   `json:"downloads,omitempty"`
		}
		if err := writing.DecodeJSON(source, &legacy); err != nil {
			return Document{}, unsupportedComponents
		}
		for _, entry := range []struct {
			kind, payload string
			value         any
			present       bool
		}{
			{"photo-album", "photos", legacy.Album, len(legacy.Album) > 0},
			{"file-downloads", "files", legacy.Downloads, len(legacy.Downloads) > 0},
		} {
			if entry.present {
				data, _ := json.Marshal(map[string]any{"type": entry.kind, entry.payload: entry.value})
				raw = append(raw, data)
			}
		}
	case 2, 3, 4:
		var envelope struct {
			Version    int               `json:"version"`
			Components []json.RawMessage `json:"components"`
		}
		if err := writing.DecodeJSON(source, &envelope); err != nil {
			return Document{}, unsupportedComponents
		}
		raw = envelope.Components
	default:
		return Document{}, unsupportedComponents
	}
	result := Document{Version: max(2, header.Version)}
	seen := make(map[string]bool)
	for _, entry := range raw {
		var fields map[string]json.RawMessage
		if err := writing.DecodeJSON(string(entry), &fields); err != nil {
			return result, unsupportedComponents
		}
		var kind string
		if err := json.Unmarshal(fields["type"], &kind); err != nil {
			return result, unsupportedComponents
		}
		definition, ok := catalog.Find(kind)
		component := Component{Type: kind, payload: definition.Payload}
		if header.Version == 4 && fields["id"] != nil {
			if err := json.Unmarshal(fields["id"], &component.ID); err != nil || !strings.HasPrefix(component.ID, kind+":") {
				return result, unsupportedComponents
			}
			if _, ok := catalog.Instance(component.ID); !ok {
				return result, unsupportedComponents
			}
			delete(fields, "id")
		}
		if !ok || seen[component.Key()] || len(fields) != 2 || fields[definition.Payload] == nil {
			return result, unsupportedComponents
		}
		content, err := definition.decode(string(fields[definition.Payload]))
		if err != nil {
			var invalid writing.Error
			if !errors.As(err, &invalid) {
				return result, unsupportedComponents
			}
			return result, err
		}
		if content == nil || content.Empty() {
			return result, unsupportedComponents
		}
		seen[component.Key()] = true
		component.Content = content
		result.Components = append(result.Components, component)
	}
	return result, nil
}

func parseComponentOrder(source string) ([]string, error) { return defaultCatalog.order(source) }

func (catalog Catalog) order(source string) ([]string, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var order []string
	if err := writing.DecodeJSON(source, &order); err != nil {
		return nil, writing.Error("Unable to read the component order. Reload the editor and try again.")
	}
	seen := make(map[string]bool)
	for _, kind := range order {
		if _, ok := catalog.Instance(kind); !ok || seen[kind] {
			return nil, writing.Error("Choose each component only once.")
		}
		seen[kind] = true
	}
	return order, nil
}

// Split uses the default catalog to separate an editable body and its
// trailing component data. On error it returns the original source intact.
func Split(source string) (string, Document, error) {
	return defaultCatalog.Split(source)
}

// Split decodes the final top-level component or photo album block using
// the catalog. Earlier and nested blocks remain part of the body.
func (catalog Catalog) Split(source string) (string, Document, error) {
	if !strings.Contains(source, "post-components") && !strings.Contains(source, "photo-album") {
		return source, Document{Version: 2}, nil
	}
	data := []byte(source)
	document := goldmark.New().Parser().Parse(text.NewReader(data))
	if block := finalComponentsBlock(document, data); block != nil {
		components, err := catalog.parse(string(block.Lines().Value(data)))
		if err != nil {
			return source, Document{}, err
		}
		start := strings.LastIndex(source[:block.Info.Segment.Start], "\n") + 1
		return strings.TrimRight(source[:start], "\r\n"), components, nil
	}
	body, album := splitPostAlbum(source)
	if _, supported := catalog.Find("photo-album"); !supported && body != source {
		return source, Document{}, unsupportedComponents
	}
	photos, err := ParseAlbum(album)
	if err != nil {
		return source, Document{}, err
	}
	result := Document{Version: 2}
	if len(photos) > 0 {
		result.Components = append(result.Components, Component{Type: "photo-album", payload: "photos", Content: Album(photos)})
	}
	return body, result, nil
}

// Join validates component fields and placement markers, then appends the
// encoded components to body. It returns the original body on error.
// The caller enforces [MaxMarkdownBytes] on the result.
func Join(body string, input Input) (string, error) {
	return defaultCatalog.join(body, input)
}

func (catalog Catalog) join(body string, input Input) (string, error) {
	// Unsupported stored content must remain visible and recoverable.
	if _, _, err := catalog.Split(body); err != nil {
		return body, writing.At(err, "content")
	}
	selected := make(map[string]Component)
	order, err := catalog.order(input["componentOrder"])
	if err != nil {
		return body, writing.At(err, "componentOrder")
	}
	// An explicit order also records added components that have no content yet.
	for _, id := range order {
		component, err := catalog.RequiredComponent(id, input)
		if err != nil {
			return body, err
		}
		selected[id] = component
	}
	for field, value := range input {
		if strings.Contains(field, ":") && strings.TrimSpace(value) != "" && selected[field].ID == "" {
			return body, writing.At(writing.Error("The component is missing from the order. Reload the editor and try again."), "componentOrder")
		}
	}
	for _, definition := range catalog.definitions {
		if _, ok := selected[definition.Kind]; ok {
			continue
		}
		component, err := catalog.submittedComponent(definition.Kind, input)
		if err != nil {
			return body, err
		}
		if component.Content != nil && !component.Content.Empty() {
			selected[definition.Kind] = component
			order = append(order, definition.Kind)
		}
	}
	placed, err := validateComponentPlacements(body, selected)
	if err != nil {
		return body, err
	}
	if len(selected) == 0 {
		return body, nil
	}
	if !placed && len(selected) == 1 {
		if _, ok := selected["photo-album"]; ok {
			return JoinPostAlbum(body, input["album"])
		}
	}
	components := Document{Version: 2}
	if placed {
		components.Version = 3
	}
	for _, id := range order {
		component := selected[id]
		if component.ID != "" {
			components.Version = 4
		}
		components.Components = append(components.Components, component)
	}
	data, err := json.Marshal(components)
	if err != nil {
		return body, err
	}
	combined := strings.TrimRight(body, "\r\n") + "\n\n```post-components\n" + string(data) + "\n```\n"
	_, decoded, err := catalog.Split(combined)
	if err != nil || !slices.Equal(decoded.Order(), components.Order()) {
		return body, writing.At(writing.Error("Close any unfinished code or HTML blocks before adding components."), "content")
	}
	return combined, nil
}

// RequiredComponent parses the submitted field for a known kind or instance
// and reports a field error if its content is empty.
func (catalog Catalog) RequiredComponent(id string, input Input) (Component, error) {
	component, err := catalog.submittedComponent(id, input)
	if err == nil && (component.Content == nil || component.Content.Empty()) {
		definition, _ := catalog.Instance(id)
		err = writing.At(writing.Error(definition.EmptyMessage), catalog.Field(component))
	}
	return component, err
}

func (catalog Catalog) submittedComponent(id string, input Input) (Component, error) {
	definition, _ := catalog.Instance(id)
	component := Component{Type: definition.Kind, payload: definition.Payload}
	field := definition.Field
	if id != definition.Kind {
		component.ID = id
		field = id
	}
	value, err := definition.Parse(input[field])
	if err != nil {
		fields := writing.Fields(err)
		if len(fields) == 0 {
			return component, writing.At(err, field)
		}
		if component.ID != "" {
			return component, writing.At(err, field)
		}
	}
	component.Content = value
	return component, err
}

// SearchText includes human component text without leaking the envelope's
// JSON keys, immutable IDs, or byte counts into body search results.
func SearchText(source string) string { return defaultCatalog.searchText(source) }

func (catalog Catalog) searchText(source string) string {
	body, components, err := catalog.Split(source)
	if err != nil || body == source {
		return source
	}
	var text strings.Builder
	if components.Version >= 3 {
		data := []byte(body)
		document := parsePlacementMarkdown(data)
		start := 0
		for node := document.FirstChild(); node != nil; node = node.NextSibling() {
			if componentMarker(node, data) != "" {
				line := node.Lines().At(0)
				text.WriteString(body[start:line.Start])
				start = line.Stop
			}
		}
		text.WriteString(body[start:])
	} else {
		text.WriteString(body)
	}
	for _, component := range components.Components {
		text.WriteString(component.Content.SearchText())
	}
	return text.String()
}

type componentsTransformer struct{ catalog Catalog }

func componentNode(component Component) ast.Node {
	node := component.Content.Node()
	if album, ok := node.(*albumNode); ok {
		album.ID = component.Key()
	}
	return node
}

func (transformer componentsTransformer) Transform(document *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	block := finalComponentsBlock(document, source)
	if block == nil {
		return
	}
	components, err := transformer.catalog.parse(string(block.Lines().Value(source)))
	if err != nil {
		return
	}
	pending := make(map[string]Component, len(components.Components))
	for _, component := range components.Components {
		pending[component.Key()] = component
	}
	if components.Version >= 3 {
		for node := document.FirstChild(); node != nil && node != block; {
			next := node.NextSibling()
			id := componentMarker(node, source)
			if component, ok := pending[id]; ok {
				document.ReplaceChild(document, node, componentNode(component))
				delete(pending, id)
			}
			node = next
		}
	}
	for _, component := range components.Components {
		if _, ok := pending[component.Key()]; ok {
			document.InsertBefore(document, block, componentNode(component))
		}
	}
	document.RemoveChild(document, block)
}
