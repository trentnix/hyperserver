package components

import (
	"bytes"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

// Input maps editor field names and component instance IDs to submitted values.
type Input map[string]string

// Form extracts known component fields and the optional componentOrder
// from submitted values. It preserves explicitly empty fields.
func Form(values url.Values) Input { return defaultCatalog.form(values) }

func (catalog Catalog) form(values url.Values) Input {
	input := make(Input)
	for _, definition := range catalog.definitions {
		if values.Has(definition.Field) {
			input[definition.Field] = values.Get(definition.Field)
		}
	}
	if values.Has("componentOrder") {
		input["componentOrder"] = values.Get("componentOrder")
	}
	for field := range values {
		if strings.Contains(field, ":") {
			if _, ok := catalog.Instance(field); ok {
				input[field] = values.Get(field)
			}
		}
	}
	return input
}

// EditorForm holds the editable Markdown body and the component fields for a post or page.
type EditorForm struct {
	BodyMarkdown     string
	RequireBody      bool
	HasComponents    bool
	NoLibrary        bool
	FileStorageLimit string
	SignInURL        string
	Fields           Input
	AudioFilenames   map[string]string
}

// NewEditorForm populates editor fields from stored source. Submitted input
// takes precedence so a failed save preserves the author's changes.
func NewEditorForm(source string, input Input) EditorForm {
	body, components, _ := Split(source)
	fields := make(Input, len(defaultCatalog.definitions)+1)
	for _, definition := range defaultCatalog.definitions {
		fields[definition.Field] = ""
	}
	for _, component := range components.Components {
		fields[defaultCatalog.Field(component)] = component.Content.EditorSource()
	}
	fields["componentOrder"] = writing.JSON(components.Order())
	maps.Copy(fields, input)
	return EditorForm{BodyMarkdown: body, HasComponents: len(components.Components) > 0, Fields: fields}
}

// Baseline returns an independent snapshot of the body and component fields
// for comparing edits.
func (p EditorForm) Baseline() Input {
	fields := maps.Clone(p.Fields)
	fields["content"] = p.BodyMarkdown
	return fields
}

// ComponentOrderJSON returns the editor's component order as submitted or loaded.
func (p EditorForm) ComponentOrderJSON() string { return p.Fields["componentOrder"] }

// ExtraComponents returns the fields for instances with their own IDs.
func (p EditorForm) ExtraComponents() map[string]string {
	extra := make(map[string]string)
	for field, value := range p.Fields {
		if strings.Contains(field, ":") {
			extra[field] = value
		}
	}
	return extra
}

// Editor pairs a component definition with its template data.
type Editor struct {
	Definition
	Data any
}

// EditorData supplies the source and shared settings for a component editor.
type EditorData struct {
	Source, FileStorageLimit, SignInURL string
	NoLibrary                           bool
}

// ComponentChoices lists non-alias definitions alphabetically by display name.
func (EditorForm) ComponentChoices() []Definition {
	choices := make([]Definition, 0, len(defaultCatalog.definitions))
	for _, definition := range defaultCatalog.definitions {
		if definition.AliasFor == "" {
			choices = append(choices, definition)
		}
	}
	slices.SortStableFunc(choices, func(a, b Definition) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return choices
}

// EditorComponents lists base kinds in submitted order followed by the
// remaining kinds in catalog order. [EditorForm.ExtraComponents] holds instances.
func (p EditorForm) EditorComponents() []string {
	order, err := parseComponentOrder(p.ComponentOrderJSON())
	if err != nil {
		order = nil
	}
	order = slices.DeleteFunc(order, func(id string) bool { return strings.Contains(id, ":") })
	for _, definition := range defaultCatalog.definitions {
		if !slices.Contains(order, definition.Kind) {
			order = append(order, definition.Kind)
		}
	}
	return order
}

// ComponentEditors builds template data in [EditorForm.EditorComponents] order.
func (p EditorForm) ComponentEditors() []Editor {
	result := make([]Editor, 0, len(defaultCatalog.definitions))
	for _, kind := range p.EditorComponents() {
		definition, _ := defaultCatalog.Find(kind)
		fields := EditorData{
			Source:           p.Fields[definition.Field],
			FileStorageLimit: p.FileStorageLimit,
			NoLibrary:        p.NoLibrary,
			SignInURL:        p.SignInURL,
		}
		var data any = fields
		if definition.EditorData != nil {
			data = definition.EditorData(fields)
		}
		result = append(result, Editor{Definition: definition, Data: data})
	}
	return result
}

// EditorScript builds the handler for the catalog's JavaScript entry point.
// Call it once when binding routes.
func (catalog Catalog) EditorScript() http.Handler {
	var script strings.Builder
	seen := make(map[string]bool)
	for _, definition := range catalog.definitions {
		if !seen[definition.Script] {
			script.WriteString("import " + strconv.Quote("./"+definition.Script) + ";\n")
			seen[definition.Script] = true
		}
	}
	data := []byte(script.String())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "component-editors.js", time.Time{}, bytes.NewReader(data))
	})
}

// PickerData configures the ordered picker shared by series and related content.
type PickerData struct {
	ID, Name, Source, TitleLabel, SearchURL, SignInURL string
	MaxPosts                                           int
	OptionalTitle, IncludePages                        bool
}
