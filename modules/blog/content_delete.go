package blog

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/components/messages"
	"github.com/trentnix/hyperserver/pkg/util"
)

type deleteConfirmation struct {
	Kind, Title, URL, Action string
	Version                  int64
	Error                    string
	HasChildren              bool
}

func (m *module) confirmDelete(w http.ResponseWriter, r *http.Request, p Post) {
	m.renderDelete(w, r, http.StatusOK, deleteConfirmation{Kind: "post", Title: p.Title, URL: "/post/id/" + p.ID, Version: p.Version})
}

func (m *module) confirmPageDelete(w http.ResponseWriter, r *http.Request) {
	p, err := m.pageStore.GetPageByID(r.Context(), r.PathValue("id"), true)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	m.renderDelete(w, r, http.StatusOK, deleteConfirmation{Kind: "page", Title: p.Title, URL: p.URL(), Version: p.Version})
}

func (m *module) renderDelete(w http.ResponseWriter, r *http.Request, status int, data deleteConfirmation) {
	data.Action = r.URL.Path
	page := m.views["delete"].Content(r, data)
	page.Title = "Delete " + data.Kind
	page.ResponseStatusCode = status
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
	}
}

func (m *module) deleteVersion(w http.ResponseWriter, r *http.Request, kind string) (int64, bool) {
	if parseError := form.Parse(r); parseError != nil {
		m.renderDelete(w, r, parseError.StatusCode, deleteConfirmation{Kind: kind, Error: parseError.Message})
		return 0, false
	}
	version, valid := editorVersion(r)
	if !valid || len(r.PostForm["version"]) != 1 {
		m.renderDelete(w, r, http.StatusBadRequest, deleteConfirmation{Kind: kind, Error: "The version is missing or invalid. Reopen the delete confirmation."})
		return 0, false
	}
	return version, true
}

func (m *module) delete(w http.ResponseWriter, r *http.Request) {
	version, ok := m.deleteVersion(w, r, "post")
	if !ok {
		return
	}
	id := r.PathValue("id")
	err := m.posts.Delete(r.Context(), id, version)
	switch {
	case errors.Is(err, errEditConflict):
		m.renderDelete(w, r, http.StatusConflict, deleteConfirmation{Kind: "post", URL: "/post/id/" + id, Error: "This post changed after you opened the confirmation. Nothing was deleted."})
	case err != nil:
		m.storageError(w, r, err)
	default:
		m.invalidatePosts()
		m.finishContentDelete(w, r, "post", "/post/manage")
	}
}

func (m *module) deletePage(w http.ResponseWriter, r *http.Request) {
	version, ok := m.deleteVersion(w, r, "page")
	if !ok {
		return
	}
	id := r.PathValue("id")
	err := m.pageStore.DeletePage(r.Context(), id, version)
	switch {
	case errors.Is(err, errEditConflict), errors.Is(err, errPageHasChildren):
		data := deleteConfirmation{Kind: "page", Error: "This page changed after you opened the confirmation. Nothing was deleted."}
		if errors.Is(err, errPageHasChildren) {
			data.HasChildren = true
			data.Error = "This page has subpages. Move or delete its subpages before deleting this page."
		}
		hx := htmx.GetRequest(r)
		if !data.HasChildren || !hx.Enabled || hx.HistoryRestore || hx.FullPage {
			p, readErr := m.pageStore.GetPageByID(r.Context(), id, true)
			if readErr != nil {
				m.storageError(w, r, readErr)
				return
			}
			data.URL = p.URL()
		}
		m.renderDelete(w, r, http.StatusConflict, data)
	case err != nil:
		m.storageError(w, r, err)
	default:
		m.invalidatePublicContent()
		m.finishContentDelete(w, r, "page", "/pages")
	}
}

// finishContentDelete updates an existing management list without navigating.
// The current URL only selects response behavior. It is never a redirect target.
func (m *module) finishContentDelete(w http.ResponseWriter, r *http.Request, kind, listPath string) {
	request := htmx.GetRequest(r)
	current, err := url.Parse(r.Header.Get("HX-Current-URL"))
	if request.Enabled && !request.HistoryRestore && !request.FullPage && err == nil && current.Path == listPath {
		query := strings.TrimSpace(current.Query().Get("q"))
		if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 240 {
			util.RedirectToURL(w, r, listPath)
			return
		}
		var data any
		view, partial, message := "posts", "blog.postResults", "Post deleted."
		if kind == "post" {
			data, err = m.postManagement(r.Context(), query)
		} else {
			view, partial, message = "pages", "blog.pageResults", "Page deleted."
			data, err = m.pageManagement(r.Context(), query)
		}
		if err != nil {
			m.app.ContentManager.HandleError(w, r, "Content deleted, but the list could not be refreshed. Reload this page.", err, http.StatusInternalServerError)
			return
		}
		page := m.views[view].Content(r, data)
		page.PartialName = partial
		page.LayoutData = m.populateNavigation(r, page.LayoutData.(navigation))
		page.OutOfBand = []string{"blog.pageLinkUpdates", "blog.closeDialog"}
		if kind == "post" {
			page.OutOfBand[0] = "blog.recentUpdates"
		}
		page.Notifications = []messages.Notification{messages.NewNotification(message, messages.NotificationTypeSuccess)}
		page.HTMX.Response = &htmx.Response{Retarget: "#management-results", Reswap: "innerHTML show:none"}
		if err := page.Render(w, r); err != nil {
			page.HandleRenderError(w, r, "Content deleted, but the list could not be refreshed. Reload this page.", err)
		}
		return
	}
	util.RedirectToURL(w, r, listPath)
}
