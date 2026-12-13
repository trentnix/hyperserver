package blog

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/trentnix/hyperserver/pkg/components/form"
)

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
	if len(query["album"]) != 1 || len(query["photo"]) != 1 || !validImageID(query.Get("photo")) {
		http.Error(w, "Invalid album selection.", http.StatusBadRequest)
		return true
	}
	_, components, err := splitPostComponents(source)
	if err != nil {
		m.storageError(w, r, err)
		return true
	}
	var photos albumContent
	for _, component := range components.Components {
		if component.key() == query.Get("album") {
			photos, _ = component.Content.(albumContent)
			break
		}
	}
	m.writeAlbumViewer(w, r, photos, query.Get("photo"), query.Get("album"), "")
	return true
}

// Previews render only the submitted snapshot. Image requests still enforce
// media access. Nothing is saved or looked up from an album supplied by a client.
func (m *module) previewAlbum(w http.ResponseWriter, r *http.Request) {
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: maxMarkdownBytes}); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	query := r.URL.Query()
	if len(r.PostForm["albumPreview"]) != 1 || len(query["photo"]) != 1 || !validImageID(query.Get("photo")) {
		http.Error(w, "Invalid album selection.", http.StatusBadRequest)
		return
	}
	photos, err := parseAlbum(r.PostForm.Get("albumPreview"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	m.writeAlbumViewer(w, r, photos, query.Get("photo"), "", albumSource(photos))
}

func (m *module) writeAlbumViewer(w http.ResponseWriter, r *http.Request, photos []albumPhoto, selectedID, albumID, previewSource string) {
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
