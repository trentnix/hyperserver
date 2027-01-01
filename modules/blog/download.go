package blog

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

// imageFiles keeps file attachments out of every existing image chooser.
func (m *module) imageFiles(ctx context.Context) ([]mediaFile, error) {
	files, err := m.media.List(ctx)
	return slices.DeleteFunc(files, func(f mediaFile) bool { return !media.ValidImageID(f.ID) }), err
}

// openMedia gives reference validation and cleanup one closeable representation.
func (m *module) openMedia(ctx context.Context, id string) (storedMedia, error) {
	if !media.ValidDownloadID(id) {
		return m.images.Open(ctx, id)
	}
	file, err := m.downloads.Open(ctx, id)
	if err != nil {
		return storedMedia{}, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return storedMedia{}, err
	}
	return storedMedia{Content: file, MediaType: media.DownloadType(id), Modified: info.ModTime(), Digest: id[:64]}, nil
}

// download authorizes before evaluating ranges or cache validators. A saved
// historical reference retains bytes but never makes those bytes public.
func (m *module) download(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	preview := r.URL.Query().Get("preview") == "1"
	if !media.ValidDownloadID(id) || preview && media.DownloadType(id) != "application/pdf" && media.DownloadType(id) != "audio/mpeg" {
		m.storageError(w, r, errNotFound)
		return
	}
	permission := m.requestRole(r)
	allowed := permission == roleAdmin
	public := false
	var err error
	if !allowed {
		public, err = m.publicMedia(r.Context(), id)
		allowed = public
	}
	if err == nil && !allowed && permission == rolePoster {
		allowed, err = m.privateMediaForWriter(r.Context(), id, user.GetUserFromContext(r.Context()).ID)
	}
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if !allowed {
		m.storageError(w, r, errNotFound)
		return
	}
	metadata, err := m.mediaMetadata.GetMediaMetadata(r.Context(), id)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	file, err := m.downloads.Open(r.Context(), id)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	name := uploadFilename(metadata.Filename)
	if name == "" {
		name = id
	}
	disposition := "attachment"
	if preview {
		disposition = "inline"
	}
	if preview && media.DownloadType(id) == "application/pdf" {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	}
	w.Header().Set("Content-Type", media.DownloadType(id))
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", strconv.Quote(id[:64]))
	if public {
		w.Header().Set("Cache-Control", "public, no-cache")
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// mediaActor preserves the JSON contract when a fetch upload or picker loses
// its session. No redirect can replace the author's unsaved form.
func (m *module) mediaActor(w http.ResponseWriter, r *http.Request) (*user.User, role, bool) {
	return m.mediaActorWithFeedback(w, r, func(status int, code, message string) {
		writeMediaError(w, r, status, code, message)
	})
}

func writeMediaError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	data := map[string]string{"error": message}
	if code != "" {
		data["code"] = code
	}
	writeJSON(w, r, status, data)
}

func (m *module) mediaActorWithFeedback(w http.ResponseWriter, r *http.Request, fail func(status int, code, message string)) (*user.User, role, bool) {
	w.Header().Set("Cache-Control", "no-store")
	account := user.GetUserFromContext(r.Context())
	if account == nil {
		fail(http.StatusUnauthorized, "authentication_required", "Sign in again to add files or link previews.")
		return nil, "", false
	}
	permission, err := m.access.Role(r.Context(), account)
	if err != nil {
		logger.LogRequestError(r, err)
		fail(http.StatusServiceUnavailable, "", "Unable to check your site access. Try again shortly.")
		return nil, "", false
	}
	if !permission.valid() {
		code, message := "access_denied", "This account cannot add files or link previews."
		if account.NeedsVerification() {
			code, message = "verification_required", "Verify your email before adding files or link previews."
		}
		fail(http.StatusForbidden, code, message)
		return nil, "", false
	}
	return account, permission, true
}

type fileUploadFeedback struct {
	Entry         components.Download
	Feedback      editorFeedback
	Message       string
	Verify, Retry bool
}

func (m *module) uploadDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", htmx.HeaderRequest)
	fragment := htmx.IsHtmxRequest(r)
	respond := func(status int, code, message string) {
		if !fragment {
			writeMediaError(w, r, status, code, message)
			return
		}
		data := fileUploadFeedback{Feedback: editorFeedback{Error: message}, Verify: code == "verification_required"}
		if code == "authentication_required" {
			data.Feedback.SignInURL = loginURL
		}
		data.Retry = data.Verify || data.Feedback.SignInURL != "" || status == http.StatusTooManyRequests || status >= 500
		m.writeEditorPartial(w, r, "fileUploadFeedback", status, data)
	}
	account, permission, ok := m.mediaActorWithFeedback(w, r, respond)
	if !ok {
		return
	}
	var extension string
	switch r.URL.Query().Get("kind") {
	case "pdf":
		extension = ".pdf"
	case "mp3":
		extension = ".mp3"
	case "":
		if fragment {
			respond(http.StatusBadRequest, "", "Choose a PDF or MP3 to upload.")
			return
		}
	default:
		respond(http.StatusBadRequest, "", "Choose a PDF or MP3 to upload.")
		return
	}
	if !m.downloadUploadMu.TryLock() {
		respond(http.StatusTooManyRequests, "", "Another file is uploading. Try again shortly.")
		return
	}
	defer m.downloadUploadMu.Unlock()
	entry, status, err := m.storeDownload(w, r, account.ID, permission, extension)
	if err != nil {
		respond(status, "", err.Error())
		return
	}
	if fragment {
		message := "MP3 uploaded."
		if extension == ".pdf" {
			message = "PDF ready. Save to apply changes."
		}
		m.writeEditorPartial(w, r, "fileUploadFeedback", http.StatusOK, fileUploadFeedback{Entry: entry, Message: message})
		return
	}
	writeJSON(w, r, http.StatusOK, entry)
}

