package blog

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"github.com/trentnix/hyperserver/pkg/util"
)

// postPage pairs stored post data with HTML produced by the Markdown renderer.
type postPage struct {
	Post
	HTML       template.HTML
	HasHistory bool
	Scheduled  bool
	CanEdit    bool
	EditURL    string
	Series     *seriesNavigation
}

// editorPage retains a draft and any user-facing error for the editing form.
type editorPage struct {
	Post
	revisionSelection
	ContentEditor              componentEditorForm
	NoLibrary                  bool
	Error                      string
	ErrorFields                string
	SeriesConflict             bool
	PublishedSlug              string
	ScheduledSlug              string
	ScheduledAt                int64
	Publication                string
	TimeZone, ScheduleZone     string
	UploadStorageFull          bool
	ScheduleDate, ScheduleTime string
	CanSchedule                bool
	SaveActions                publicationActions
	TagSuggestions             []string
	ReturnURL                  string
	SeriesEditor               *seriesEditorData
}

// PreviewField configures the shared image picker for post sharing.
func (p editorPage) PreviewField() previewImageField {
	return previewImageField{
		InputID: "post-image", Value: p.PreviewImage, URL: p.PreviewURL(), Optional: true, NoLibrary: p.NoLibrary,
		Description: "For sharing links, not the post body.",
		Help:        "By default, the preview uses the first suitable image in the post, or the site portrait if none is available.",
	}
}

// index displays the newest post, or an empty-state message when none exist.
func (m *module) index(w http.ResponseWriter, r *http.Request) {
	post, err := m.posts.Latest(r.Context())
	if errors.Is(err, errNotFound) {
		page := m.views["message"].Content(r, "No posts yet.")
		m.setSharing(page, r, sharingPreview{URL: "/", Type: "website"}, "")
		if err := page.Render(w, r); err != nil {
			page.HandleRenderError(w, r, "Unable to display this page.", err)
		}
		return
	}
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	m.renderPost(w, r, post)
}

// post resolves either a readable slug or the stable post ID used in feed links.
func (m *module) post(w http.ResponseWriter, r *http.Request) {
	// Private posts remain visible only to their writer and site editors.
	w.Header().Set("Cache-Control", "no-store")
	includeDrafts := m.requestRole(r).valid()
	var p Post
	var err error
	if slug := r.PathValue("slug"); slug != "" {
		p, err = m.posts.GetBySlug(r.Context(), slug, includeDrafts)
	} else {
		p, err = m.posts.GetByID(r.Context(), r.PathValue("id"), includeDrafts)
	}
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if (p.Draft || p.Scheduled(m.currentTime())) && !m.canEditPost(r.Context(), p) {
		m.storageError(w, r, errNotFound)
		return
	}
	m.renderPost(w, r, p)
}

// renderPost converts stored Markdown through the shared renderer before display.
func (m *module) renderPost(w http.ResponseWriter, r *http.Request, p Post) {
	if m.renderAlbumViewer(w, r, p.Markdown) {
		return
	}
	html, err := m.renderWriting(r.Context(), p.Markdown, p.ID, albumRenderer{URL: "/post/id/" + p.ID})
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to display this post.", err, http.StatusInternalServerError)
		return
	}
	data := postPage{Post: p, HTML: html, Scheduled: p.Scheduled(m.currentTime()), CanEdit: m.canEditPost(r.Context(), p)}
	data.Published = p.Published.In(m.siteTimeZone())
	data.Series, err = m.seriesNavigation(r.Context(), p.ID)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if data.CanEdit {
		data.EditURL = editorURL("/post/update/"+p.ID, r)
		data.HasHistory, err = m.history.HasHistory(r.Context(), "post", p.ID)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	page := m.views["post"].Content(r, data)
	page.Title = p.Title
	if r.URL.Path == "/" {
		m.setSharing(page, r, sharingPreview{URL: "/", Type: "website"}, "")
	} else if !p.Draft && !data.Scheduled {
		m.setSharing(page, r, sharingPreview{Title: p.Title, Description: p.Summary, URL: "/post/s/" + p.Slug, Image: p.PreviewURL(), Type: "article"}, html)
	}
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
	}
}

