package blog

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/pkg/components/form"
)

// Reordering renders an unsaved snapshot. Done applies the order in the editor,
// and the normal save operation checks permissions and image references.
func (m *module) renderAlbumOrder(w http.ResponseWriter, r *http.Request) {
	fail := func(message string, status int) {
		m.writeEditorPartial(w, r, "albumOrderError", status, editorFeedback{Error: message})
	}
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: components.MaxMarkdownBytes}); err != nil {
		fail(err.Message, err.StatusCode)
		return
	}
	if len(r.PostForm["albumOrder"]) != 1 {
		fail("Provide one album to reorder.", http.StatusBadRequest)
		return
	}
	photos, err := components.ParseAlbum(r.PostForm.Get("albumOrder"))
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
	if len(ids) == 0 || len(ids) > components.MaxAlbumPhotos {
		http.Error(w, "Choose between 1 and 50 photos.", http.StatusBadRequest)
		return
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !media.ValidImageID(id) || seen[id] {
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

type albumViewerPhoto struct {
	ID, Caption, Label, URL string
	Number                  int
	Selected                bool
}

type albumViewer struct {
	Photos         []albumViewerPhoto
	Photo          albumViewerPhoto
	Previous, Next string
	HasCaptions    bool
	PreviewSource  string
}

// Saved album requests use the reading handler's content and authorization. They never
// accept photo lists or captions from the browser and never change stored data.
func (m *module) renderAlbumViewer(w http.ResponseWriter, r *http.Request, source string) bool {
	query := r.URL.Query()
	if !query.Has("album") {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	if len(query["album"]) != 1 || len(query["photo"]) != 1 || !media.ValidImageID(query.Get("photo")) {
		http.Error(w, "Invalid album selection.", http.StatusBadRequest)
		return true
	}
	_, doc, err := components.Split(source)
	if err != nil {
		m.storageError(w, r, err)
		return true
	}
	var photos components.Album
	for _, component := range doc.Components {
		if component.Key() == query.Get("album") {
			photos, _ = component.Content.(components.Album)
			break
		}
	}
	m.writeAlbumViewer(w, r, photos, query.Get("photo"), query.Get("album"), "")
	return true
}

// Previews render only the submitted snapshot. Image requests still enforce
// media access. Nothing is saved or looked up from an album supplied by a client.
func (m *module) previewAlbum(w http.ResponseWriter, r *http.Request) {
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: components.MaxMarkdownBytes}); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	query := r.URL.Query()
	if len(r.PostForm["albumPreview"]) != 1 || len(query["photo"]) != 1 || !media.ValidImageID(query.Get("photo")) {
		http.Error(w, "Invalid album selection.", http.StatusBadRequest)
		return
	}
	photos, err := components.ParseAlbum(r.PostForm.Get("albumPreview"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	m.writeAlbumViewer(w, r, photos, query.Get("photo"), "", components.AlbumSource(photos))
}

func (m *module) writeAlbumViewer(w http.ResponseWriter, r *http.Request, photos []components.AlbumPhoto, selectedID, albumID, previewSource string) {
	w.Header().Set("Cache-Control", "no-store")
	selected := -1
	view := albumViewer{PreviewSource: previewSource}
	for i, photo := range photos {
		label := fmt.Sprintf("Photo %d", i+1)
		if photo.Caption != "" {
			label += ": " + photo.Caption
			view.HasCaptions = true
		}
		query := url.Values{"photo": {photo.ID}}
		if albumID != "" {
			query.Set("album", albumID)
		}
		path := r.URL.Path + "?" + query.Encode()
		item := albumViewerPhoto{ID: photo.ID, Caption: photo.Caption, Label: label, URL: path, Number: i + 1, Selected: photo.ID == selectedID}
		view.Photos = append(view.Photos, item)
		if item.Selected {
			selected, view.Photo = i, item
		}
	}
	if selected < 0 {
		m.storageError(w, r, errNotFound)
		return
	}
	view.Previous = view.Photos[(selected+len(photos)-1)%len(photos)].URL
	view.Next = view.Photos[(selected+1)%len(photos)].URL
	body, err := m.views["albumViewer"].RenderFragment(r, view)
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to display this album.", err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(body))
}
