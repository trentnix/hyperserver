package blog

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/pkg/services/user"
)

func TestFilePicker(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	const path = "/post/files/pick"
	response := h.request("GET", path, nil, true)
	requireStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), "No files in the library.") {
		t.Fatal("empty library must explain what is missing")
	}
	guide := testDownload(t, h, `Guide <tag> & "quotes".txt`, "Guide contents")
	pdf := testPDF(t, h)
	audio := testAudio(t, h)
	photo := mediaUpload(t, h.blog, "Not a file choice")
	for _, hx := range []bool{false, true} {
		response = h.request("GET", path, nil, hx)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		for _, want := range []string{guide.ID, pdf.ID, audio.ID, "data-file-results", `type="checkbox"`, "&lt;tag&gt;", "&amp;"} {
			if !strings.Contains(body, want) {
				t.Fatalf("missing %s in file choices: %s", want, body)
			}
		}
		if strings.Contains(body, photo.ID) || strings.Contains(body, "<tag>") || response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatal("choices must escape labels, exclude images, and return uncached HTML", body)
		}
		for _, test := range []struct {
			query, id string
		}{
			{"q=gUiDe", guide.ID},
			{"extension=pdf", pdf.ID},
			{"extension=mp3", audio.ID},
		} {
			response = h.request("GET", path+"?"+test.query, nil, hx)
			requireStatus(t, response, http.StatusOK)
			body = response.Body.String()
			if strings.Count(body, "data-file-label=") != 1 || !strings.Contains(body, test.id) {
				t.Fatal("search and type filters must render only matching files", body)
			}
			if strings.HasPrefix(test.query, "extension=") && !strings.Contains(body, `type="radio"`) {
				t.Fatal("PDF and Audio pickers must use exclusive selection")
			}
		}
		response = h.request("GET", path+"?extension=pdf&q=Guide", nil, hx)
		requireStatus(t, response, http.StatusOK)
		if !strings.Contains(response.Body.String(), "No matching files.") {
			t.Fatal("query and extension filters must both apply")
		}
	}
	for _, query := range []string{"extension=png", "extension=pdf&extension=mp3", "q=a&q=b", "q=%ff", "q=" + url.QueryEscape(strings.Repeat("a", 241))} {
		requireStatus(t, h.request("GET", path+"?"+query, nil, true), http.StatusBadRequest)
	}
	h.blog.media = failedMediaList{h.blog.media}
	response = h.request("GET", path, nil, true)
	requireStatus(t, response, http.StatusInternalServerError)
	if strings.Contains(response.Body.String(), "data-file-results") || strings.Contains(response.Body.String(), guide.ID) {
		t.Fatal("failed listing must not return partial file choices")
	}
	h.cookies = nil
	for _, hx := range []bool{false, true} {
		response = h.request("GET", path, nil, hx)
		requireStatus(t, response, http.StatusUnauthorized)
		if response.Header().Get("Location") != "" || !strings.Contains(response.Body.String(), "authentication_required") {
			t.Fatal("expired sessions must allow recovery without redirecting the editor")
		}
	}
}

func TestFilePickerPermissions(t *testing.T) {
	h := usersHarness(t)
	private := testDownload(t, h, "Private admin.txt", "Private administrator attachment")
	public := testDownload(t, h, "Public.txt", "Public attachment")
	source, err := joinPostComponents("", componentInput{"downloads": downloadSource(t, public)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.blog.persistPost(t.Context(), Post{Title: "Public files", Markdown: source}); err != nil {
		t.Fatal(err)
	}
	poster := registeredPoster(t, h)
	own := testDownload(t, h, "Own.txt", "Poster attachment")
	for _, path := range []string{"/post/files/pick", "/post/files/pick?q=admin"} {
		response := h.request("GET", path, nil, true)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		if strings.Contains(body, private.ID) || strings.Contains(body, private.Label) {
			t.Fatal("picker exposed another account's private file")
		}
		if !strings.Contains(path, "?") && (!strings.Contains(body, own.ID) || !strings.Contains(body, public.ID)) {
			t.Fatal("picker must include owned and public files", body)
		}
	}
	ctx := context.WithValue(t.Context(), user.UserContextKey, poster)
	source, err = joinPostComponents("", componentInput{"downloads": downloadSource(t, private)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.blog.writePost(ctx, Post{Title: "Unauthorized attachment", Markdown: source, Draft: true}); err == nil {
		t.Fatal("saving must reject a private file even if a client forges its selection")
	}
}

type pickerAccessReads struct {
	mediaMetadataRepository
	ids []string
}

func (s *pickerAccessReads) GetMediaMetadata(ctx context.Context, id string) (mediaMetadata, error) {
	s.ids = append(s.ids, id)
	return s.mediaMetadataRepository.GetMediaMetadata(ctx, id)
}

func TestFilePickerFiltersBeforeAccessChecks(t *testing.T) {
	h := usersHarness(t)
	private := testPDF(t, h)
	testAudio(t, h)
	registeredPoster(t, h)
	own := testDownload(t, h, "Matched.txt", "Poster's attachment")
	reads := &pickerAccessReads{mediaMetadataRepository: h.blog.mediaMetadata}
	h.blog.mediaMetadata = reads
	for _, test := range []struct{ query, readID, shownID string }{
		{"?q=matched", own.ID, own.ID},
		{"?extension=pdf", private.ID, ""},
		{"?extension=pdf&q=matched", "", ""},
	} {
		reads.ids = nil
		response := h.request(http.MethodGet, "/post/files/pick"+test.query, nil, true)
		requireStatus(t, response, http.StatusOK)
		var expected []string
		if test.readID != "" {
			expected = append(expected, test.readID)
		}
		if !slices.Equal(reads.ids, expected) {
			t.Fatalf("%s checked access to %v, want %v", test.query, reads.ids, expected)
		}
		body := response.Body.String()
		if strings.Contains(body, private.ID) || strings.Contains(body, own.ID) != (test.shownID == own.ID) {
			t.Fatalf("%s returned the wrong attachments: %s", test.query, body)
		}
	}
}
