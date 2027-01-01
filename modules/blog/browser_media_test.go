package blog

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestBrowserMediaCleanup exercises review, cancellation, deletion, and responsive layout.
func TestBrowserMediaCleanup(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/media-cleanup.js",
				startPath:  "/login",
				setup:      mediaCleanupBrowserHarness,
			})
		})
	}
}

// TestBrowserMediaLibrary checks reuse without losing unsaved content at each layout size.
func TestBrowserMediaLibrary(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/media-library.js",
				startPath:  "/login",
				setup:      mediaLibraryBrowserHarness,
			})
		})
	}
}

// TestBrowserAlbum checks editing and anonymous viewing at each layout size.
func TestBrowserAlbum(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "360", "390", "455", "600", "768", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/album.js",
				startPath:  "/login",
				setup:      albumBrowserHarness,
			})
		})
	}
}

func TestBrowserMediaLandscape(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"600", "740", "1024"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/media-landscape.js",
				startPath:  "/login",
				setup:      mediaLibraryBrowserHarness,
				height:     map[string]int{"600": 320, "740": 360, "1024": 500}[width],
			})
		})
	}
}

// TestBrowserDownloads checks attachment editing, recovery, and mixed components.
func TestBrowserDownloads(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{scriptFile: "testdata/downloads.js", startPath: "/post/create", authenticated: true, setup: func(t *testing.T) *harness {
				h := registeredBrowserHarness(t)
				h.login(t)
				for i := 0; i <= filePickerLimit; i++ {
					testDownload(t, h, "Report.txt", fmt.Sprintf("Report %02d", i))
				}
				testDownload(t, h, "Library guide.txt", "Choose an existing file")
				mediaUpload(t, h.blog, "Photo alongside downloads")
				return h
			}})
		})
	}
}

func TestBrowserPosterUpload(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/poster-upload.js",
				startPath:  "/login",
				setup:      posterUploadBrowserHarness,
			})
		})
	}
}

func TestBrowserFullUploadStorage(t *testing.T) {
	browser := requireFirefox(t)
	for _, path := range []string{"/post/create", "/pages/create", "/profile", "/post/create?fill=1", "/post/create?fill=pdf", "/profile?fill=image"} {
		t.Run(path, func(t *testing.T) {
			testBrowser(t, browser, "390", browserScenario{
				scriptFile: "testdata/upload-quota.js", startPath: path, authenticated: true,
				setup: func(t *testing.T) *harness {
					h := usersHarness(t)
					installLinkFixture(t, h.blog)
					h.blog.settings.FileStorageLimitMiB = 1
					testDownload(t, h, "Existing document.pdf", "%PDF-1.4\n%%EOF")
					store := h.blog.downloads.(*fileDownloadStore)
					file, err := store.root.OpenFile(strings.Repeat("c", 64)+".txt", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
					if err != nil {
						t.Fatal(err)
					}
					size := h.blog.fileStorageLimit()
					if strings.Contains(path, "?fill=") {
						remaining := int64(3)
						if strings.HasSuffix(path, "?fill=pdf") {
							remaining = int64(len("%PDF-1.4\n% Exact fit\n%%EOF"))
						} else if strings.HasSuffix(path, "?fill=image") {
							remaining = 1 // The first image will be rejected without marking storage full.
						}
						used, err := h.blog.media.List(t.Context())
						if err != nil {
							t.Fatal(err)
						}
						size -= fileStorageUsed(used) + remaining
					}
					err = file.Truncate(size)
					if closeErr := file.Close(); err != nil || closeErr != nil {
						t.Fatal(err, closeErr)
					}
					return h
				},
			})
		})
	}
}
