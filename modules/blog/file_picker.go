package blog

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

type filePickerResults struct {
	Files     []postDownload
	Query     string
	Extension string
}

// Browsing never saves a component or grants access to a file. Saving the
// editor still validates its references against current permissions.
func (m *module) filePicker(w http.ResponseWriter, r *http.Request) {
	account, permission, ok := m.mediaActor(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	view := filePickerResults{Query: strings.TrimSpace(query.Get("q")), Extension: query.Get("extension")}
	if len(query["q"]) > 1 || len(query["extension"]) > 1 || !utf8.ValidString(view.Query) || utf8.RuneCountInString(view.Query) > 240 ||
		view.Extension != "" && view.Extension != "pdf" && view.Extension != "mp3" {
		http.Error(w, "Invalid file search.", http.StatusBadRequest)
		return
	}
	files, err := m.availableDownloads(r.Context(), account.ID, permission)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	search := strings.ToLower(view.Query)
	for _, file := range files {
		if view.Extension != "" && !strings.HasSuffix(file.ID, "."+view.Extension) {
			continue
		}
		if strings.Contains(strings.ToLower(file.Label+" "+file.TypeLabel()), search) {
			view.Files = append(view.Files, file)
		}
	}
	body, err := m.views["filePickerResults"].RenderPartial(r, view)
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to load files.", err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(body))
}
