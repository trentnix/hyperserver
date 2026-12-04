package blog

import (
	"errors"
	"net/http"

	"github.com/trentnix/hyperserver/pkg/components/form"
)

type albumSelection struct {
	IDs, Missing []string
}

// Checking a selection does not reserve images. Saving checks references again.
// The route is Admin-only, like the image library it serves.
func (m *module) checkAlbumSelection(w http.ResponseWriter, r *http.Request) {
	if err := form.Parse(r); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	ids := r.PostForm["image"]
	if len(ids) == 0 || len(ids) > maxAlbumPhotos {
		http.Error(w, "Choose between 1 and 50 photos.", http.StatusBadRequest)
		return
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validImageID(id) || seen[id] {
			http.Error(w, "Invalid photo selection.", http.StatusBadRequest)
			return
		}
		seen[id] = true
	}
	data := albumSelection{IDs: ids}
	for _, id := range ids {
		image, err := m.images.OpenVariant(r.Context(), id, displayImage)
		if errors.Is(err, errNotFound) || errors.Is(err, errImageNotOptimized) {
			data.Missing = append(data.Missing, id)
			continue
		}
		if err != nil {
			m.storageError(w, r, err)
			return
		}
		image.Content.Close()
	}
	body, err := m.views["albumSelection"].RenderPartial(r, data)
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to check the selected photos.", err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(body))
}
