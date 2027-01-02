package content

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/components/messages"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/util"
)

// Render writes a page, HTMX fragment or local redirect. Call it before
// committing the response. RedirectURL takes precedence. For fragments,
// HTMX.Response controls response headers and NoContent selects HTTP 204.
// Both redirects and 204 responses skip templates and notifications.
//
// Render buffers the selected layout and any out-of-band fragments before
// writing headers. It acknowledges notifications only after rendering a
// nonempty body, before delivery. HEAD and HTMX refresh responses skip
// notification loading.
//
// Rendered responses vary on HTMX request, request-type and history headers.
// Cache-Control defaults to no-store. A policy already set on w takes precedence
// over Content.Headers.
//
// Delivery errors wrap [ErrDeliveringResponse] and may follow a partial write.
// Use [Content.HandleRenderError] to handle failures.
func (c *Content) Render(w http.ResponseWriter, r *http.Request) error {
	if c.RedirectURL != "" {
		util.RedirectToURL(w, r, c.RedirectURL)
		return nil
	}

	view := *c
	view.HTMX.Request = htmx.GetRequest(r)
	metadata := view.HTMX.Response
	status := view.ResponseStatusCode
	if status == 0 {
		status = http.StatusOK
	}
	if view.IsFragment() && metadata != nil && metadata.NoContent {
		status = http.StatusNoContent
	}
	if status < 200 || status >= 600 || status >= 300 && status < 400 {
		return fmt.Errorf("unsupported content response status %d: use RedirectURL for redirects", status)
	}
	if status == http.StatusNoContent {
		view.applyHeaders(w)
		w.WriteHeader(status)
		return nil
	}
	if status == http.StatusResetContent {
		return fmt.Errorf("content response status %d does not allow a body", status)
	}

	var acknowledge func(http.ResponseWriter) error
	refresh := view.IsFragment() && metadata != nil && metadata.Refresh
	if r.Method != http.MethodHead && !refresh && view.ContentManager != nil && view.ContentManager.LoadNotifications != nil {
		notifications, ack, err := view.ContentManager.LoadNotifications(r)
		if err != nil {
			return err
		}
		view.Notifications = append(append([]messages.Notification(nil), c.Notifications...), notifications...)
		acknowledge = ack
	}
	body, err := view.render()
	if err != nil {
		return err
	}
	if body.Len() > 0 && acknowledge != nil {
		if err := acknowledge(w); err != nil {
			return err
		}
	}

	view.applyHeaders(w)
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return nil
	}
	if _, err := body.WriteTo(w); err != nil {
		return hs_errors.WithCause(ErrDeliveringResponse, err)
	}
	return nil
}

// HandleRenderError logs delivery failures without writing another response.
// Other Render failures use the configured error handler with HTTP 500, or plain
// text when no handler is configured. Call only for an error returned by Render.
func (c *Content) HandleRenderError(w http.ResponseWriter, r *http.Request, message string, err error) {
	if errors.Is(err, ErrDeliveringResponse) {
		logger.LogRequestError(r, err)
		return
	}

	handleError := util.HTTPError
	if c.ContentManager != nil && c.ContentManager.HandleError != nil {
		handleError = c.ContentManager.HandleError
	}
	if message == "" {
		message = http.StatusText(http.StatusInternalServerError)
	}
	handleError(w, r, message, err, http.StatusInternalServerError)
}

// applyHeaders runs only after rendering succeeds, or for a bodyless response.
func (c *Content) applyHeaders(w http.ResponseWriter) {
	for k, v := range c.Headers {
		switch {
		case strings.EqualFold(k, "Vary"):
			util.AddVary(w.Header(), v)
		case strings.EqualFold(k, "Cache-Control"):
			if w.Header().Get("Cache-Control") == "" {
				w.Header().Set(k, v)
			}
		default:
			w.Header().Set(k, v)
		}
	}
	util.AddVary(w.Header(), htmx.HeaderRequest, htmx.HeaderHistoryRestoreRequest, htmx.HeaderRequestType)
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	if c.IsFragment() && c.HTMX.Response != nil {
		metadata := *c.HTMX.Response
		metadata.NoContent = false // The dispatcher owns the status and body.
		metadata.Apply(w)
	}
}
