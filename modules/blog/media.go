package blog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/util"
)

func (m *module) fileStorageLimit() int64 { return m.settings.FileStorageLimitMiB * routing.MiB }

func (m *module) fileStorageLimitLabel() string { return fileStorageSizeLabel(m.fileStorageLimit()) }

func fileStorageSizeLabel(size int64) string {
	const gib = 1024 * routing.MiB
	switch {
	case size >= gib && size%gib == 0:
		return fmt.Sprintf("%d GiB", size/gib)
	case size >= routing.MiB && size%routing.MiB == 0:
		return fmt.Sprintf("%d MiB", size/routing.MiB)
	default:
		return media.SizeLabel(size)
	}
}

func fileStorageUsed(files []mediaFile) int64 {
	var used int64
	for _, file := range files {
		used += file.Size
	}
	return used
}

func (m *module) uploadStorageFull(r *http.Request) bool {
	files, err := m.media.List(r.Context())
	if err != nil {
		logger.LogRequestError(r, err)
		return false
	}
	return fileStorageUsed(files) >= m.fileStorageLimit()
}

type uploadQuotaError struct{ remaining, limit int64 }

func (e uploadQuotaError) Error() string {
	return fmt.Sprintf("Upload storage has %s of %s available. Reuse an existing upload or free up space before uploading.",
		fileStorageSizeLabel(e.remaining), fileStorageSizeLabel(e.limit))
}

// checkUploadQuota accounts for all stored uploads. The caller holds mediaMu
// exclusively from the check until publication so another upload cannot use the same space.
func (m *module) checkUploadQuota(ctx context.Context, id string, size int64) (full bool, err error) {
	files, err := m.media.List(ctx)
	if err != nil {
		return false, err
	}
	replacing := false
	for _, file := range files {
		if file.ID == id {
			size -= file.Size
			replacing = true
			break
		}
	}
	limit := m.fileStorageLimit()
	remaining := limit - fileStorageUsed(files)
	if size > max(0, remaining) || remaining <= 0 && !replacing {
		return remaining <= 0, uploadQuotaError{remaining: max(0, remaining), limit: limit}
	}
	return size >= remaining, nil
}

func reportFullUploadStorage(w http.ResponseWriter, full bool) {
	if full {
		w.Header().Set("Upload-Storage-Full", "true")
	}
}

// mediaPage separates unused uploads from those retained only by history.
type mediaPage struct {
	Files   []mediaFile
	History []historicalMedia
	Message string
}

// historicalMedia requires an individual confirmation, never bulk cleanup.
type historicalMedia struct {
	mediaFile
	History []mediaRevision
}

// unusedMedia lists candidates without deleting anything or changing image visibility.
func (m *module) unusedMedia(w http.ResponseWriter, r *http.Request) {
	m.renderMedia(w, r, "", http.StatusOK)
}

// renderMedia recomputes candidates after an action so stale links never imply safety.
func (m *module) renderMedia(w http.ResponseWriter, r *http.Request, message string, status int) {
	data, err := m.mediaCandidates(r.Context())
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	data.Message = message
	page := m.views["media"].Content(r, data)
	page.Title, page.ResponseStatusCode = "Media cleanup", status
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display unused media.", err)
	}
}

// unusedMediaFiles supplies candidates for listing or confirmation, not deletion authority.
func (m *module) unusedMediaFiles(ctx context.Context) ([]mediaFile, error) {
	data, err := m.mediaCandidates(ctx)
	return data.Files, err
}

// mediaCandidates separates unreferenced files from files used only by history.
func (m *module) mediaCandidates(ctx context.Context) (mediaPage, error) {
	used, err := m.mediaReferences.ReferencedMedia(ctx)
	if err != nil {
		return mediaPage{}, err
	}
	files, err := m.media.List(ctx)
	if err != nil {
		return mediaPage{}, err
	}
	var data mediaPage
	for _, file := range files {
		usage := used[file.ID]
		if usage.Current {
			continue
		}
		if len(usage.History) > 0 {
			data.History = append(data.History, historicalMedia{mediaFile: file, History: usage.History})
		} else {
			data.Files = append(data.Files, file)
		}
	}
	return data, nil
}

