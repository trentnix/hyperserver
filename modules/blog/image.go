package blog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/imaging"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

const maxImageBytes = 8 * 1024 * 1024

// previewImageField supplies content-specific copy to the shared editor picker.
type previewImageField struct {
	InputID, Value, URL, DefaultURL string
	Description, Help               string
	Optional                        bool
	NoLibrary                       bool
}

// imageUpload groups the original and generated copies stored as one upload.
type imageUpload = imaging.Result

// prepareImage applies blog limits and translates processing failures into editor messages.
func prepareImage(ctx context.Context, data []byte) (imageUpload, error) {
	upload, err := imaging.Process(ctx, data, imaging.Options{
		MaxBytes: maxImageBytes, MaxPixels: 20_000_000,
		DisplaySize: 2048, ThumbnailSize: 480, JPEGQuality: 85,
	})
	switch {
	case errors.Is(err, imaging.ErrByteLimit):
		err = errors.New("Choose an image of at most 8 MiB.")
	case errors.Is(err, imaging.ErrPixelLimit):
		err = errors.New("Images must contain at most 20 million pixels.")
	case errors.Is(err, imaging.ErrFormat):
		err = errors.New("Choose a valid PNG, JPEG, or GIF.")
	case errors.Is(err, imaging.ErrInvalidImage):
		err = errors.New("The image is incomplete or damaged.")
	case errors.Is(err, imaging.ErrOrientation):
		err = errors.New("Unable to read image orientation. Export the image without metadata and try again.")
	case errors.Is(err, imaging.ErrAnimation):
		err = errors.New("Animated PNGs are not supported. Use an animated GIF instead.")
	}
	return upload, err
}

type imageUploadFeedback struct {
	ID            string
	Feedback      editorFeedback
	Verify, Retry bool
}

// upload accepts the same image field from the HTMX picker and JSON clients.
func (m *module) upload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", htmx.HeaderRequest)
	fragment := htmx.IsHtmxRequest(r)
	fail := func(status int, code, message string) {
		if !fragment {
			writeMediaError(w, r, status, code, message)
			return
		}
		data := imageUploadFeedback{Feedback: editorFeedback{Error: message}, Verify: code == "verification_required"}
		if code == "authentication_required" {
			data.Feedback.SignInURL = loginURL
		}
		data.Retry = data.Verify || data.Feedback.SignInURL != "" || status == http.StatusTooManyRequests || status >= 500
		m.writeEditorPartial(w, r, "imageUploadFeedback", status, data)
	}
	account := user.GetUserFromContext(r.Context())
	if account == nil {
		fail(http.StatusUnauthorized, "authentication_required", "You're signed out. Sign in again to upload this image.")
		return
	}
	permission, err := m.access.Role(r.Context(), account)
	if err != nil {
		logger.LogRequestError(r, err)
		fail(http.StatusServiceUnavailable, "", "Unable to check your site access. Try again shortly.")
		return
	}
	if !permission.valid() {
		code, message := "access_denied", "This account cannot upload images. Ask an admin to check your site access."
		if account.NeedsVerification() {
			code, message = "verification_required", "Verify your email before uploading images."
		}
		fail(http.StatusForbidden, code, message)
		return
	}
	id, status, err := m.storeUpload(w, r, permission)
	if err != nil {
		fail(status, "", err.Error())
		return
	}
	if fragment {
		m.writeEditorPartial(w, r, "imageUploadFeedback", http.StatusOK, imageUploadFeedback{ID: id})
		return
	}
	// EasyMDE's upload contract requires 200, not 201.
	writeJSON(w, r, http.StatusOK, map[string]any{"data": map[string]string{"filePath": "/images/" + id}})
}

// uploadMedia supports ordinary and HTMX forms without exposing the editor's JSON API.
func (m *module) uploadMedia(w http.ResponseWriter, r *http.Request) {
	id, status, err := m.storeUpload(w, r, roleAdmin)
	if err == nil {
		redirectToMediaDetail(w, r, id, "Image uploaded. Labels and tags are optional.")
		return
	}
	data := formErrorMessage{Error: err.Error()}
	if status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity {
		data.ErrorFields = "image"
	}
	page := m.views["mediaUploadError"].Content(r, data)
	page.Title, page.ResponseStatusCode = "Upload image", status
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display the upload error.", err)
	}
}

