package blog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBrowserAlbumPreview(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	if browser == "" {
		t.Skip("set HS_TEST_FIREFOX=firefox to check unsaved album previews")
	}
	for _, width := range []string{"390", "1440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/album-preview.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredBrowserHarness(t)
					h.login(t)
					return h
				},
				prepareScript: func(t *testing.T, h *harness, script []byte) []byte {
					var photos []albumPhoto
					for i := range maxAlbumPhotos {
						photo := mediaUpload(t, h.blog, fmt.Sprintf("Preview %d", i))
						photos = append(photos, albumPhoto{ID: photo.ID, Caption: fmt.Sprintf("Photo %d: ", i+1) + strings.Repeat("A <caption> & [brackets] \\", 12)})
					}
					data, err := json.Marshal(photos)
					if err != nil {
						t.Fatal(err)
					}
					return bytes.ReplaceAll(script, []byte("__PHOTOS__"), data)
				},
			})
		})
	}
}

func TestBrowserAlbumReader(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	if browser == "" {
		t.Skip("set HS_TEST_FIREFOX=firefox to check the HTMX album viewer")
	}
	for _, width := range []string{"390", "1440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/album-reader.js", startPath: "/post/s/reader-album",
				delayAsset: func(r *http.Request) bool {
					return r.URL.Path == "/test/image.svg" && r.URL.Query().Get("slow") == "1"
				},
				setup: func(t *testing.T) *harness {
					h := registeredBrowserHarness(t)
					var photos []albumPhoto
					for _, caption := range []string{"First", "Second <script>plain text</script>", "Third"} {
						photo := mediaUpload(t, h.blog, caption)
						photos = append(photos, albumPhoto{ID: photo.ID, Caption: caption})
					}
					source, err := joinPostComponents("Album reader", componentInput{"album": albumSource(photos)})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := h.blog.persistPost(t.Context(), Post{Title: "Reader album", Slug: "reader-album", Markdown: source, Published: time.Now().Add(-time.Hour)}); err != nil {
						t.Fatal(err)
					}
					return h
				},
				routes: func(h *harness) map[string]http.HandlerFunc {
					var imageAttempts atomic.Int32
					return map[string]http.HandlerFunc{
						"/test/album-retry-image": func(w http.ResponseWriter, r *http.Request) {
							w.Header().Set("Cache-Control", "no-store")
							if imageAttempts.Add(1) == 1 {
								http.Error(w, "Test image failure", http.StatusNotFound)
								return
							}
							select {
							case <-time.After(700 * time.Millisecond):
								w.Header().Set("Content-Type", "image/svg+xml")
								fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="100"><rect width="160" height="100" fill="#4477aa"/></svg>`)
							case <-r.Context().Done():
							}
						},
						"/test/album-delayed": func(w http.ResponseWriter, r *http.Request) {
							select {
							case <-time.After(700 * time.Millisecond):
								r.SetPathValue("slug", "reader-album")
								h.blog.post(w, r)
							case <-r.Context().Done():
							}
						},
						"/test/album-error": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Not available", http.StatusNotFound) },
					}
				},
			})
		})
	}
}