// confirmMediaDelete shows the image and requires an explicit destructive submission.
func (m *module) confirmMediaDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	image, err := m.openMedia(r.Context(), id)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	image.Content.Close()
	used, err := m.mediaReferences.ReferencedMedia(r.Context(), id)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if used[id].Current {
		m.renderMedia(w, r, "This upload is now used by saved content and cannot be deleted.", http.StatusConflict)
		return
	}
	page := m.views["mediaDelete"].Content(r, historicalMedia{mediaFile: mediaFile{ID: id, Modified: image.Modified}, History: used[id].History})
	page.Title = "Delete upload"
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this upload.", err)
	}
}

// deleteMedia rechecks references while saves and uploads are excluded. A failed
// check never deletes a file. Removal affects only the selected upload, not backups.
func (m *module) deleteMedia(w http.ResponseWriter, r *http.Request) {
	if err := form.Parse(r); err != nil {
		m.renderMedia(w, r, err.Message, err.StatusCode)
		return
	}
	version, err := strconv.ParseInt(r.PostForm.Get("version"), 10, 64)
	if err != nil {
		m.renderMedia(w, r, "Reload the cleanup page before deleting an upload.", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	err = m.removeMedia(r.Context(), id, version, r.PostForm.Get("deleteHistory") == "true")
	switch {
	case errors.Is(err, errMediaUsed):
		m.renderMedia(w, r, "This upload is now used by saved content and cannot be deleted.", http.StatusConflict)
	case errors.Is(err, errMediaHistory):
		m.renderMedia(w, r, "This upload is used by saved versions. Review its history references and confirm deletion.", http.StatusConflict)
	case errors.Is(err, errMediaChanged):
		m.renderMedia(w, r, "This upload was uploaded again. Review it before deleting.", http.StatusConflict)
	case err != nil:
		m.storageError(w, r, err)
	default:
		util.RedirectToURL(w, r, "/media/unused")
	}
}

var errMediaUsed = errors.New("image is referenced by saved content")
var errMediaHistory = errors.New("image is referenced by saved versions")

// removeMedia owns the check-and-remove boundary. Current content is always protected.
func (m *module) removeMedia(ctx context.Context, id string, version int64, deleteHistory bool) error {
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	used, err := m.mediaReferences.ReferencedMedia(ctx, id)
	if err != nil {
		return err
	}
	if used[id].Current {
		return errMediaUsed
	}
	if len(used[id].History) > 0 && !deleteHistory {
		return errMediaHistory
	}
	return m.media.Remove(ctx, id, version)
}

var errMissingMedia = errors.New("An uploaded image or file is no longer available. Upload it again or remove its reference before saving.")

// checkMediaReferences rejects stale editor references after cleanup. The caller
// must hold mediaMu until the content is saved. External images are not fetched.
func (m *module) checkMediaReferences(ctx context.Context, references []string) error {
	missing, err := m.missingMedia(ctx, references)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return errMissingMedia
	}
	return nil
}

// missingMedia checks local upload references without fetching external images.
// Storage failures are errors, not evidence that an image was deleted.
func (m *module) missingMedia(ctx context.Context, references []string) (map[string]bool, error) {
	missing := make(map[string]bool)
	for _, reference := range references {
		id := referencedMediaID(reference)
		if id == "" {
			continue
		}
		normalized := media.ReferenceURL(reference, "/")
		local := m.mediaLookupReferences(id)
		if !slices.Contains(local, normalized) {
			continue
		}
		image, err := m.openMedia(ctx, id)
		if errors.Is(err, errNotFound) {
			missing[normalized] = true
			continue
		}
		if err != nil {
			return nil, err
		}
		image.Content.Close()
	}
	return missing, ctx.Err()
}
