package blog

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/util"
)

// pageContent pairs stored content with safe HTML or an editor error.
type pageContent struct {
	Page
	revisionSelection
	HasHistory        bool
	HTML              template.HTML
	Error             string
	ErrorFields       string
	ComponentInputs   componentInput
	TimeZone          string
	fileStorageLimit  string
	UploadStorageFull bool
	Parent            *Page
	Children          []Page
	Parents           []Page
	DisplayOrderText  string
	PublishedSlug     string
	TagSuggestions    []string
	SaveActions       publicationActions
	EditURL           string
	ReturnURL         string
}

func (p pageContent) ContentEditor() componentEditorForm {
	editor := newComponentEditorForm(p.Markdown, p.ComponentInputs)
	editor.fileStorageLimit = p.fileStorageLimit
	return editor
}

// Publication supplies the page editor's selected radio value.
func (p pageContent) Publication() string {
	if p.Published {
		return "on"
	}
	return ""
}

// PreviewField configures the shared picker for page cards and sharing.
func (p pageContent) PreviewField() previewImageField {
	return previewImageField{
		InputID: "page-image", Value: p.PreviewImage, URL: p.PreviewURL(), DefaultURL: defaultPagePreviewURL,
		Description: "For page cards and sharing links.",
		Help:        "Use default image restores the card placeholder. Shared links use a page image or the site portrait.",
	}
}

// pageLink is one navigation branch. Hidden ancestors hide their entire branch.
type pageLink struct {
	Page
	Children   []pageLink
	HasHistory bool
}

// pageTree groups already ordered metadata without loading Markdown bodies.
// Management lists supply history availability. Navigation and parent choices do not.
func pageTree(pages []Page, history map[string]bool) []pageLink {
	byParent := make(map[string][]Page)
	for _, p := range pages {
		byParent[p.ParentID] = append(byParent[p.ParentID], p)
	}
	var branch func(string) []pageLink
	branch = func(parent string) []pageLink {
		var links []pageLink
		for _, p := range byParent[parent] {
			links = append(links, pageLink{Page: p, Children: branch(p.ID), HasHistory: history[p.ID]})
		}
		return links
	}
	return branch("")
}

// pageManagement shows the page tree or a flat, relevance-ordered search result.
type pageManagement struct {
	Query string
	Pages []pageLink
	Total int
}

// pages lists published pages and drafts for the administrator.
func (m *module) pages(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 240 {
		http.Error(w, "Search must be at most 240 characters.", http.StatusBadRequest)
		return
	}
	data, err := m.pageManagement(r.Context(), query)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	page := m.views["pages"].Content(r, data)
	page.Title = "Pages"
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display pages.", err)
	}
}

// pageManagement loads the same tree or search results for navigation and deletion updates.
func (m *module) pageManagement(ctx context.Context, query string) (pageManagement, error) {
	var pages []Page
	var err error
	if query == "" {
		pages, err = m.pageStore.ListPages(ctx, true)
	} else {
		pages, err = m.pageStore.SearchPages(ctx, query)
	}
	if err != nil {
		return pageManagement{}, err
	}
	history, err := m.history.HistoryOwners(ctx, "page")
	if err != nil {
		return pageManagement{}, err
	}
	data := pageManagement{Query: query, Total: len(pages)}
	if query == "" {
		data.Pages = pageTree(pages, history)
	} else {
		for _, p := range pages {
			data.Pages = append(data.Pages, pageLink{Page: p, HasHistory: history[p.ID]})
		}
	}
	return data, nil
}

// page displays content and its selected child previews. About and Projects have short URLs.
func (m *module) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	slug := r.PathValue("slug")
	if r.URL.Path == "/about" || r.URL.Path == "/projects" {
		slug = strings.TrimPrefix(r.URL.Path, "/")
	}
	admin := m.requestRole(r) == roleAdmin
	p, err := m.pageStore.GetPageBySlug(r.Context(), slug, admin)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if m.renderAlbumViewer(w, r, p.Markdown) {
		return
	}

	html, err := m.renderWriting(r.Context(), p.Markdown, relatedContentID("page", p.ID), albumRenderer{URL: p.URL()})
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to display this page.", err, http.StatusInternalServerError)
		return
	}
	data := pageContent{Page: p, HTML: html}
	if admin {
		data.EditURL = editorURL("/pages/update/"+p.ID, r)
		data.HasHistory, err = m.history.HasHistory(r.Context(), "page", p.ID)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	if p.ParentID != "" {
		parent, err := m.pageStore.GetPageByID(r.Context(), p.ParentID, admin)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
		data.Parent = &parent
	}
	if p.ChildrenDisplay != "hidden" {
		pages, err := m.pageStore.ListPages(r.Context(), admin)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
		for _, child := range pages {
			if child.ParentID == p.ID {
				data.Children = append(data.Children, child)
			}
		}
	}
	page := m.views["page"].Content(r, data)
	page.Title = p.Title
	m.setPageSharing(page, r, p, html, admin)
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
	}
}

