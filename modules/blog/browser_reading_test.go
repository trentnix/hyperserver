package blog

import (
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

// TestBrowserAccessibility checks navigation focus, editor keyboard behavior,
// control labels, and dialog focus at mobile, medium, and ultrawide widths.
func TestBrowserAccessibility(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	for _, width := range []string{"320", "768", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/accessibility.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserLayout checks the layout breakpoint, ultrawide centering, and minimum
// page width without repeating the editor and notification flows at every width.
func TestBrowserLayout(t *testing.T) {
	browser := requireFirefox(t)
	for _, viewport := range []struct {
		width  string
		height int
	}{{"280", 1000}, {"320", 1000}, {"767", 1000}, {"768", 1000}, {"1679", 1000}, {"1680", 1000},
		{"1920", 1000}, {"2100", 900}, {"2560", 900}, {"2880", 900}, {"3200", 900}, {"3440", 1280}} {
		t.Run(viewport.width, func(t *testing.T) {
			testBrowser(t, browser, viewport.width, browserScenario{
				scriptFile: "testdata/browser.js",
				startPath:  "/login?test-layout=1&test-width=" + viewport.width,
				height:     viewport.height,
			})
		})
	}
}

// TestBrowserFonts checks font assets and layout when optional display fonts arrive late.
func TestBrowserFonts(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "1100", browserScenario{
		scriptFile: "testdata/browser.js",
		startPath:  "/login?test-layout=1&test-width=1100",
		delayAsset: browserFontAsset,
	})
}

// TestBrowserRefresh checks first-paint stability while scripts and fonts load slowly.
func TestBrowserRefresh(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "430", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:  "testdata/refresh.js",
				startPath:   "/login",
				delayAsset:  func(r *http.Request) bool { return r.URL.Path == "/assets/js/blog.js" || browserFontAsset(r) },
				earlyScript: true,
			})
		})
	}
}

// TestBrowserSearch checks reader search, partial navigation, and responsive layout.
func TestBrowserSearch(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/search.js",
				startPath:  "/posts",
				setup:      searchBrowserHarness,
			})
		})
	}
}

// TestBrowserArchivePagination checks archive links, partial swaps, and browser history.
func TestBrowserArchivePagination(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/archive-pagination.js",
				startPath:     "/posts",
				setup:         archiveBrowserHarness,
				prepareScript: archiveBrowserScript,
			})
		})
	}
}

// TestBrowserNavigation checks article swaps and history without replacing the sidebar.
func TestBrowserNavigation(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "430", "767", "768", "1100", "1679", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/navigation.js",
				startPath:     "/post/s/first",
				setup:         navigationBrowserHarness,
				returningUser: true,
			})
		})
	}
}

func TestBrowserReadingTools(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/reading-tools.js", startPath: "/", returningUser: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					if _, err := h.blog.persistPost(t.Context(), Post{
						Slug: "reading-tools", Title: "Reading tools", Markdown: readingExample,
					}); err != nil {
						t.Fatal(err)
					}
					if _, err := h.blog.persistPage(t.Context(), Page{
						Slug: "reading-tools", Title: "Reading tools on a page", Markdown: readingExample,
						Published: true, ChildrenDisplay: "hidden",
					}); err != nil {
						t.Fatal(err)
					}
					return h
				},
			})
		})
	}
}

func TestBrowserReaderAppearance(t *testing.T) {
	browser := requireFirefox(t)
	for _, sample := range []struct{ theme, width string }{{"default", "320"}, {"christmas-dark", "1100"}} {
		t.Run(sample.theme, func(t *testing.T) {
			testBrowser(t, browser, sample.width, browserScenario{
				scriptFile: "testdata/reader-appearance.js",
				startPath:  "/?test-notifications=1",
				prepareScript: func(_ *testing.T, _ *harness, script []byte) []byte {
					return append([]byte("const siteTheme = "+strconv.Quote(sample.theme)+";\n"), script...)
				},
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					if sample.theme != "default" {
						profile := h.blog.profile.Current()
						profile.Theme = sample.theme
						if err := h.blog.persistProfile(t.Context(), profile); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := savePostFixture(h.blog.posts, t.Context(), Post{
						Slug: "appearance", Title: "Appearance sample", Markdown: "Choose an appearance.", Published: time.Now().Add(-time.Hour),
					}); err != nil {
						t.Fatal(err)
					}
					h.blog.invalidatePosts()
					return h
				},
			})
		})
	}
}

func TestBrowserThemePreview(t *testing.T) {
	browser := requireFirefox(t)
	for _, sample := range []struct{ theme, savedTheme, width string }{
		{"default", "thanksgiving", "430"}, {"thanksgiving-dark", "default", "390"},
		{"thanksgiving", "default", "320"}, {"thanksgiving", "christmas", "1100"}, {"thanksgiving", "default", "2560"},
		{"christmas", "default", "320"}, {"christmas", "thanksgiving", "1100"}, {"christmas", "default", "2560"},
		{"new-year-2027", "christmas", "430"}, {"new-year-2027-dark", "default", "1920"},
		{"default-dark", "christmas", "320"}, {"thanksgiving-dark", "default-dark", "1100"}, {"christmas-dark", "thanksgiving-dark", "2560"},
		{"christmas-dark", "default", "430"},
		{"thanksgiving", "christmas-dark", "320"}, {"christmas", "default-dark", "2560"},
	} {
		t.Run(sample.theme+"/"+sample.width, func(t *testing.T) {
			startPath := "/?preview-theme=" + sample.theme
			if sample.theme == "default-dark" {
				startPath = "/profile"
			}
			testBrowser(t, browser, sample.width, browserScenario{
				scriptFile:    "testdata/theme-preview.js",
				startPath:     startPath,
				authenticated: true,
				prepareScript: func(_ *testing.T, _ *harness, script []byte) []byte {
					return append([]byte("const expectedTheme = "+strconv.Quote(sample.theme)+"; const savedTheme = "+strconv.Quote(sample.savedTheme)+";\n"), script...)
				},
				routes: func(h *harness) map[string]http.HandlerFunc {
					return map[string]http.HandlerFunc{"/test/save-theme": func(w http.ResponseWriter, r *http.Request) {
						profile := h.blog.profile.Current()
						profile.Theme = sample.theme
						if err := h.blog.persistProfile(r.Context(), profile); err != nil {
							t.Error(err)
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
						w.WriteHeader(http.StatusNoContent)
					}}
				},
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					if sample.savedTheme != "default" {
						profile := h.blog.profile.Current()
						profile.Theme = sample.savedTheme
						if err := h.blog.persistProfile(t.Context(), profile); err != nil {
							t.Fatal(err)
						}
					}
					body, err := components.Join("A paragraph for comparing reading typography and [link contrast](/posts).\n\n> Quoted text should also be readable.", components.Input{
						"details": writing.JSON(components.Details{Title: "More detail", Body: "Step-by-step notes."}),
					})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := savePostFixture(h.blog.posts, t.Context(), Post{Slug: "theme-preview", Title: "A sample article", Markdown: body, Published: time.Now().Add(-time.Hour)}); err != nil {
						t.Fatal(err)
					}
					h.blog.invalidatePosts()
					return h
				},
			})
		})
	}
}