func (m *module) storeDownload(w http.ResponseWriter, r *http.Request, accountID string, permission role, requiredExtension string) (components.Download, int, error) {
	failed := func(err error) (components.Download, int, error) {
		logger.LogRequestError(r, err)
		return components.Download{}, http.StatusInternalServerError, errors.New("Unable to save the file. Retry the upload.")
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
		return components.Download{}, status, errors.New("Unable to read the file upload. Choose a file of at most 32 MiB.")
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["file"]
	if len(files) != 1 || len(r.MultipartForm.File) != 1 || files[0].Size > media.MaxDownloadBytes {
		return components.Download{}, http.StatusUnprocessableEntity, writing.Error("Choose one PDF, ZIP, text, or MP3 file of at most 32 MiB.")
	}
	if requiredExtension != "" && !strings.HasSuffix(strings.ToLower(files[0].Filename), requiredExtension) {
		message := "Choose an MP3 file."
		if requiredExtension == ".pdf" {
			message = "Choose a PDF file."
		}
		return components.Download{}, http.StatusUnprocessableEntity, writing.Error(message)
	}
	file, err := files[0].Open()
	if err != nil {
		return failed(err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, media.MaxDownloadBytes+1))
	if err != nil {
		return failed(err)
	}
	extension, err := media.ValidateDownload(data, files[0].Filename)
	if err != nil {
		return components.Download{}, http.StatusUnprocessableEntity, err
	}
	id := media.DownloadID(data, extension)
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	metadata, err := m.mediaMetadata.GetMediaMetadata(r.Context(), id)
	if err != nil {
		return failed(err)
	}
	stored, err := m.downloads.Open(r.Context(), id)
	exists := err == nil
	if exists {
		if err := stored.Close(); err != nil {
			return failed(err)
		}
	} else if !errors.Is(err, errNotFound) {
		return failed(err)
	}
	allowed := permission == roleAdmin || metadata.UploadedBy == accountID || metadata.Version == 0 && !exists
	if !allowed {
		allowed, err := m.publicMedia(r.Context(), id)
		if err == nil && !allowed {
			allowed, err = m.privateMediaForWriter(r.Context(), id, accountID)
		}
		if err != nil {
			return failed(err)
		}
		if !allowed {
			return components.Download{}, http.StatusConflict, writing.Error("This file belongs to another account. Ask an admin to add it to your post.")
		}
	}
	size := int64(len(data))
	var storageFull bool
	if !exists {
		var err error
		storageFull, err = m.checkUploadQuota(r.Context(), id, size)
		if err != nil {
			var quota uploadQuotaError
			if errors.As(err, &quota) {
				reportFullUploadStorage(w, storageFull)
				return components.Download{}, http.StatusUnprocessableEntity, err
			}
			return failed(err)
		}
	}
	name := uploadFilename(files[0].Filename)
	if err := m.mediaMetadata.RememberMedia(r.Context(), id, mediaMetadata{Filename: name, UploadedBy: accountID, ContentType: media.DownloadType(id), SizeBytes: &size, Checksum: id[:64]}); err != nil {
		return failed(err)
	}
	if !exists {
		if _, err := m.downloads.Put(r.Context(), data, extension); err != nil {
			return failed(err)
		}
		reportFullUploadStorage(w, storageFull)
	}
	if err := m.mediaMetadata.RecordMediaUpload(r.Context(), id, time.Now()); err != nil {
		return failed(err)
	}
	if metadata.Filename != "" {
		name = metadata.Filename
	}
	return components.Download{ID: id, Label: name, Size: size}, http.StatusOK, nil
}

func (m *module) canReadDownload(ctx context.Context, id, accountID string, permission role) (bool, error) {
	if permission == roleAdmin {
		return true, nil
	}
	allowed, err := m.privateMediaForWriter(ctx, id, accountID)
	if err != nil || allowed {
		return allowed, err
	}
	return m.publicMedia(ctx, id)
}
