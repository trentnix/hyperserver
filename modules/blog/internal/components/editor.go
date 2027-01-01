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

// Submitted component fields are discovered from the same catalog as rendering.
type Input map[string]string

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

func (p EditorForm) Baseline() Input {
	fields := maps.Clone(p.Fields)
	fields["content"] = p.BodyMarkdown
	return fields
}

func (p EditorForm) ComponentOrderJSON() string { return p.Fields["componentOrder"] }

func (p EditorForm) ExtraComponents() map[string]string {
	extra := make(map[string]string)
	for field, value := range p.Fields {
		if strings.Contains(field, ":") {
			extra[field] = value
		}
	}
	return extra
}

type Editor struct {
	Definition
	Data any
}

type EditorData struct {
	Source, FileStorageLimit, SignInURL string
	NoLibrary                           bool
}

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

// Ordinary module imports finish before editor initialization. Generate the entry
// point from the catalog once when routes bind, without a second registration list.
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
