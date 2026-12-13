package blog

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/pkg/services/user"
)

func uploadTestDownload(t *testing.T, h *harness, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	return uploadTestFile(t, h, name, data, "", false)
}

func uploadTestFile(t *testing.T, h *harness, name string, data []byte, kind string, fragment bool) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	requestURL := "https://blog.example/post/files/upload"
	if kind != "" {
		requestURL += "?kind=" + url.QueryEscape(kind)
	}
	r := httptest.NewRequest("POST", requestURL, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	if fragment {
		r.Header.Set("HX-Request", "true")
	}
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	return w
}

func TestSingleFileUploadFeedback(t *testing.T) {
	h := newHarness(t)
	pdf := []byte("%PDF-1.4\n%%EOF")
	check := func(name string, data []byte, kind string, status int, want ...string) {
		t.Helper()
		response := uploadTestFile(t, h, name, data, kind, true)
		requireStatus(t, response, status)
		body := response.Body.String()
		if response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Header().Get("Vary"), "HX-Request") ||
			!strings.HasPrefix(response.Header().Get("Content-Type"), "text/html") || !strings.HasPrefix(body, "<div data-file-upload-result") {
			t.Fatalf("expected uncached HTML feedback, got %v: %s", response.Header(), body)
		}
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Fatalf("missing %q in %s", text, body)
			}
		}
		if status != http.StatusOK && strings.Contains(body, "data-uploaded-file") {
			t.Fatalf("an error cannot confirm an upload: %s", body)
		}
	}
	check("guide.pdf", pdf, "pdf", http.StatusUnauthorized, `href="/login" target="_blank"`, "Retry upload")
	h.register(t)
	h.login(t)
	check("guide.pdf", pdf, "pdf", http.StatusForbidden, `href="/auth/request/verify" target="_blank"`, "Retry upload")
	h.verify(t)
	check("guide.txt", []byte("text"), "pdf", http.StatusUnprocessableEntity, "Choose a PDF file.")
	check("guide.pdf", pdf, "mp3", http.StatusUnprocessableEntity, "Choose an MP3 file.")
	check("guide.pdf", pdf, "", http.StatusBadRequest, "Choose a PDF or MP3")
	if files, err := h.blog.media.List(t.Context()); err != nil || len(files) != 0 {
		t.Fatalf("rejected uploads must not be stored: %v, %v", files, err)
	}
	check("guide & notes.pdf", pdf, "pdf", http.StatusOK, `data-label="guide &amp; notes.pdf"`, "PDF ready.")
	legacy := uploadTestFile(t, h, "guide.txt", []byte("plain text"), "", false)
	requireStatus(t, legacy, http.StatusOK)
	var entry postDownload
	if err := json.Unmarshal(legacy.Body.Bytes(), &entry); err != nil || entry.Label != "guide.txt" {
		t.Fatalf("batch uploads must still return JSON: %s (%v)", legacy.Body.String(), err)
	}
}

func testDownload(t *testing.T, h *harness, name, data string) postDownload {
	t.Helper()
	w := uploadTestDownload(t, h, name, []byte(data))
	requireStatus(t, w, http.StatusOK)
	var entry postDownload
	if err := json.Unmarshal(w.Body.Bytes(), &entry); err != nil || !validDownloadID(entry.ID) {
		t.Fatal("invalid upload", w.Body.String(), err)
	}
	return entry
}