// editor opens a blank form for creation or loads an existing post for editing.
func (m *module) editor(w http.ResponseWriter, r *http.Request) {
	p := Post{Draft: true}
	if id := r.PathValue("id"); id != "" {
		var err error
		p, err = m.posts.GetByID(r.Context(), id, true)
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}

	data := m.postEditorData(p)
	data.UploadStorageFull = m.uploadStorageFull(r)
	data.ReturnURL = editorReturnURL(r, "/post/manage")
	data.NoLibrary = m.requestRole(r) == rolePoster
	data.TagSuggestions = m.tagSuggestions(r)
	{
		var err error
		data.SeriesEditor, err = m.loadSeriesEditor(r, p.ID, "")
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	selection, err := m.selectRevision(r, "post", p.ID, "/post/s/"+p.Slug, Revision{Title: p.Title, Summary: p.Summary, Markdown: p.Markdown, PreviewImage: p.PreviewImage, Tags: p.Tags})
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	data.revisionSelection = selection
	if selected := selection.LoadedRevision; selected != nil {
		data.Title, data.Summary, data.Markdown, data.PreviewImage, data.Tags = selected.Title, selected.Summary, selected.Markdown, selected.PreviewImage, selected.Tags
	}
	data.ContentEditor = m.prepareContentEditor(r, data.Markdown, nil)
	data.ContentEditor.RequireBody, data.ContentEditor.noLibrary = true, data.NoLibrary
	page := m.views["editor"].Content(r, data)
	page.Title = "New post"
	if p.ID != "" {
		page.Title = "Edit post"
	}
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
	}
}

// save validates content, saves its selected publication state, and redirects to its slug URL.
// Validation and storage failures keep parsed draft values available for correction.
func (m *module) save(w http.ResponseWriter, r *http.Request) {
	// Parse within the route's body limit. Content validation then retains the
	// complete submitted draft when Markdown exceeds its smaller writing limit.
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: routing.MiB}); err != nil {
		m.editorError(w, r, Post{ID: r.PathValue("id"), Draft: true}, err.Message, err.StatusCode)
		return
	}
	p := Post{
		ID:           r.PathValue("id"),
		Slug:         strings.TrimSpace(r.PostForm.Get("slug")),
		Title:        strings.TrimSpace(r.PostForm.Get("title")),
		Summary:      strings.TrimSpace(r.PostForm.Get("summary")),
		Tags:         r.PostForm.Get("tags"),
		Markdown:     r.PostForm.Get("content"),
		PreviewImage: r.PostForm.Get("previewImage"),
		Draft:        r.PostForm.Get("published") != "on",
	}
	if version, valid := editorVersion(r); valid {
		p.Version = version
	}
	var componentError error
	p.Markdown, componentError = joinPostComponents(p.Markdown, componentForm(r.PostForm))
	if componentError != nil {
		fields := validationFields(componentError)
		if len(fields) == 0 {
			fields = []string{"content"}
		}
		m.editorError(w, r, p, componentError.Error(), http.StatusUnprocessableEntity, fields...)
		return
	}
	publicationError := m.readPublication(r, &p)
	if publicationError != "" {
		fields := []string{"published"}
		if r.PostForm.Get("published") == "scheduled" {
			fields = []string{"publishDate", "publishTime"}
		}
		m.editorError(w, r, p, publicationError, http.StatusUnprocessableEntity, fields...)
		return
	}
	update, err := readSeriesUpdate(r)
	if err != nil {
		m.editorError(w, r, p, err.Error(), http.StatusUnprocessableEntity, "series")
		return
	}
	saved, err := m.writePostWithSeries(r.Context(), p, update, editorRevision(r, "post", p.ID).RevisionID)
	if errors.Is(err, errAccessDenied) && slices.Contains(validationFields(err), "series") {
		m.editorError(w, r, p, "You don't have permission to change this series or one of its posts.", http.StatusForbidden, "series")
		return
	}
	if errors.Is(err, errAccessDenied) {
		m.app.ContentManager.HandleError(w, r, err.Error(), nil, http.StatusForbidden)
		return
	}
	var invalid contentError
	if errors.As(err, &invalid) || errors.Is(err, errMissingMedia) {
		m.editorError(w, r, p, err.Error(), http.StatusUnprocessableEntity, validationFields(err)...)
		return
	}
	if errors.Is(err, errSlugTaken) {
		m.editorError(w, r, p, slugConflictMessage, http.StatusConflict, "slug")
		return
	}
	if errors.Is(err, errEditConflict) {
		if slices.Contains(validationFields(err), "series") {
			m.editorError(w, r, p, "This series changed in another editor. Neither the post nor the series was saved.", http.StatusConflict, "series")
		} else {
			m.editorError(w, r, p, editConflictMessage, http.StatusConflict)
		}
		return
	}
	if errors.Is(err, errAlreadyPublished) {
		m.editorError(w, r, p, "This post is published. Save it as a draft before scheduling it.", http.StatusUnprocessableEntity, "published")
		return
	}
	if err != nil {
		if errors.Is(err, errNotFound) {
			m.storageError(w, r, err)
			return
		}
		logger.LogRequestError(r, err)
		m.editorError(w, r, p, "Unable to save this post. Please try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Trigger", "blog:content-saved")
	util.RedirectToURL(w, r, "/post/s/"+saved.Slug)
}

