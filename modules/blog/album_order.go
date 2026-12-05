package blog

import (
	"net/http"

	"github.com/trentnix/hyperserver/pkg/components/form"
)

// Reordering renders an unsaved snapshot. Done applies the order in the editor,
// and the normal save operation checks permissions and image references.
func (m *module) renderAlbumOrder(w http.ResponseWriter, r *http.Request) {
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: maxMarkdownBytes}); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	if len(r.PostForm["albumOrder"]) != 1 {
		http.Error(w, "Provide one album to reorder.", http.StatusBadRequest)
		return
	}
	photos, err := parseAlbum(r.PostForm.Get("albumOrder"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if len(photos) < 2 {
		http.Error(w, "Add at least two photos to reorder.", http.StatusUnprocessableEntity)
		return
	}
	body, err := m.views["albumOrder"].RenderPartial(r, photos)
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to display the photo order.", err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(body))
}
