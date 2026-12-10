package blog

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/url"

	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/util"
)

const editorVersionHeader = "X-Blog-Editor-Version"

// Bind fragments and their browser modules to the same embedded sources.
func editorAssetVersion() (string, error) {
	hash := sha256.New()
	for _, root := range []string{"templates", "static/js"} {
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

// Keep the old JSON contracts during rollout so open editor tabs can finish.
// New requests use HTMX or explicitly request HTML for native series recovery.
func legacyEditorJSON(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept, HX-Request")
	return !htmx.IsHtmxRequest(r) && r.Header.Get("Accept") != "text/html"
}

func writeLegacyPostChoices(w http.ResponseWriter, r *http.Request, field string, choices postPickerChoices) {
	if choices.Choices == nil {
		choices.Choices = []relatedChoice{}
	}
	if choices.Selected == nil {
		choices.Selected = []relatedChoice{}
	}
	writeJSON(w, r, http.StatusOK, map[string][]relatedChoice{field: choices.Choices, "selected": choices.Selected})
}

func writeLegacySeriesSelection(w http.ResponseWriter, r *http.Request, data *seriesEditorData) {
	writeJSON(w, r, http.StatusOK, struct {
		ID       string `json:"id"`
		Version  int64  `json:"version"`
		Source   string `json:"source"`
		Baseline string `json:"baseline"`
	}{data.Selection, data.Version, data.Picker.Source, data.Baseline})
}

func (m *module) legacyDownloadLibrary(w http.ResponseWriter, r *http.Request) {
	account, permission, ok := m.mediaActor(w, r)
	if !ok {
		return
	}
	entries, err := m.availableDownloads(r.Context(), account.ID, permission, "", "")
	if err != nil {
		logger.LogRequestError(r, err)
		writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": "Unable to load files."})
		return
	}
	writeJSON(w, r, http.StatusOK, entries)
}

func (m *module) legacyEmbedCheck(w http.ResponseWriter, r *http.Request, e postEmbed, destination *url.URL, err error) {
	if err != nil {
		feedback := map[string]string{"message": err.Error()}
		if fields := validationFields(err); len(fields) == 2 {
			feedback["field"] = fields[1]
		}
		writeJSON(w, r, http.StatusBadRequest, feedback)
		return
	}
	_, allowed := m.embedOrigins[destination.Host]
	writeJSON(w, r, http.StatusOK, struct {
		URL     string `json:"url"`
		Allowed bool   `json:"allowed"`
	}{e.URL, allowed})
}
