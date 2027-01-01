package blog

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
)

func TestBrowserAlbumPreview(t *testing.T) {
	browser := requireFirefox(t)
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
					var photos []components.AlbumPhoto
					for i := range components.MaxAlbumPhotos {
						photo := mediaUpload(t, h.blog, fmt.Sprintf("Preview %d", i))
						photos = append(photos, components.AlbumPhoto{ID: photo.ID, Caption: fmt.Sprintf("Photo %d: ", i+1) + strings.Repeat("A <caption> & [brackets] \\", 12)})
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
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/album-reader.js", startPath: "/post/s/reader-album",
				delayAsset: func(r *http.Request) bool {
					return r.URL.Path == "/test/image.svg" && r.URL.Query().Get("slow") == "1"
				},
				setup: func(t *testing.T) *harness {
					h := registeredBrowserHarness(t)
					var photos []components.AlbumPhoto
					for _, caption := range []string{"First", "Second <script>plain text</script>", "Third"} {
						photo := mediaUpload(t, h.blog, caption)
						photos = append(photos, components.AlbumPhoto{ID: photo.ID, Caption: caption})
					}
					source, err := components.Join("Album reader", components.Input{"album": components.AlbumSource(photos)})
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

func TestBrowserAudio(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			var audioID string
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/audio.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredBrowserHarness(t)
					h.login(t)
					audioID = testAudio(t, h).ID
					testPDF(t, h)
					testDownload(t, h, "Notes.txt", "Not an MP3")
					return h
				},
				routes: func(h *harness) map[string]http.HandlerFunc {
					return map[string]http.HandlerFunc{"/post/files/" + audioID + "/name": func(w http.ResponseWriter, r *http.Request) {
						// A slow metadata response must not expose the storage ID.
						select {
						case <-r.Context().Done():
							return
						case <-time.After(300 * time.Millisecond):
						}
						h.app.Handler.ServeHTTP(w, r)
					}}
				},
				prepareScript: func(t *testing.T, _ *harness, script []byte) []byte {
					data, err := os.ReadFile("testdata/audio.mp3")
					if err != nil {
						t.Fatal(err)
					}
					return append([]byte(fmt.Sprintf("const testMP3Data = %q;\n", base64.StdEncoding.EncodeToString(data))), script...)
				},
			})
		})
	}
}

func TestBrowserPDF(t *testing.T) { testPDFBrowser(t, false) }

func TestBrowserPDFPresentation(t *testing.T) { testPDFBrowser(t, true) }

func testPDFBrowser(t *testing.T, presentation bool) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/pdf.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredBrowserHarness(t)
					h.login(t)
					testPDF(t, h)
					testDownload(t, h, "Not a PDF.txt", "Only PDF files belong in the preview library")
					return h
				},
				prepareScript: func(t *testing.T, _ *harness, script []byte) []byte {
					data, err := os.ReadFile("testdata/preview.pdf")
					if err != nil {
						t.Fatal(err)
					}
					return append([]byte(fmt.Sprintf("const testPDFData = %q;\nconst testPresentationMode = %t;\n", base64.StdEncoding.EncodeToString(data), presentation)), script...)
				},
			})
		})
	}
}

func TestBrowserPDFPresentationRetry(t *testing.T) {
	browser := requireFirefox(t)
	var file components.Download
	testBrowser(t, browser, "320", browserScenario{
		scriptFile: "testdata/pdf-presentation-retry.js", startPath: "/post/s/presentation-retry", authenticated: true, allowFullscreen: true,
		setup: func(t *testing.T) *harness {
			h := registeredBrowserHarness(t)
			h.login(t)
			file = testPDF(t, h)
			file.Presentation = true
			source, err := components.Join("", components.Input{"pdf": downloadSource(t, file)})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.blog.persistPost(t.Context(), Post{Title: "Presentation retry", Slug: "presentation-retry", Markdown: source}); err != nil {
				t.Fatal(err)
			}
			return h
		},
		routes: func(h *harness) map[string]http.HandlerFunc {
			var failed atomic.Bool
			return map[string]http.HandlerFunc{
				"/files/" + file.ID: func(w http.ResponseWriter, r *http.Request) {
					if !failed.Swap(true) {
						http.Error(w, "Temporary failure", http.StatusServiceUnavailable)
						return
					}
					h.app.Handler.ServeHTTP(w, r)
				},
				"/assets/lib/pdfjs/build/pdf.min.mjs": func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Query().Has("original") {
						h.app.Handler.ServeHTTP(w, r)
						return
					}
					http.ServeFile(w, r, "testdata/pdf-presentation-probe.js")
				},
			}
		},
	})
}
