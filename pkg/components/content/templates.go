package content

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"path"

	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
)

// Templates contains immutable page and HTMX template sets. Share it between
// requests, but give each request its own Content and data. Use PrepareTemplates
// to construct it. The zero value cannot render.
type Templates struct {
	manager  *Manager
	page     *parsedTemplates
	fragment *parsedTemplates
}

type parsedTemplates struct {
	template *template.Template
	root     string
}

// PrepareTemplates builds separate page and HTMX template sets at startup.
// Each set parses the manager's layouts, its content, the supplied files and
// its components, in that order. A nil manager uses only the supplied files.
//
// The first file's base name selects the root template. If a layout is
// registered, replacing its root body returns an error matching [ErrParsingTemplates].
// Later files may still override other named definitions. Use [Templates.WithLayouts]
// to select alternative roots without parsing again.
//
// Configure cm before preparation. The sets retain it for view callbacks and
// can be shared across requests. To reload files, prepare a new set and
// replace the old one after draining requests.
func PrepareTemplates(cm *Manager, contents ...TemplatePath) (*Templates, error) {
	prepare := func(kind string) (*parsedTemplates, error) {
		var files []TemplatePath
		if cm != nil {
			files = append(files, cm.Layouts[kind]...)
			files = append(files, cm.Contents[kind]...)
		}
		files = append(files, contents...)
		if cm != nil {
			files = append(files, cm.Components[kind]...)
		}
		return parseTemplates(files, cm != nil && len(cm.Layouts[kind]) > 0)
	}
	page, err := prepare(PageType)
	if err != nil {
		return nil, fmt.Errorf("prepare page templates: %w", err)
	}
	fragment, err := prepare(HTMXType)
	if err != nil {
		return nil, fmt.Errorf("prepare fragment templates: %w", err)
	}
	return &Templates{manager: cm, page: page, fragment: fragment}, nil
}

// WithLayouts selects page and HTMX root templates from an already prepared set.
// Empty names keep the current roots. The returned set shares immutable templates
// without changing the original or reading files. Prepare layout alternatives
// during initialization, then choose a set for each request. This does not restrict
// which named components a layout can render.
func (t *Templates) WithLayouts(page, fragment string) (*Templates, error) {
	if t == nil || t.page == nil || t.fragment == nil {
		return nil, fmt.Errorf("layout selection requires prepared templates")
	}
	selectLayout := func(kind, name string, source *parsedTemplates) (*parsedTemplates, error) {
		if name == "" {
			return source, nil
		}
		if source.template.Lookup(name) == nil {
			return nil, fmt.Errorf("%s layout template not found: %s", kind, name)
		}
		return &parsedTemplates{template: source.template, root: name}, nil
	}
	selectedPage, err := selectLayout("page", page, t.page)
	if err != nil {
		return nil, err
	}
	selectedFragment, err := selectLayout("fragment", fragment, t.fragment)
	if err != nil {
		return nil, err
	}
	return &Templates{manager: t.manager, page: selectedPage, fragment: selectedFragment}, nil
}

func parseTemplates(files []TemplatePath, hasLayout bool) (*parsedTemplates, error) {
	if len(files) == 0 {
		return nil, hs_errors.WithCause(ErrNoTemplates, fmt.Errorf("No templates have been set"))
	}
	root := path.Base(files[0].Path)
	var tmpl *template.Template
	funcs := template.FuncMap{
		"renderPartial": func(name string, data any) (template.HTML, error) {
			if name == "" {
				return "", fmt.Errorf("partial template name was not specified")
			}
			if tmpl.Lookup(name) == nil {
				return "", fmt.Errorf("partial template not found: %s", name)
			}
			var out bytes.Buffer
			if err := tmpl.ExecuteTemplate(&out, name, data); err != nil {
				return "", err
			}
			// Only html/template output crosses this trust boundary. Its input was escaped.
			return template.HTML(out.String()), nil
		},
	}

	tmpl = template.New(root).Funcs(funcs)
	for _, file := range files {
		if file.FS == nil || !fs.ValidPath(file.Path) {
			return nil, hs_errors.WithCause(ErrParsingTemplates, fmt.Errorf("template requires a filesystem and a valid path: %q", file.Path))
		}
		data, err := fs.ReadFile(file.FS, file.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.Path, hs_errors.WithCause(ErrParsingTemplates, err))
		}
		layout := tmpl.Tree
		target := tmpl
		if name := path.Base(file.Path); name != root {
			target = tmpl.New(name)
		}
		if _, err := target.Parse(string(data)); err != nil {
			return nil, fmt.Errorf("%s: %w", file.Path, hs_errors.WithCause(ErrParsingTemplates, err))
		}
		// Parse preserves the root tree when a file only adds named definitions.
		if hasLayout && layout != nil && tmpl.Tree != layout {
			return nil, fmt.Errorf("%w: %q replaces the layout from %q", ErrParsingTemplates, file.Path, files[0].Path)
		}
	}
	return &parsedTemplates{template: tmpl, root: root}, nil
}
