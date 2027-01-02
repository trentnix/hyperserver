// Package content renders full pages and HTMX fragments from shared templates.
//
// Use [PrepareView] at startup for a named partial, or [PrepareTemplates] and
// [Templates.Views] for several partials. For each request, call [View.Content]
// and then [Content.Render]. History restoration and full-document HTMX requests
// use the page layout.
package content

import (
	"bytes"
	"fmt"
	"net/http"

	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/components/messages"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
)

// Content holds template inputs and HTTP response metadata for a page or fragment.
type Content struct {
	// Site is the application name shown in the layout.
	Site string

	// Title is the page title supplied to templates.
	Title string

	// PartialName is the named template fragment to render from the layout.
	PartialName string

	// Templates holds reusable page and fragment templates prepared at startup.
	Templates *Templates

	// URL is the optional content address supplied to templates.
	URL string

	// Headers supplies additional response headers. Initialize the map before
	// assigning entries. Render merges Vary and preserves an existing Cache-Control.
	Headers map[string]string

	// ResponseStatusCode defaults to HTTP 200. Use RedirectURL for redirects.
	ResponseStatusCode int

	// RedirectURL selects a local redirect instead of rendering templates.
	RedirectURL string

	// OutOfBand names templates appended to HTMX responses, in order.
	// Each template must supply its own hx-swap-oob markup.
	OutOfBand []string

	HTMX struct {
		// Request describes the HTMX headers for this request.
		Request htmx.Request

		// Response configures HTMX headers for fragment responses.
		Response *htmx.Response
	}

	// Data is the value available to templates as .Data.
	Data any

	// LayoutData holds request-specific layout inputs, separate from page Data.
	LayoutData any

	// ContentManager supplies shared response settings and callbacks.
	ContentManager *Manager

	// Messages holds messages for this response.
	Messages []messages.Message

	// Notifications includes any items supplied before [Content.Render] loads more.
	Notifications []messages.Notification
}

// NewContent creates a response with default site and title values. If r is
// non-nil, it also reads the HTMX request headers. Use [View.Content] to
// include prepared templates and the manager's settings.
func NewContent(r *http.Request) *Content {
	c := &Content{Site: DefaultAppName, Title: DefaultAppTitle, ResponseStatusCode: http.StatusOK}
	if r != nil {
		c.HTMX.Request = htmx.GetRequest(r)
	}
	return c
}

// NewManagedContent creates request-specific content with defaults from cm.
// It returns nil if cm is nil.
func NewManagedContent(r *http.Request, cm *Manager) *Content {
	if cm == nil {
		return nil
	}
	return newManagedContent(r, cm, true)
}

func newManagedContent(r *http.Request, cm *Manager, layoutData bool) *Content {
	c := NewContent(r)
	c.ContentManager = cm
	c.Site = c.ContentManager.AppName
	c.Title = c.ContentManager.AppTitle
	if layoutData && r != nil && cm.BuildLayoutData != nil {
		c.LayoutData = cm.BuildLayoutData(r)
	}

	return c
}

// IsFragment reports whether the response uses HTMX fragments.
// History restoration and full-document requests need the layout, even when HX-Request is true.
func (c *Content) IsFragment() bool {
	return c.HTMX.Request.IsFragment()
}

// render produces escaped HTML without writing an HTTP response or loading notifications.
func (c *Content) render() (*bytes.Buffer, error) {
	if c.Templates == nil {
		return nil, hs_errors.WithCause(ErrNoTemplates, fmt.Errorf("No templates have been set"))
	}
	parsed := c.Templates.page
	if c.IsFragment() {
		parsed = c.Templates.fragment
	}
	if parsed == nil {
		return nil, hs_errors.WithCause(ErrRenderingTemplates, fmt.Errorf("templates have not been prepared"))
	}

	var body bytes.Buffer
	err := parsed.template.ExecuteTemplate(&body, parsed.root, c)
	if err != nil {
		return nil, hs_errors.WithCause(ErrRenderingTemplates, err)
	}
	if c.IsFragment() {
		for _, name := range c.OutOfBand {
			if err := parsed.template.ExecuteTemplate(&body, name, c); err != nil {
				return nil, hs_errors.WithCause(ErrRenderingTemplates, err)
			}
		}
	}

	return &body, nil
}
