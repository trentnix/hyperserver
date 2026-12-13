package blog

import (
	"net/http"

	"github.com/trentnix/hyperserver/pkg/components/form"
)

// Reordering renders an unsaved snapshot. Done applies the order in the editor,
// and the normal save operation checks permissions and image references.
func (m *module) renderAlbumOrder(w http.ResponseWriter, r *http.Request) {
	fail := func(message string, status int) {
		m.writeEditorPartial(w, r, "albumOrderError", status, editorFeedback{Error: message})
	}
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: maxMarkdownBytes}); err != nil {
		fail(err.Message, err.StatusCode)
		return
	}
	if len(r.PostForm["albumOrder"]) != 1 {
		fail("Provide one album to reorder.", http.StatusBadRequest)
		return
	}
	photos, err := parseAlbum(r.PostForm.Get("albumOrder"))
	if err != nil {
		fail(err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if len(photos) < 2 {
		fail("Add at least two photos to reorder.", http.StatusUnprocessableEntity)
		return
	}
	m.writeEditorPartial(w, r, "albumOrder", http.StatusOK, photos)
}