// editorError keeps an HTMX editor mounted so its unsaved draft survives errors.
// Ordinary submissions render the form again with the submitted values.
func (m *module) editorError(w http.ResponseWriter, r *http.Request, p Post, message string, status int, fields ...string) {
	// Keep an omitted slug automatic when the user corrects another field.
	p.Slug = strings.TrimSpace(r.PostForm.Get("slug"))
	defaultZone := m.siteTimeZone().String()
	data := editorPage{Post: p, TimeZone: defaultZone, ScheduleZone: defaultZone, CanSchedule: true, Error: message, revisionSelection: editorRevision(r, "post", p.ID)}
	data.ReturnURL = editorReturnURL(r, "/post/manage")
	data.NoLibrary = m.requestRole(r) == rolePoster
	data.ErrorFields = strings.Join(fields, " ")
	data.SeriesConflict = status == http.StatusConflict && slices.Contains(fields, "series")
	data.SaveActions = editorActions("post", false, false)
	data.Publication = r.PostForm.Get("published")
	data.ScheduleDate, data.ScheduleTime = r.PostForm.Get("publishDate"), r.PostForm.Get("publishTime")
	if zone, err := m.scheduleZone(r.PostForm.Get("publishTimeZone")); err == nil {
		data.ScheduleZone = zone.String()
	}
	page := m.views["editor"].Content(r, data)
	if page.IsHtmx() {
		page = m.views["postError"].Content(r, data)
	} else {
		data.ContentEditor = m.prepareContentEditor(r, data.Markdown, componentForm(r.PostForm))
		data.ContentEditor.RequireBody, data.ContentEditor.noLibrary = true, data.NoLibrary
		data.UploadStorageFull = m.uploadStorageFull(r)
		data.TagSuggestions = m.tagSuggestions(r)
		var seriesError error
		data.SeriesEditor, seriesError = m.loadSeriesEditor(r, p.ID, "")
		if seriesError != nil {
			logger.LogRequestError(r, seriesError)
		}

		if p.ID != "" {
			stored, err := m.posts.GetByID(r.Context(), p.ID, true)
			if err != nil {
				logger.LogRequestError(r, err)
			} else {
				publication := m.postEditorData(stored)
				data.SaveActions = publication.SaveActions
				data.PublishedSlug, data.CanSchedule = publication.PublishedSlug, publication.CanSchedule
				data.ScheduledSlug, data.ScheduledAt = publication.ScheduledSlug, publication.ScheduledAt
				baseline, _ := json.Marshal(newComponentEditorForm(stored.Markdown, nil).baseline())
				data.CurrentContent = string(baseline)
			}
		}
		if data.SeriesEditor != nil && data.SeriesEditor.CanEdit {
			baseline := make(map[string]string)
			_ = json.Unmarshal([]byte(data.CurrentContent), &baseline)
			baseline["seriesID"], baseline["seriesVersion"], baseline["series"] = data.SeriesEditor.Selection, "0", data.SeriesEditor.Picker.Source
			baseline["seriesBaseline"] = data.SeriesEditor.Baseline
			if data.SeriesEditor.Value != nil {
				baseline["seriesVersion"] = strconv.FormatInt(data.SeriesEditor.Value.Version, 10)
			}
			encoded, _ := json.Marshal(baseline)
			data.CurrentContent = string(encoded)
			data.SeriesEditor.Selection = r.PostForm.Get("seriesID")
			data.SeriesEditor.Picker.Source = r.PostForm.Get("series")
			version, _ := strconv.ParseInt(r.PostForm.Get("seriesVersion"), 10, 64)
			data.SeriesEditor.Version = version
			data.SeriesEditor.Baseline = r.PostForm.Get("seriesBaseline")
			if index, err := strconv.Atoi(r.PostForm.Get("seriesRemovalIndex")); err == nil && index >= 0 && index < maxSeriesPosts {
				data.SeriesEditor.RemovalIndex = strconv.Itoa(index)
			}
		}
		page.Data = data
	}
	page.Title = "New post"
	if p.ID != "" {
		page.Title = "Edit post"
	}
	page.ResponseStatusCode = status
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display the form error.", err)
	}
}