// storeUpload bounds processing and stores the image and its browsing metadata.
// Returned errors are safe to display. Storage details are logged here.
func (m *module) storeUpload(w http.ResponseWriter, r *http.Request, permission role) (string, int, error) {
	account := user.GetUserFromContext(r.Context())
	if account == nil || !permission.valid() {
		return "", http.StatusForbidden, errors.New("You don't have permission to upload images.")
	}
	select {
	case m.imageProcessing <- struct{}{}:
		defer func() { <-m.imageProcessing }()
	default:
		w.Header().Set("Retry-After", "1")
		return "", http.StatusTooManyRequests, errors.New("Another image is being processed. Try again shortly.")
	}

	if err := r.ParseMultipartForm(1024 * 1024); err != nil {
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		status := http.StatusBadRequest
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			status = http.StatusRequestEntityTooLarge
		}
		return "", status, errors.New("Unable to read the image upload.")
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["image"]
	if len(files) != 1 || len(r.MultipartForm.File) != 1 || files[0].Size > maxImageBytes {
		return "", http.StatusUnprocessableEntity, errors.New("Choose one PNG, JPEG, or GIF of at most 8 MiB.")
	}
	file, err := files[0].Open()
	if err != nil {
		return "", http.StatusBadRequest, errors.New("Unable to open the image.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxImageBytes+1))
	if err != nil || len(data) > maxImageBytes {
		return "", http.StatusUnprocessableEntity, errors.New("Unable to read the image, or it exceeds 8 MiB.")
	}
	return m.storeImageData(r.Context(), w, data, files[0].Filename, permission)
}

// Callers hold an imageProcessing slot while decoding and storing image bytes.
func (m *module) storeImageData(ctx context.Context, w http.ResponseWriter, data []byte, filename string, permission role) (string, int, error) {
	account := user.GetUserFromContext(ctx)
	if account == nil || !permission.valid() {
		return "", http.StatusForbidden, errors.New("You don't have permission to upload images.")
	}
	upload, err := prepareImage(ctx, data)
	if err != nil {
		return "", http.StatusUnprocessableEntity, err
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	id := imageUploadID(upload)
	if permission == rolePoster {
		metadata, err := m.mediaMetadata.GetMediaMetadata(ctx, id)
		allowed := err == nil && metadata.UploadedBy == account.ID
		if err == nil && metadata.Version == 0 {
			// Missing metadata alone does not prove a legacy image is new.
			var existing storedMedia
			existing, err = m.images.Open(ctx, id)
			if errors.Is(err, errNotFound) {
				allowed, err = true, nil
			} else if err == nil {
				existing.Content.Close()
			}
		}
		if err == nil && !allowed {
			allowed, err = m.publicMedia(ctx, id)
		}
		if err == nil && !allowed {
			allowed, err = m.privateMediaForWriter(ctx, id, account.ID)
		}
		if err != nil {
			if log := logger.Get(ctx); log != nil {
				log.ErrorContext(ctx, "Unable to store image", "error", err)
			}
			return "", http.StatusInternalServerError, errors.New("Unable to check image access. Retry the upload.")
		}
		if !allowed {
			return "", http.StatusConflict, errors.New("This image is already stored privately under another account. Ask an admin to make it available in your post.")
		}
	}
	size := int64(len(upload.Original))
	metadata := mediaMetadata{
		Filename: uploadFilename(filename), UploadedBy: account.ID,
		ContentType: upload.MediaType, Checksum: id[:64], SizeBytes: &size,
	}
	var storageFull bool
	storedID, err := m.images.Put(ctx, upload, func(bundleSize int64) error {
		var err error
		storageFull, err = m.checkUploadQuota(ctx, id, bundleSize)
		if err != nil {
			return err
		}
		// Reserve ownership before publishing the bundle.
		return m.mediaMetadata.RememberMedia(ctx, id, metadata)
	})
	if err != nil {
		var quota uploadQuotaError
		if errors.As(err, &quota) {
			reportFullUploadStorage(w, storageFull)
			return "", http.StatusUnprocessableEntity, err
		}
		if log := logger.Get(ctx); log != nil {
			log.ErrorContext(ctx, "Unable to store image", "error", err)
		}
		return "", http.StatusInternalServerError, errors.New("Unable to save the image. Retry the upload.")
	}
	reportFullUploadStorage(w, storageFull)
	if err := m.mediaMetadata.RecordMediaUpload(ctx, storedID, time.Now()); err != nil {
		if log := logger.Get(ctx); log != nil {
			log.ErrorContext(ctx, "Unable to store image", "error", err)
		}
		return "", http.StatusInternalServerError, errors.New("Unable to save the image details. Retry the upload.")
	}
	return storedID, http.StatusOK, nil
}

// image checks visibility before serving bytes or conditional responses. Private
// uploads require an administrator or their post owner. Public responses must revalidate their access.
func (m *module) image(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	variant := imageVariant(r.URL.Query().Get("variant"))
	if variant == "" {
		variant = displayImage
	}
	if variant != displayImage && variant != thumbnailImage && variant != originalImage {
		m.storageError(w, r, errNotFound)
		return
	}
	permission := m.requestRole(r)
	privateAccess := permission == roleAdmin
	public := false
	var err error
	if !privateAccess && variant != originalImage {
		public, err = m.publicMedia(r.Context(), r.PathValue("id"))
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	if !public && permission == rolePoster {
		accountID := user.GetUserFromContext(r.Context()).ID
		if variant == originalImage {
			privateAccess, err = m.ownsMedia(r.Context(), r.PathValue("id"), accountID)
		} else {
			privateAccess, err = m.privateMediaForWriter(r.Context(), r.PathValue("id"), accountID)
		}
		if err != nil {
			m.storageError(w, r, err)
			return
		}
	}
	if !public && !privateAccess {
		m.storageError(w, r, errNotFound)
		return
	}
	stored, err := m.images.OpenVariant(r.Context(), r.PathValue("id"), variant)
	if err != nil {
		if errors.Is(err, errImageNotOptimized) {
			err = errNotFound
		}
		m.storageError(w, r, err)
		return
	}
	defer stored.Content.Close()
	w.Header().Set("Content-Type", stored.MediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if variant == originalImage {
		w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("id")+`"`)
	}
	if !privateAccess {
		w.Header().Set("Cache-Control", "public, no-cache")
	}
	w.Header().Set("ETag", strconv.Quote(stored.Digest))
	// Regeneration preserves the upload date, not the generated bytes. Validate
	// generated copies by digest only so an old date cannot hide a new copy.
	var modified time.Time
	if variant == originalImage {
		modified = stored.Modified
	}
	http.ServeContent(w, r, "", modified, stored.Content)
}

// writeJSON sends an editor response and logs encoding or write failures.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		logger.LogRequestError(r, err)
	}
}
