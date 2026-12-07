package blog

import (
	"net/http"
	"slices"
	"strings"

	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"github.com/yuin/goldmark/ast"
)

func audioDefinition() componentDefinition {
	return componentDefinition{
		Kind: "audio", Field: "audio", Payload: "audio",
		Name: "Audio", Summary: "An MP3 player with an optional transcript", EmptyMessage: "Choose an MP3 or remove the audio component.",
		TemplateFile: "templates/components/audio.html", Template: "blog.audioEditor", Icon: "blog.audioIcon", Script: "audio-editor.js",
		Parse:    func(source string) (componentContent, error) { return parseAudio(source) },
		Renderer: audioRenderer{},
	}
}

func (value *postAudio) Empty() bool { return value == nil }
func (value *postAudio) EditorSource() string {
	if value.Empty() {
		return ""
	}
	return componentJSON(value)
}
func (value *postAudio) SearchText() string {
	return "\n" + value.Title + "\n" + value.Description + "\n" + value.Transcript
}
func (value *postAudio) Media() []componentMedia {
	return []componentMedia{{ID: value.ID, Bytes: &value.Size}}
}
func (value *postAudio) Node() ast.Node { return &audioNode{Audio: *value} }

// audioFilenames resolves only the recordings in the editor. On failure, the
// editor can still use its generic label and keep all submitted fields.
func (m *module) audioFilenames(r *http.Request, fields componentInput) map[string]string {
	var ids []string
	for field, source := range fields {
		if field != "audio" && !strings.HasPrefix(field, "audio:") {
			continue
		}
		if audio, err := parseAudio(source); err == nil && audio != nil {
			ids = append(ids, audio.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	account := user.GetUserFromContext(r.Context())
	permission := m.requestRole(r)
	if account == nil || !permission.valid() {
		return nil
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	metadata, err := m.mediaMetadata.ListMediaMetadata(r.Context(), ids...)
	if err != nil {
		logger.LogRequestError(r, err)
		return nil
	}
	names := make(map[string]string, len(metadata))
	for _, id := range ids {
		if name := metadata[id].Filename; name != "" {
			allowed, err := m.canReadDownload(r.Context(), id, account.ID, permission)
			if err != nil {
				logger.LogRequestError(r, err)
			} else if allowed {
				names[id] = name
			}
		}
	}
	return names
}

// audioFilename serves one filename for a recording restored from a browser copy.
func (m *module) audioFilename(w http.ResponseWriter, r *http.Request) {
	account, permission, ok := m.mediaActor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !validDownloadID(id) || !strings.HasSuffix(id, ".mp3") {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	allowed, err := m.canReadDownload(ctx, id, account.ID, permission)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if !allowed {
		http.NotFound(w, r)
		return
	}
	file, err := m.downloads.Open(ctx, id)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	file.Close()
	metadata, err := m.mediaMetadata.GetMediaMetadata(ctx, id)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, struct {
		Name string `json:"name"`
	}{metadata.Filename})
}