// confirmDelete displays the selected post without changing storage.
func (m *module) confirmDelete(w http.ResponseWriter, r *http.Request) {
	p, err := m.posts.GetByID(r.Context(), r.PathValue("id"), true)
	if err != nil {
		m.storageError(w, r, err)
		return
	}

	page := m.views["delete"].Content(r, p)
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
	}
}

// delete removes an existing post and returns to post management only on success.
func (m *module) delete(w http.ResponseWriter, r *http.Request) {
	if err := m.posts.Delete(r.Context(), r.PathValue("id")); err != nil {
		m.storageError(w, r, err)
		return
	}
	m.invalidatePosts()
	m.finishContentDelete(w, r, "post", "/post/manage")
}

// preview renders bounded, UTF-8 Markdown without saving it.
// It uses the same Markdown rules as published posts.
func (m *module) preview(w http.ResponseWriter, r *http.Request) {
	fragment := htmx.IsHtmxRequest(r)
	fail := func(message string, status int) {
		if fragment {
			m.writeEditorPartial(w, r, "writingPreview", status, editorFeedback{Error: message})
		} else {
			http.Error(w, message, status)
		}
	}
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: maxMarkdownBytes}); err != nil {
		fail(err.Message, err.StatusCode)
		return
	}
	text := r.PostForm.Get("content")
	if !utf8.ValidString(text) {
		fail("Markdown must be valid UTF-8.", http.StatusUnprocessableEntity)
		return
	}
	var rendered template.HTML
	var err error
	if r.PostForm.Has("imageSettings") {
		rendered, err = markdownImagePreview(text)
	} else {
		if r.PostForm.Has("componentOrder") {
			text, err = joinPostComponents(text, componentForm(r.PostForm))
			if err != nil {
				fail(err.Error(), http.StatusUnprocessableEntity)
				return
			}
		}
		rendered, err = m.renderWriting(r.Context(), text, "", albumRenderer{Preview: true})
	}
	if err != nil {
		fail("Unable to preview this content.", http.StatusInternalServerError)
		return
	}
	if fragment {
		m.writeEditorPartial(w, r, "writingPreview", http.StatusOK, editorFeedback{HTML: rendered})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := w.Write([]byte(rendered)); err != nil {
		logger.LogRequestError(r, err)
	}
}

type editorFeedback struct {
	HTML             template.HTML
	Error, SignInURL string
}

func (m *module) requireEditorFeedback(next http.HandlerFunc, view string) http.Handler {
	return m.requireRoleWithFeedback(next, role.valid, func(w http.ResponseWriter, r *http.Request, message string, err error, status int) {
		if !htmx.IsHtmxRequest(r) {
			m.app.ContentManager.HandleError(w, r, message, err, status)
			return
		}
		if err != nil {
			logger.LogRequestError(r, err)
		}
		data := editorFeedback{Error: message}
		if user.GetUserFromContext(r.Context()) == nil {
			status, data.SignInURL = http.StatusUnauthorized, loginURL
		}
		m.writeEditorPartial(w, r, view, status, data)
	})
}

func (m *module) validateComponentSettings(w http.ResponseWriter, r *http.Request) {
	fail := func(message string, status int) {
		if legacyEditorJSON(w, r) {
			writeJSON(w, r, status, map[string]string{"error": message})
			return
		}
		m.writeEditorPartial(w, r, "componentSettingsError", status, editorFeedback{Error: message})
	}
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: maxMarkdownBytes}); err != nil {
		fail(err.Message, err.StatusCode)
		return
	}
	id := r.PostForm.Get("id")
	definition, ok := postComponentCatalog.instance(id)
	if !ok {
		fail("Unknown component. Reopen the editor and try again.", http.StatusBadRequest)
		return
	}
	field := id
	if id == definition.Kind {
		field = definition.Field
	}
	if _, err := postComponentCatalog.requiredComponent(id, componentInput{field: r.PostForm.Get("source")}); err != nil {
		fail(err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *module) writeEditorPartial(w http.ResponseWriter, r *http.Request, view string, status int, data editorFeedback) {
	body, err := m.views[view].RenderPartial(r, data)
	if err != nil {
		logger.LogRequestError(r, err)
		http.Error(w, "Unable to check the editor. Try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write([]byte(body)); err != nil {
		logger.LogRequestError(r, err)
	}
}

// storageError maps missing records to 404 and keeps other storage details out
// of the public error response.
func (m *module) storageError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNotFound) {
		m.app.ContentManager.HandleNotFound(w, r)
		return
	}
	m.app.ContentManager.HandleError(w, r, "Unable to access blog storage. Please try again.", err, http.StatusInternalServerError)
}