// pageEditor opens the shared Markdown editor for a new or existing page.
func (m *module) pageEditor(w http.ResponseWriter, r *http.Request) {
	p := Page{ParentID: r.URL.Query().Get("parent"), ChildrenDisplay: "hidden"}
	if id := r.PathValue("id"); id != "" {
		var err error
		p, err = m.pageStore.GetPageByID(r.Context(), id, true)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	m.renderPageEditor(w, r, p, "", http.StatusOK)
}

// savePage validates bounded UTF-8 content and saves a published page or draft.
// Empty Markdown is allowed. An omitted slug is generated from the title.
func (m *module) savePage(w http.ResponseWriter, r *http.Request) {
	// Parse within the route's body limit, then validate field sizes below.
	// This keeps complete drafts available when Markdown exceeds its content limit.
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: routing.MiB}); err != nil {
		m.renderPageEditor(w, r, Page{ID: r.PathValue("id")}, err.Message, err.StatusCode)
		return
	}
	p := Page{
		ID:              r.PathValue("id"),
		Slug:            strings.TrimSpace(r.PostForm.Get("slug")),
		Title:           strings.TrimSpace(r.PostForm.Get("title")),
		Markdown:        r.PostForm.Get("content"),
		Published:       r.PostForm.Get("published") == "on",
		ParentID:        r.PostForm.Get("parentID"),
		Summary:         strings.TrimSpace(r.PostForm.Get("summary")),
		Tags:            r.PostForm.Get("tags"),
		PreviewImage:    r.PostForm.Get("previewImage"),
		ChildrenDisplay: r.PostForm.Get("childrenDisplay"),
	}
	if version, valid := editorVersion(r); valid {
		p.Version = version
	}
	if p.ChildrenDisplay == "" {
		p.ChildrenDisplay = "hidden"
	}
	var message, field string
	if value := strings.TrimSpace(r.PostForm.Get("displayOrder")); value != "" {
		order, err := strconv.Atoi(value)
		if err == nil && order >= 0 && order <= 1_000_000 {
			p.DisplayOrder = &order
		} else if message == "" {
			message = "Enter a display order from 0 to 1,000,000, or leave it blank."
			field = "displayOrder"
		}
	}
	if message == "" && r.PostForm.Get("published") != "" && r.PostForm.Get("published") != "on" {
		message = "Choose whether to publish the page."
		field = "published"
	}
	if message != "" {
		m.renderPageEditor(w, r, p, message, http.StatusUnprocessableEntity, field)
		return
	}
	if input := componentForm(r.PostForm); len(input) > 0 {
		var err error
		p.Markdown, err = joinPostComponents(p.Markdown, input)
		if err != nil {
			m.renderPageEditor(w, r, p, err.Error(), http.StatusUnprocessableEntity, validationFields(err)...)
			return
		}
	}
	saved, err := m.writePage(r.Context(), p, editorRevision(r, "page", p.ID).RevisionID)
	if errors.Is(err, errAccessDenied) {
		m.app.ContentManager.HandleError(w, r, err.Error(), nil, http.StatusForbidden)
		return
	}
	var invalid contentError
	if errors.As(err, &invalid) || errors.Is(err, errMissingMedia) {
		m.renderPageEditor(w, r, p, err.Error(), http.StatusUnprocessableEntity, validationFields(err)...)
		return
	}
	if errors.Is(err, errPageSlugTaken) {
		m.renderPageEditor(w, r, p, slugConflictMessage, http.StatusConflict, "slug")
		return
	}
	if errors.Is(err, errEditConflict) {
		m.renderPageEditor(w, r, p, editConflictMessage, http.StatusConflict)
		return
	}
	if errors.Is(err, errPageParent) {
		m.renderPageEditor(w, r, p, err.Error(), http.StatusUnprocessableEntity, "parentID")
		return
	}
	if err != nil {
		if errors.Is(err, errNotFound) {
			m.storageError(w, r, err)
			return
		}
		logger.LogRequestError(r, err)
		m.renderPageEditor(w, r, p, "Unable to save this page. Please try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Trigger", "blog:content-saved")
	util.RedirectToURL(w, r, saved.URL())
}

