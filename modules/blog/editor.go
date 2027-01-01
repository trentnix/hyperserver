package blog

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/routing"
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
		if htmx.IsHtmxRequest(r) && r.Header.Get(editorVersionHeader) != m.site.editorVersion {
			// A stale tab cannot safely swap the new markup, including on Back.
			w.Header().Set(htmx.HeaderRedirect, util.SafeRedirectURL(r.URL.RequestURI(), "/"))
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}
