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
		err := m.checkSelectableImage(r.Context(), id)
		if errors.Is(err, errNotFound) {
			data.Missing = append(data.Missing, id)
			continue
		}
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	m.writeEditorPartial(w, r, "albumSelection", http.StatusOK, data)
}