func downloadSource(t *testing.T, entries ...postDownload) string {
	t.Helper()
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDownloadValidation(t *testing.T) {
	var zipped bytes.Buffer
	archive := zip.NewWriter(&zipped)
	part, _ := archive.Create("../not-extracted.txt")
	part.Write([]byte("archive contents"))
	archive.Close()
	for _, tc := range []struct {
		name  string
		data  []byte
		valid bool
	}{
		{"notes.txt", []byte("Plain text\nwith Unicode: café"), true},
		{"empty.txt", nil, true},
		{"guide.PDF", []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n"), true},
		{"archive.zip", zipped.Bytes(), true},
		{"script.txt", []byte("<html><script>alert(1)</script>"), false},
		{"binary.txt", []byte{0, 1, 2}, false},
		{"invalid.txt", []byte{255}, false},
		{"notes.pdf", []byte("renaming text does not make a PDF"), false},
		{"broken.pdf", []byte("%PDF-1.7\n"), false},
		{"broken.zip", []byte("PK\x03\x04"), false},
		{"notes.html", []byte("plain text"), false},
		{"large.txt", bytes.Repeat([]byte("x"), maxDownloadBytes+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extension, err := validateDownload(tc.data, tc.name)
			if (err == nil) != tc.valid {
				t.Fatalf("extension %q, error %v", extension, err)
			}
		})
	}
}

func TestDownloadStore(t *testing.T) {
	images, err := openImageStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer images.Close()
	store, err := openDownloadStore(images.root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.root.Close()
	data := []byte("immutable file")
	id, err := store.Put(t.Context(), data, ".txt")
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := file.Stat()
	got, _ := io.ReadAll(file)
	file.Close()
	if !bytes.Equal(got, data) {
		t.Fatal("file changed")
	}
	if _, err := store.Put(t.Context(), data, ".txt"); err != nil {
		t.Fatal(err)
	}
	files, err := store.List(t.Context())
	if err != nil || len(files) != 1 || !files[0].Modified.Equal(info.ModTime()) {
		t.Fatal("duplicate upload changed identity or date", files, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.Put(ctx, []byte("canceled"), ".txt"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, id := range []string{"../file.txt", strings.Repeat("A", 64) + ".pdf", strings.Repeat("a", 64) + ".txt/other.pdf", strings.Repeat("a", 64) + ".extra.pdf"} {
		if _, err := store.Open(t.Context(), id); !errors.Is(err, errNotFound) {
			t.Fatal("unsafe ID", id, err)
		}
	}
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	link := strings.Repeat("b", 64) + ".txt"
	if err := store.root.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(t.Context(), link); !errors.Is(err, errNotFound) {
		t.Fatal("symlink opened", err)
	}
	files, err = store.List(t.Context())
	if err != nil || len(files) != 1 {
		t.Fatal("symlink listed", files, err)
	}
}

func TestDownloadLifecycle(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := newHarness(t)
			h.register(t)
			h.verify(t)
			h.login(t)
			entry := testDownload(t, h, "Guide résumé.txt", "A downloadable guide with Unicode.")
			path := "/files/" + entry.ID
			public := func(method string, headers map[string]string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, "https://blog.example"+path, nil)
				for k, v := range headers {
					r.Header.Set(k, v)
				}
				w := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(w, r)
				return w
			}
			private := func() {
				for _, method := range []string{"GET", "HEAD"} {
					for _, headers := range []map[string]string{nil, {"Range": "bytes=0-2"}, {"If-None-Match": "*"}, {"If-Modified-Since": "Wed, 21 Oct 2099 07:28:00 GMT"}} {
						w := public(method, headers)
						requireStatus(t, w, http.StatusNotFound)
						if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
							t.Fatal("private cache validators", w.Header())
						}
					}
				}
			}
			private()
			admin := h.request("GET", path, nil, false)
			requireStatus(t, admin, http.StatusOK)
			kind, params, err := mime.ParseMediaType(admin.Header().Get("Content-Disposition"))
			if err != nil || kind != "attachment" || params["filename"] != entry.Label || admin.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("unsafe attachment", admin.Header(), err)
			}
			photo := mediaUpload(t, h.blog, "album with downloads")
			album := "![Keep photo](/images/" + photo.ID + ")"
			fields := url.Values{"title": {"Files and photos"}, "slug": {"files-and-photos"}, "content": {""}, "album": {album}, "downloads": {downloadSource(t, entry)}}
			w := h.request("POST", "/post", fields, hx)
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, w, status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "files-and-photos", true)
			if err != nil {
				t.Fatal(err)
			}
			private()
			usage, err := h.blog.mediaReferences.ReferencedMedia(t.Context(), entry.ID, photo.ID)
			if err != nil || !usage[entry.ID].Current || !usage[photo.ID].Current {
				t.Fatal("references missing", usage, err)
			}
			editor := h.request("GET", "/post/update/"+post.ID, nil, false).Body.String()
			if strings.Contains(editor, "```post-components") || !strings.Contains(editor, "Keep photo") || !strings.Contains(editor, "Guide résumé.txt") {
				t.Fatal("components not editable separately")
			}
			post, err = setPostPublication(h.blog.posts, t.Context(), post.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			get := public("GET", nil)
			requireStatus(t, get, http.StatusOK)
			if get.Header().Get("Cache-Control") != "public, no-cache" || get.Body.String() != "A downloadable guide with Unicode." {
				t.Fatal("public file missing")
			}
			requireStatus(t, public("GET", map[string]string{"If-None-Match": get.Header().Get("ETag")}), http.StatusNotModified)
			rangeResult := public("GET", map[string]string{"Range": "bytes=2-8"})
			requireStatus(t, rangeResult, http.StatusPartialContent)
			if rangeResult.Body.String() != "downloa" {
				t.Fatal("wrong range", rangeResult.Body.String())
			}
			head := public("HEAD", nil)
			requireStatus(t, head, http.StatusOK)
			if head.Body.Len() != 0 || head.Header().Get("Content-Length") == "" {
				t.Fatal("HEAD failed")
			}
			for _, partial := range []bool{false, true} {
				page := h.request("GET", "/post/s/files-and-photos", nil, partial)
				requireStatus(t, page, http.StatusOK)
				if !strings.Contains(page.Body.String(), `class="file-downloads"`) || !strings.Contains(page.Body.String(), `data-album-photo`) {
					t.Fatal("components not rendered")
				}
			}
			if err := h.blog.removeMedia(t.Context(), entry.ID, time.Now().UnixNano(), true); !errors.Is(err, errMediaUsed) {
				t.Fatal(err)
			}
			post.Markdown = "No attachments now"
			if _, err = h.blog.persistPost(t.Context(), post); err != nil {
				t.Fatal(err)
			}
			private()
			usage, err = h.blog.mediaReferences.ReferencedMedia(t.Context(), entry.ID)
			if err != nil || usage[entry.ID].Current || len(usage[entry.ID].History) == 0 {
				t.Fatal("history reference missing", usage, err)
			}
			file, err := h.blog.downloads.Open(t.Context(), entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			info, _ := file.Stat()
			file.Close()
			if err = h.blog.removeMedia(t.Context(), entry.ID, info.ModTime().UnixNano(), false); !errors.Is(err, errMediaHistory) {
				t.Fatal(err)
			}
			requireStatus(t, h.request("GET", "/media/delete/"+entry.ID, nil, false), http.StatusOK)
			if err = h.blog.removeMedia(t.Context(), entry.ID, info.ModTime().UnixNano(), true); err != nil {
				t.Fatal(err)
			}
			if _, err = h.blog.persistPost(t.Context(), Post{Title: "Missing file", Markdown: "[download](" + path + ")", Draft: true}); !errors.Is(err, errMissingMedia) {
				t.Fatal("missing download allowed", err)
			}
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil {
				t.Fatal(err)
			}
			history := h.request("GET", "/history/post/"+post.ID+"?revision="+strconv.FormatInt(versions[len(versions)-1].ID, 10), nil, false)
			requireStatus(t, history, http.StatusOK)
			if !strings.Contains(history.Body.String(), `aria-disabled="true"`) || !strings.Contains(history.Body.String(), "File deleted") {
				t.Fatal("history does not identify a deleted attachment")
			}
		})
	}
}

func TestDownloadStorageLimit(t *testing.T) {
	h := usersHarness(t)
	store := h.blog.downloads.(*fileDownloadStore)
	id := strings.Repeat("c", 64) + ".txt"
	file, err := store.root.OpenFile(id, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(h.blog.fileStorageLimit()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	file.Close()
	w := uploadTestDownload(t, h, "over-quota.txt", []byte("one more file"))
	requireStatus(t, w, http.StatusUnprocessableEntity)
	if !strings.Contains(w.Body.String(), "1 GiB") {
		t.Fatal("storage limit not explained")
	}
	metadata, err := h.blog.mediaMetadata.GetMediaMetadata(t.Context(), downloadID([]byte("one more file"), ".txt"))
	if err != nil || metadata.Version != 0 {
		t.Fatal("rejected upload reserved metadata", metadata, err)
	}
	if err := store.root.Remove(id); err != nil {
		t.Fatal(err)
	}
	// Existing bytes without ownership metadata cannot be claimed by a Poster.
	data := []byte("unowned file bytes")
	if _, err := store.Put(t.Context(), data, ".txt"); err != nil {
		t.Fatal(err)
	}
	registeredPoster(t, h)
	requireStatus(t, uploadTestDownload(t, h, "unowned.txt", data), http.StatusConflict)
}

func TestConfiguredFileStorageLimit(t *testing.T) {
	h := usersHarness(t)
	h.blog.settings.FileStorageLimitMiB = 2
	for _, path := range []string{"/post/create", "/pages/create"} {
		w := h.request(http.MethodGet, path, nil, false)
		requireStatus(t, w, http.StatusOK)
		if strings.Count(w.Body.String(), "Shared upload limit is 2 MiB.") != 3 {
			t.Fatalf("downloads, PDFs, and audio must show the configured limit on %s", path)
		}
	}
	assertUsage := func(want, class string, full bool) {
		t.Helper()
		w := h.request(http.MethodGet, "/media", nil, false)
		requireStatus(t, w, http.StatusOK)
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("Media must show %q", want)
		}
		if !strings.Contains(w.Body.String(), `class="`+class+`" data-file-storage`) {
			t.Fatalf("Media storage summary must use %q styling", class)
		}
		controls := `required><button type="submit">Upload image`
		if full {
			controls = `required disabled><button type="submit" disabled>Upload image`
		}
		if !strings.Contains(w.Body.String(), controls) {
			t.Fatalf("unexpected upload controls when storage full is %t", full)
		}
		if strings.Contains(w.Body.String(), "<details open>") != full ||
			strings.Contains(w.Body.String(), `id="library-upload-help" class="form-error">Upload storage is full. Free up space to upload an image.`) != full {
			t.Fatalf("unexpected upload explanation when storage full is %t", full)
		}
	}
	assertUsage("0 B of 2 MiB used · 2 MiB available", "form-hint", false)
	picker := h.request(http.MethodGet, "/media?pick=1", nil, false)
	requireStatus(t, picker, http.StatusOK)
	if strings.Contains(picker.Body.String(), "data-file-storage") {
		t.Fatal("the image picker must omit the file storage summary")
	}
	store := h.blog.downloads.(*fileDownloadStore)
	id := strings.Repeat("c", 64) + ".pdf"
	file, err := store.root.OpenFile(id, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("exact fit")
	err = file.Truncate(h.blog.fileStorageLimit() - int64(len(data)))
	if closeErr := file.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	full := uploadTestDownload(t, h, "exact-fit.txt", data)
	requireStatus(t, full, http.StatusOK)
	if full.Header().Get("Upload-Storage-Full") != "true" {
		t.Fatal("an exact-fit upload must report full storage")
	}
	assertUsage("2 MiB of 2 MiB used · 0 B available", "form-hint", true)
	h.blog.settings.FileStorageLimitMiB = 1
	assertUsage("2 MiB of 1 MiB used · 1 MiB over the limit", "form-error", true)
	requireStatus(t, uploadTestDownload(t, h, "duplicate.txt", data), http.StatusOK)
	w := uploadTestDownload(t, h, "new.txt", []byte("new bytes"))
	requireStatus(t, w, http.StatusUnprocessableEntity)
	if w.Header().Get("Upload-Storage-Full") != "true" {
		t.Fatal("a rejection at the limit must report full storage")
	}
	if !strings.Contains(w.Body.String(), "0 B of 1 MiB available") {
		t.Fatal("the rejection must show the configured limit and available space")
	}
	requireStatus(t, uploadTestDownload(t, h, "empty.txt", nil), http.StatusUnprocessableEntity)
	info, err := store.root.Stat(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.blog.removeMedia(t.Context(), id, info.ModTime().UnixNano(), false); err != nil {
		t.Fatal(err)
	}
	assertUsage("9 B of 1 MiB used", "form-hint", false)
	requireStatus(t, uploadTestDownload(t, h, "new.txt", []byte("new bytes")), http.StatusOK)
	requireStatus(t, uploadTestDownload(t, h, "empty.txt", nil), http.StatusOK)
}

type unreadableDownloadStore struct{ downloadStore }

func (unreadableDownloadStore) Open(context.Context, string) (*os.File, error) {
	return nil, os.ErrPermission
}

func TestDuplicateDownloadMustBeReadable(t *testing.T) {
	h := usersHarness(t)
	const data = "existing bytes"
	testDownload(t, h, "existing.txt", data)
	h.blog.downloads = unreadableDownloadStore{h.blog.downloads}
	requireStatus(t, uploadTestDownload(t, h, "duplicate.txt", []byte(data)), http.StatusInternalServerError)
}

func TestDownloadAccessAndReuse(t *testing.T) {
	h := usersHarness(t)
	entry := testDownload(t, h, "private.txt", "Private administrator file")
	poster := registeredPoster(t, h)
	requireStatus(t, h.request("GET", "/files/"+entry.ID, nil, false), http.StatusNotFound)
	requireStatus(t, uploadTestDownload(t, h, "duplicate.txt", []byte("Private administrator file")), http.StatusConflict)
	listing := h.request("GET", "/post/files/pick", nil, false)
	requireStatus(t, listing, http.StatusOK)
	if strings.Contains(listing.Body.String(), entry.ID) {
		t.Fatal("private library entry exposed")
	}
	ctx := context.WithValue(t.Context(), user.UserContextKey, poster)
	source, err := joinPostComponents("", componentInput{"downloads": downloadSource(t, entry)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.blog.writePost(ctx, Post{Title: "Steal private file", Markdown: source, Draft: true}); err == nil {
		t.Fatal("foreign private file attached")
	}
	p, err := h.blog.persistPost(t.Context(), Post{Title: "Admin file in poster post", AuthorID: poster.ID, Markdown: source, Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(t, h.request("GET", "/files/"+entry.ID, nil, false), http.StatusOK)
	requireStatus(t, uploadTestDownload(t, h, "duplicate.txt", []byte("Private administrator file")), http.StatusOK)
	meta, _ := h.blog.mediaMetadata.GetMediaMetadata(t.Context(), entry.ID)
	if meta.UploadedBy == poster.ID || meta.Filename != "private.txt" {
		t.Fatal("duplicate stole ownership", meta)
	}
	p.Markdown = "Removed from this post"
	if _, err = h.blog.persistPost(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, h.request("GET", "/files/"+entry.ID, nil, false), http.StatusOK)
	listing = h.request("GET", "/post/files/pick", nil, false)
	if !strings.Contains(listing.Body.String(), entry.ID) {
		t.Fatal("history reuse missing")
	}
	other := testDownload(t, h, "poster.txt", "Poster's own file")
	requireStatus(t, h.request("GET", "/files/"+other.ID, nil, false), http.StatusOK)
	metadata, _ := h.blog.mediaMetadata.GetMediaMetadata(t.Context(), other.ID)
	if metadata.UploadedBy != poster.ID {
		t.Fatal("uploader not recorded")
	}
}

func TestDownloadFormValidation(t *testing.T) {
	h := newHarness(t)
	requireStatus(t, uploadTestDownload(t, h, "notes.txt", []byte("private")), http.StatusUnauthorized)
	h.register(t)
	h.verify(t)
	h.login(t)
	entry := testDownload(t, h, "notes.txt", "Real file size")
	for _, hx := range []bool{false, true} {
		for _, source := range []string{"not JSON", downloadSource(t, postDownload{ID: entry.ID, Label: "Keep name", Size: entry.Size + 1}), downloadSource(t, postDownload{ID: strings.Repeat("b", 64) + ".txt", Label: "Missing", Size: 1})} {
			w := h.request("POST", "/post", url.Values{"title": {"Preserve title"}, "content": {"Preserve body"}, "downloads": {source}}, hx)
			requireStatus(t, w, http.StatusUnprocessableEntity)
			if !hx && (!strings.Contains(w.Body.String(), "Preserve title") || !strings.Contains(w.Body.String(), "Preserve body")) {
				t.Fatal("form values lost")
			}
		}
	}
	// Actual content wins over the extension or client MIME hint.
	requireStatus(t, uploadTestDownload(t, h, "not-a-pdf.pdf", []byte("plain text")), http.StatusUnprocessableEntity)
	original := h.blog.mediaMetadata
	h.blog.mediaMetadata = failedUploadRecording{original}
	w := uploadTestDownload(t, h, "retry.txt", []byte("completion can retry"))
	requireStatus(t, w, http.StatusInternalServerError)
	id := downloadID([]byte("completion can retry"), ".txt")
	meta, _ := original.GetMediaMetadata(t.Context(), id)
	if meta.UploadedAt != nil || meta.UploadedBy == "" {
		t.Fatal("failed upload falsely completed")
	}
	file, err := h.blog.downloads.Open(t.Context(), id)
	if err != nil {
		t.Fatal("failed recording removed bytes", err)
	}
	file.Close()
	h.blog.mediaMetadata = original
	testDownload(t, h, "retry.txt", "completion can retry")
	meta, _ = original.GetMediaMetadata(t.Context(), id)
	if meta.UploadedAt == nil {
		t.Fatal("retry not recorded")
	}
}

func TestDownloadCleanupAndSearch(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	h.login(t)
	entry := testDownload(t, h, "notes.txt", "Downloadable text")
	entry.Description = "A searchable attachment description"
	source, err := joinPostComponents("Ordinary writing", componentInput{"downloads": downloadSource(t, entry)})
	if err != nil {
		t.Fatal(err)
	}
	post, err := h.blog.persistPost(t.Context(), Post{Title: "With attachment", Markdown: source})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []struct {
		text    string
		matches bool
	}{
		{"attachment description", true}, {"notes.txt", true}, {"Ordinary writing", true},
		{"post-components", false}, {entry.ID, false}, {"downloads", false},
	} {
		result, err := h.blog.searchStore.SearchPublic(t.Context(), query.text)
		if err != nil {
			t.Fatal(err)
		}
		if (len(result.Items) > 0) != query.matches {
			t.Fatal("incorrect component search", query.text, result)
		}
	}
	// Unused files participate in the same reviewed batch deletion as images.
	unused := testDownload(t, h, "unused.txt", "Unused download")
	var selected mediaFile
	files, err := h.blog.unusedMediaFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.ID == unused.ID {
			selected = file
		}
	}
	if selected.ID == "" {
		t.Fatal("unused download missing from cleanup")
	}
	form, err := parseMediaDeleteBatch([]string{selected.ID + ":" + strconv.FormatInt(selected.Version(), 10)})
	if err != nil {
		t.Fatal("download rejected from cleanup batch", err)
	}
	result, err := h.blog.removeUnusedMediaBatch(t.Context(), form)
	if err != nil || result.Deleted != 1 {
		t.Fatal("download cleanup failed", result, err)
	}
	if _, err := h.blog.downloads.Open(t.Context(), unused.ID); !errors.Is(err, errNotFound) {
		t.Fatal("unused file retained", err)
	}
	if file, err := h.blog.downloads.Open(t.Context(), entry.ID); err != nil {
		t.Fatal("used file removed", err)
	} else {
		file.Close()
	}
	// A scheduled reference becomes public only when its publication time arrives.
	post, err = setPostPublication(h.blog.posts, t.Context(), post.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	post.Published = time.Now().Add(time.Hour)
	post.Draft = false
	post, err = h.blog.persistPost(t.Context(), post)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, httptest.NewRequest("GET", "https://blog.example/files/"+entry.ID, nil))
	requireStatus(t, w, http.StatusNotFound)
}
