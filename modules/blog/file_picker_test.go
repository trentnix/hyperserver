package blog

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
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
	for _, query := range []string{"page=", "page=0", "page=-1", "page=x", "page=1&page=2", "page=9223372036854775807", "extension=png", "extension=pdf&extension=mp3", "q=a&q=b", "q=%ff", "q=" + url.QueryEscape(strings.Repeat("a", 241))} {
		requireStatus(t, h.request("GET", path+"?"+query, nil, true), http.StatusBadRequest)
	}
	h.blog.media = failedMediaList{h.blog.media}
	requireStatus(t, h.request("GET", path, nil, true), http.StatusOK)
	h.cookies = nil
	for _, hx := range []bool{false, true} {
		response = h.request("GET", path, nil, hx)
		requireStatus(t, response, http.StatusUnauthorized)
		if response.Header().Get("Location") != "" || !strings.Contains(response.Body.String(), `data-file-picker-error`) ||
			!strings.Contains(response.Body.String(), `href="/login" target="_blank"`) {
			t.Fatal("expired sessions must allow recovery without redirecting the editor")
		}
	}
}

func TestFilePickerPermissions(t *testing.T) {
	h := usersHarness(t)
	private := testDownload(t, h, "Private admin.txt", "Private administrator attachment")
	public := testDownload(t, h, "Public.txt", "Public attachment")
	profileFile := testDownload(t, h, "Profile.txt", "Site profile attachment")
	profile := h.blog.profile.Current()
	profile.ImageURL, profile.FaviconURL = "https://other.example/files/"+private.ID, "/files/"+profileFile.ID+"?v=1"
	if err := h.blog.persistProfile(t.Context(), profile); err != nil {
		t.Fatal(err)
	}
	source, err := components.Join("", components.Input{"downloads": downloadSource(t, public)})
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
		if !strings.Contains(path, "?") && (!strings.Contains(body, own.ID) || !strings.Contains(body, public.ID) || !strings.Contains(body, profileFile.ID)) {
			t.Fatal("picker must include owned files and files referenced by public content or the site profile", body)
		}
	}
	ctx := context.WithValue(t.Context(), user.UserContextKey, poster)
	source, err = components.Join("", components.Input{"downloads": downloadSource(t, private)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.blog.writePost(ctx, Post{Title: "Unauthorized attachment", Markdown: source, Draft: true}); err == nil {
		t.Fatal("saving must reject a private file even if a client forges its selection")
	}
}

func TestFilePickerLimitsResultsAndSkipsRemovedFiles(t *testing.T) {
	h := usersHarness(t)
	older := testDownload(t, h, "Résumé.txt", "Old file")
	for i := 0; i < filePickerLimit; i++ {
		testDownload(t, h, fmt.Sprintf("File %d.txt", i), fmt.Sprintf("File contents %d", i))
	}
	removed := testDownload(t, h, "Removed.txt", "Removed file")
	info, err := h.blog.downloads.Stat(t.Context(), removed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.blog.removeMedia(t.Context(), removed.ID, info.ModTime().UnixNano(), false); err != nil {
		t.Fatal(err)
	}
	list := h.request(http.MethodGet, "/post/files/pick", nil, true)
	requireStatus(t, list, http.StatusOK)
	if body := list.Body.String(); strings.Count(body, "data-file-label=") != filePickerLimit || strings.Contains(body, removed.ID) ||
		strings.Contains(body, older.ID) || !strings.Contains(body, `name="page" value="2">Next`) {
		t.Fatal("expected a first page of live files", body)
	}
	last := h.request(http.MethodGet, "/post/files/pick?page=2", nil, true)
	requireStatus(t, last, http.StatusOK)
	if body := last.Body.String(); strings.Count(body, "data-file-label=") != 1 || !strings.Contains(body, older.ID) || !strings.Contains(body, `name="page" value="1">Previous`) || strings.Contains(body, ">Next<") {
		t.Fatal("expected the remaining live file on the last page", body)
	}
	search := h.request(http.MethodGet, "/post/files/pick?q="+url.QueryEscape("RÉSUMÉ"), nil, true)
	requireStatus(t, search, http.StatusOK)
	if body := search.Body.String(); strings.Count(body, "data-file-label=") != 1 || !strings.Contains(body, older.ID) {
		t.Fatal("search must find older files outside the initial cap", body)
	}
	h.blog.downloads = unreadableDownloadStore{h.blog.downloads}
	// Listing uses Stat, not an open file handle.
	requireStatus(t, h.request(http.MethodGet, "/post/files/pick", nil, true), http.StatusOK)
	h.blog.mediaMetadata = failedMediaMetadata{}
	failure := h.request(http.MethodGet, "/post/files/pick", nil, true)
	requireStatus(t, failure, http.StatusServiceUnavailable)
	if !strings.Contains(failure.Body.String(), "data-file-picker-error") {
		t.Fatal("expected scoped error feedback", failure.Body)
	}
}

func TestFilePickerPagesRepeatedNames(t *testing.T) {
	h := usersHarness(t)
	adminCookies := h.cookies
	registeredPoster(t, h)
	posterCookies := h.cookies
	// Upload oldest first. The private report would occupy the last slot on page one.
	ids := make([]string, filePickerLimit+1)
	for i := filePickerLimit; i >= 0; i-- {
		ids[i] = testDownload(t, h, "Report.txt", fmt.Sprintf("Report %02d", i)).ID
		if i == filePickerLimit-1 {
			h.cookies = adminCookies
			testDownload(t, h, "Report.txt", "Admin report")
			h.cookies = posterCookies
		}
	}
	testDownload(t, h, "Other.txt", "Unrelated")
	choices := regexp.MustCompile(`name="download-library-choice" value="([^"]+)"`)
	for i, want := range [][]string{ids[:filePickerLimit], ids[filePickerLimit:]} {
		response := h.request("GET", fmt.Sprintf("/post/files/pick?q=report&page=%d", i+1), nil, true)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		var got []string
		for _, match := range choices.FindAllStringSubmatch(body, -1) {
			got = append(got, match[1])
		}
		if !slices.Equal(got, want) {
			t.Fatalf("page %d: got %v, want %v", i+1, got, want)
		}
		for _, id := range want {
			if !strings.Contains(body, "ID "+id[:8]) {
				t.Fatal("missing visible identifier for matching filenames")
			}
		}
	}
}