// renderPageEditor keeps the HTMX editor mounted on errors. Ordinary requests
// redisplay submitted values, including the publication setting.
func (m *module) renderPageEditor(w http.ResponseWriter, r *http.Request, p Page, message string, status int, fields ...string) {
	data := pageContent{Page: p, Error: message, revisionSelection: editorRevision(r, "page", p.ID)}
	data.ReturnURL = editorReturnURL(r, "/pages")
	data.ErrorFields = strings.Join(fields, " ")
	if r.Method == http.MethodGet && status == http.StatusOK {
		selection, err := m.selectRevision(r, "page", p.ID, p.URL(), Revision{Title: p.Title, Summary: p.Summary, Markdown: p.Markdown, PreviewImage: p.PreviewImage, Tags: p.Tags})
		if err != nil {
			m.storageError(w, r, err)
			return
		}
		data.revisionSelection = selection
		if selected := selection.LoadedRevision; selected != nil {
			data.Title, data.Summary, data.Markdown, data.PreviewImage, data.Tags = selected.Title, selected.Summary, selected.Markdown, selected.PreviewImage, selected.Tags
		}
	}
	if p.DisplayOrder != nil {
		data.DisplayOrderText = strconv.Itoa(*p.DisplayOrder)
	}
	if r.Method == http.MethodPost {
		// Keep invalid input available for correction, not just parsed numbers.
		data.DisplayOrderText = r.PostForm.Get("displayOrder")
		data.Slug = strings.TrimSpace(r.PostForm.Get("slug"))
		data.ComponentInputs = componentForm(r.PostForm)
	}
	page := m.views["pageEditor"].Content(r, data)
	if page.IsHtmx() && status >= 400 {
		page = m.views["formError"].Content(r, data)
	} else {
		data.TagSuggestions = m.tagSuggestions(r)
		data.TimeZone = m.siteTimeZone().String()
		data.fileStorageLimit = m.fileStorageLimitLabel()
		data.UploadStorageFull = m.uploadStorageFull(r)
		stored := p
		if r.Method == http.MethodPost && p.ID != "" {
			var err error
			stored, err = m.pageStore.GetPageByID(r.Context(), p.ID, true)
			if err != nil {
				logger.LogRequestError(r, err)
			} else {
				baseline, _ := json.Marshal(newComponentEditorForm(stored.Markdown, nil).baseline())
				data.CurrentContent = string(baseline)
			}
		}
		if stored.EverPublished {
			data.PublishedSlug = stored.Slug
		}
		data.SaveActions = editorActions("page", stored.ID != "" && stored.Published, false)
		pages, err := m.pageStore.ListPages(r.Context(), true)
		if err != nil && status < 400 {
			m.storageError(w, r, err)
			return
		}
		if err != nil {
			logger.LogRequestError(r, err)
			pages = nil
		}
		// Descendants cannot be parents. Exclude the complete branch from choices.
		var choices func([]pageLink)
		choices = func(links []pageLink) {
			for _, link := range links {
				if link.ID != p.ID {
					data.Parents = append(data.Parents, link.Page)
					choices(link.Children)
				}
			}
		}
		choices(pageTree(pages, nil))
		if p.ParentID != "" && !slices.ContainsFunc(data.Parents, func(parent Page) bool { return parent.ID == p.ParentID }) {
			// Preserve the submitted choice if lookup failed or the parent is invalid.
			data.Parents = append(data.Parents, Page{ID: p.ParentID, Title: "Unavailable parent"})
		}
		page.Data = data
	}
	page.Title = "Edit page"
	if p.ID == "" {
		page.Title = "New page"
	}
	page.ResponseStatusCode = status
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display the page editor.", err)
	}
}

// confirmPageDelete asks for confirmation without changing storage.
func (m *module) confirmPageDelete(w http.ResponseWriter, r *http.Request) {
	m.renderPageDelete(w, r, "", http.StatusOK)
}

// renderPageDelete keeps conflicts in the open dialog or the full confirmation page.
func (m *module) renderPageDelete(w http.ResponseWriter, r *http.Request, message string, status int) {
	page := m.views["pageDelete"].Content(r, pageContent{Error: message})
	if !page.IsHtmx() || message == "" {
		p, err := m.pageStore.GetPageByID(r.Context(), r.PathValue("id"), true)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
		page.Data = pageContent{Page: p, Error: message}
	}
	page.Title = "Delete page"
	page.ResponseStatusCode = status
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
	}
}

// deletePage removes content, leaving any uploaded images available to other pages.
func (m *module) deletePage(w http.ResponseWriter, r *http.Request) {
	if err := m.pageStore.DeletePage(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, errPageHasChildren) {
			m.renderPageDelete(w, r, "This page has subpages. Move or delete its subpages before deleting this page.", http.StatusConflict)
			return
		}
		m.storageError(w, r, err)
		return
	}
	m.feed.invalidate()
	m.finishContentDelete(w, r, "page", "/pages")
}
