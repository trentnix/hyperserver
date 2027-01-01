package content

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
)

// View binds prepared templates and a named partial to application rendering settings.
// Share it between requests. Each call to Content creates request-owned response data.
// Construct views during initialization with PrepareView or Templates.View.
// The zero value cannot render.
type View struct {
	templates Templates
	partial   string
}

// PrepareView prepares page and HTMX templates and checks that partial exists in both.
// Configure cm first and return any error to startup. A nil cm uses only the supplied
// files and default Content settings. Layouts must render the selected PartialName.
func PrepareView(cm *Manager, partial string, contents ...TemplatePath) (*View, error) {
	templates, err := PrepareTemplates(cm, contents...)
	if err != nil {
		return nil, err
	}
	return templates.View(partial)
}

// View selects a named partial without parsing or reading files again. Use it to
// serve several partials from one template set. Views share the manager supplied
// to PrepareTemplates. Its callbacks must not change while serving.
func (t *Templates) View(partial string) (*View, error) {
	if t == nil || t.page == nil || t.fragment == nil {
		return nil, fmt.Errorf("view requires prepared templates")
	}
	if partial == "" {
		return nil, fmt.Errorf("view requires a partial template name")
	}
	for _, variant := range []struct {
		name   string
		parsed *parsedTemplates
	}{
		{"page", t.page},
		{"fragment", t.fragment},
	} {
		if variant.parsed.template.Lookup(partial) == nil {
			return nil, fmt.Errorf("%s partial template not found: %s", variant.name, partial)
		}
	}
	return &View{templates: *t, partial: partial}, nil
}

// Views selects several named partials from one template set. If any partial
// is missing from either response variant, it returns no views.
func (t *Templates) Views(names ...string) (map[string]*View, error) {
	views := make(map[string]*View, len(names))
	for _, name := range names {
		view, err := t.View(name)
		if err != nil {
			return nil, err
		}
		views[name] = view
	}
	return views, nil
}

// Content creates a response using the view's templates and the supplied data.
// Set response-specific fields as needed, then call Content.Render or pass it to
// form handling. Data is not copied. Callers must not share mutable request data.
func (v *View) Content(r *http.Request, data any) *Content {
	return v.content(r, data, true)
}

func (v *View) content(r *http.Request, data any, layoutData bool) *Content {
	var c *Content
	if v.templates.manager == nil {
		c = NewContent(r)
	} else {
		c = newManagedContent(r, v.templates.manager, layoutData)
	}
	c.Templates, c.PartialName, c.Data = &v.templates, v.partial, data
	return c
}

// RenderPartial renders only the view's named partial with request-local data.
// It preserves application overrides without rendering a layout, loading
// notifications, or writing an HTTP response. Errors return no partial output.
func (v *View) RenderPartial(r *http.Request, data any) (template.HTML, error) {
	return v.renderPartial(r, data, true)
}

// RenderFragment renders a named partial that does not use LayoutData.
// It keeps request headers and application template overrides, but skips BuildLayoutData.
func (v *View) RenderFragment(r *http.Request, data any) (template.HTML, error) {
	return v.renderPartial(r, data, false)
}

func (v *View) renderPartial(r *http.Request, data any, layoutData bool) (template.HTML, error) {
	if v == nil || v.templates.page == nil || v.templates.fragment == nil {
		return "", fmt.Errorf("view requires prepared templates")
	}
	c := v.content(r, data, layoutData)
	parsed := v.templates.page
	if c.IsFragment() {
		parsed = v.templates.fragment
	}
	var body bytes.Buffer
	if err := parsed.template.ExecuteTemplate(&body, v.partial, c); err != nil {
		return "", fmt.Errorf("render partial %s: %w", v.partial, err)
	}
	// Only escaped html/template output crosses this trust boundary.
	return template.HTML(body.String()), nil
}
