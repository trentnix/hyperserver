package blog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"github.com/trentnix/hyperserver/pkg/util"
)

func (m *module) prepareContentEditor(r *http.Request, source string, input components.Input) components.EditorForm {
	editor := components.NewEditorForm(source, input)
	editor.SignInURL = loginURL
	editor.FileStorageLimit = m.fileStorageLimitLabel()
	editor.AudioFilenames = m.audioFilenames(r, editor.Fields)
	return editor
}

func (m *module) postComponentPosition(w http.ResponseWriter, r *http.Request) {
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: routing.MiB}); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	body := r.PostForm.Get("content")
	if !utf8.ValidString(body) {
		http.Error(w, "Markdown must be valid UTF-8.", http.StatusBadRequest)
		return
	}
	writeJSON(w, r, http.StatusOK, components.Layout(body))
}

// editorURL carries the viewed page through ordinary and HTMX editor navigation.
func editorURL(path string, r *http.Request) string {
	return path + "?" + url.Values{"returnTo": {r.URL.RequestURI()}}.Encode()
}

// editorReturnURL preserves the local destination after validation errors.
func editorReturnURL(r *http.Request, fallback string) string {
	destination := r.URL.Query().Get("returnTo")
	if r.Method == http.MethodPost {
		destination = r.PostForm.Get("returnTo")
	}
	return util.SafeRedirectURL(destination, fallback)
}

// formErrorMessage describes an operation failure and any fields to correct.
type formErrorMessage struct {
	Error, ErrorFields string
}

// publicationActions names the outcomes available from the saved publication state.
type publicationActions struct {
	Draft, Publish, Schedule string
}

// editorActions distinguishes saving changes from changing publication state.
func editorActions(kind string, published, scheduled bool) publicationActions {
	actions := publicationActions{Draft: "Save draft", Publish: "Publish " + kind, Schedule: "Schedule post"}
	if published || scheduled {
		actions.Draft = "Move to drafts"
	}
	if published {
		actions.Publish = "Save changes"
	}
	if scheduled {
		actions.Schedule = "Save schedule"
	}
	return actions
}

// Label supplies the initial button text before the browser handles selection changes.
func (a publicationActions) Label(publication string) string {
	switch publication {
	case "on":
		return a.Publish
	case "scheduled":
		return a.Schedule
	default:
		return a.Draft
	}
}

const editorVersionHeader = "X-Blog-Editor-Version"

// Bind fragments and their browser modules to the same embedded sources.
func editorAssetVersion() (string, error) {
	hash := sha256.New()
	for _, root := range []string{"templates", "internal/components", "static/js"} {
		if err := fs.WalkDir(blogModuleFS, root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := blogModuleFS.ReadFile(path)
			if err == nil {
				hash.Write([]byte(path + "\x00"))
				hash.Write(data)
				hash.Write([]byte{0})
			}
			return err
		}); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)[:12]), nil
}

func (m *module) currentEditor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if htmx.IsRequest(r) && r.Header.Get(editorVersionHeader) != m.site.editorVersion {
			// A stale tab cannot safely swap the new markup, including on Back.
			w.Header().Set(htmx.HeaderRedirect, util.SafeRedirectURL(r.URL.RequestURI(), "/"))
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}

// preview renders bounded, UTF-8 Markdown without saving it.
// It uses the same Markdown rules as published posts.
func (m *module) preview(w http.ResponseWriter, r *http.Request) {
	fragment := htmx.IsRequest(r)
	fail := func(message string, status int) {
		if fragment {
			m.writeEditorPartial(w, r, "writingPreview", status, editorFeedback{Error: message})
		} else {
			http.Error(w, message, status)
		}
	}
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: components.MaxMarkdownBytes}); err != nil {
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
		rendered, err = components.ImagePreview(text)
	} else {
		if input := components.Form(r.PostForm); len(input) > 0 {
			text, err = components.Join(text, input)
			if err != nil {
				fail(err.Error(), http.StatusUnprocessableEntity)
				return
			}
		}
		if len(text) > components.MaxMarkdownBytes {
			fail(markdownValidationMessage, http.StatusUnprocessableEntity)
			return
		}
		rendered, err = m.renderWriting(r.Context(), text, "", components.AlbumRenderer{Preview: true})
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
		if !htmx.IsRequest(r) {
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
		m.writeEditorPartial(w, r, "componentSettingsError", status, editorFeedback{Error: message})
	}
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: components.MaxMarkdownBytes}); err != nil {
		fail(err.Message, err.StatusCode)
		return
	}
	id := r.PostForm.Get("id")
	definition, ok := components.Default().Instance(id)
	if !ok {
		fail("Unknown component. Reopen the editor and try again.", http.StatusBadRequest)
		return
	}
	field := id
	if id == definition.Kind {
		field = definition.Field
	}
	if _, err := components.Default().RequiredComponent(id, components.Input{field: r.PostForm.Get("source")}); err != nil {
		fail(err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *module) writeEditorPartial(w http.ResponseWriter, r *http.Request, view string, status int, data any) {
	body, err := m.views[view].RenderFragment(r, data)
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

// writeJSON sends an editor response and logs encoding or write failures.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		logger.LogRequestError(r, err)
	}
}
