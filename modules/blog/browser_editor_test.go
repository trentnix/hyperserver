package blog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
)

// TestBrowserEditor exercises the real HTMX and EasyMDE bundles against isolated
// account and post storage. Enable with HS_TEST_FIREFOX=firefox.
func TestBrowserEditor(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "900", "1100", "1440", "2560"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/browser.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserManagementRefresh checks lists restored from the browser's page cache.
func TestBrowserManagementRefresh(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "1100", browserScenario{
		scriptFile: "testdata/management-refresh.js",
		startPath:  "/login",
	})
}

// TestBrowserFormErrors checks shared validation and operation feedback at each layout.
func TestBrowserFormErrors(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/form-errors.js",
				startPath:     "/login",
				setup:         formErrorsBrowserHarness,
				prepareScript: resetBrowserScript,
			})
		})
	}
}

func TestBrowserNarrowComponentDialogs(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"240", "320"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/narrow-component-dialogs.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					mediaUpload(t, h.blog, "Narrow dialog first photo")
					mediaUpload(t, h.blog, "Narrow dialog second photo")
					testDownload(t, h, "Narrow dialog download.txt", "Review file selection")
					return h
				},
			})
		})
	}
}

func TestBrowserComponentStatus(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/component-status.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					photo := mediaUpload(t, h.blog, "Saved photo")
					file := testDownload(t, h, "saved.txt", "Saved download")
					pdf := testPDF(t, h)
					audio := testAudio(t, h)
					fields := url.Values{
						"audio": {audioJSON(t, audio)},
						"title": {"Component status"}, "slug": {"component-status"}, "content": {"Body"},
						"album": {"![Saved caption](/images/" + photo.ID + ")"}, "downloads": {downloadSource(t, file)}, "pdf": {downloadSource(t, pdf)},
						"link":  {linkSource(t, components.Link{URL: "https://example.com/", Title: "Saved link"})},
						"video": {videoJSON(t, components.Video{URL: "https://youtu.be/M7lc1UVf-VE", Title: "Earlier video"})},
					}
					requireStatus(t, h.request("POST", "/post", fields, false), http.StatusSeeOther)
					post, err := h.blog.posts.GetBySlug(t.Context(), "component-status", true)
					if err != nil {
						t.Fatal(err)
					}
					fields.Set("video", videoJSON(t, components.Video{URL: "https://youtu.be/M7lc1UVf-VE"}))
					requireStatus(t, h.submitEditor(t, "/post/"+post.ID, fields, false), http.StatusSeeOther)
					return h
				},
				prepareScript: func(t *testing.T, h *harness, script []byte) []byte {
					post, err := h.blog.posts.GetBySlug(t.Context(), "component-status", true)
					if err != nil {
						t.Fatal(err)
					}
					versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
					if err != nil || len(versions) != 2 {
						t.Fatal("expected two saved versions", err)
					}
					oldest := versions[len(versions)-1]
					paths, _ := json.Marshal(map[string]string{"editor": "/post/update/" + post.ID, "history": "/post/update/" + post.ID + "?revision=" + strconv.FormatInt(oldest.ID, 10)})
					return []byte(strings.ReplaceAll(string(script), "__EDITOR_PATHS__", string(paths)))
				},
			})
		})
	}
}

func TestBrowserStaleEditorNavigation(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/stale-editor.js", startPath: "/post/create", authenticated: true, earlyScript: true,
		setup: func(t *testing.T) *harness {
			h := registeredHarness(t)
			h.login(t)
			return h
		},
	})
}

func TestBrowserEditorLoading(t *testing.T) {
	browser := requireFirefox(t)
	for _, tc := range []struct {
		name, path string
		earlyInput bool
	}{
		{"direct", "/post/create", false},
		{"htmx", "/post/manage", false},
		{"early input", "/post/create?early", true},
		{"early preview removal", "/post/update/{id}?early", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := registeredHarness(t)
			h.login(t)
			path := tc.path
			if strings.Contains(path, "{id}") {
				photo := mediaUpload(t, h.blog, "Saved preview")
				post, err := h.blog.persistPost(t.Context(), Post{
					Title: "Preview", Slug: "preview", Markdown: "Body", PreviewImage: photo.ID,
				})
				if err != nil {
					t.Fatal(err)
				}
				path = strings.Replace(path, "{id}", post.ID, 1)
			}
			testBrowser(t, browser, "390", browserScenario{
				scriptFile: "testdata/editor-loading.js", startPath: path, authenticated: true, earlyScript: true,
				setup: func(*testing.T) *harness { return h },
				routes: func(h *harness) map[string]http.HandlerFunc {
					// Hold the first download until the browser has checked the native form.
					release := make(chan struct{})
					var attempted atomic.Bool
					routes := map[string]http.HandlerFunc{
						"/assets/" + h.blog.site.editorVersion + "/js/writing.js": func(w http.ResponseWriter, r *http.Request) {
							if !attempted.Swap(true) {
								select {
								case <-release:
								case <-r.Context().Done():
									return
								}
								if !tc.earlyInput {
									http.Error(w, "Unavailable", http.StatusServiceUnavailable)
									return
								}
							}
							h.app.Handler.ServeHTTP(w, r)
						},
						"/test/release-writing": func(w http.ResponseWriter, r *http.Request) {
							close(release)
							w.WriteHeader(http.StatusNoContent)
						},
					}
					if tc.earlyInput {
						routes["/assets/js/startup.js"] = http.NotFound
					}
					return routes
				},
			})
		})
	}
}

func TestBrowserEditorWithoutHTMX(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/editor-without-htmx.js", startPath: "/post/create", authenticated: true, earlyScript: true,
		setup: func(t *testing.T) *harness {
			h := registeredHarness(t)
			h.login(t)
			return h
		},
		routes: func(*harness) map[string]http.HandlerFunc {
			return map[string]http.HandlerFunc{
				"/assets/lib/htmx/htmx.min.js": func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/javascript")
				},
			}
		},
	})
}

func TestBrowserPickerSignInRecovery(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/picker-sign-in.js", startPath: "/post/create", authenticated: true,
		setup: func(t *testing.T) *harness {
			h := registeredHarness(t)
			h.login(t)
			post := seriesPost(t, h, "Recovery target")
			if _, err := h.blog.writeSeries(adminWritingContext(t.Context()), Series{Title: "Recovery series"}, []string{post.ID}); err != nil {
				t.Fatal(err)
			}
			return h
		},
	})
}

func TestBrowserEditorRequestLifecycle(t *testing.T) {
	browser := requireFirefox(t)
	for _, tc := range []struct{ name, path string }{
		{"navigation", "/post/manage"},
		{"post-save", "/post/create"},
		{"page-save", "/pages/create"},
		{"upload-listeners", "/post/create?check=upload-listeners"},
		{"detached-preview", "/post/create?check=detached-preview"},
		{"late-delete", "/post/manage?check=late-delete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testBrowser(t, browser, "1100", browserScenario{
				scriptFile: "testdata/editor-request-lifecycle.js", startPath: tc.path, authenticated: true,
				setup: func(t *testing.T) *harness {
					h := usersHarness(t)
					if tc.name == "late-delete" {
						seriesPost(t, h, "Delete while navigating")
					}
					return h
				},
			})
		})
	}
}

func TestBrowserEmptyComponents(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/empty-components.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserMarkdownImageSize(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/markdown-image-size.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserMarkdownImages(t *testing.T) {
	browser := requireFirefox(t)
	for _, viewport := range []struct {
		name, width string
		height      int
	}{{"320", "320", 1000}, {"1100", "1100", 600}, {"2560", "2560", 1000}, {"short", "1100", 280}} {
		t.Run(viewport.name, func(t *testing.T) {
			testBrowser(t, browser, viewport.width, browserScenario{
				scriptFile: "testdata/markdown-images.js", startPath: "/post/s/image-review",
				height: viewport.height,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					writing := "![Wide diagram](/test/image.svg?size=wide)\n\n" +
						"{size=limit-height}![Fit to screen](/test/image.svg?size=tall)\n\n" +
						"[![Linked image](/test/image.svg?size=small)](/page/image-review)\n\n" +
						"![Invalid image](javascript:example)"
					body, err := components.Join(writing, components.Input{
						"callout":        `{"body":"![Callout screenshot](/test/image.svg?size=small)"}`,
						"componentOrder": `["callout"]`,
					})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := h.blog.persistPost(t.Context(), Post{
						Slug: "image-review", Title: "Markdown images", Markdown: body,
					}); err != nil {
						t.Fatal(err)
					}
					if _, err := h.blog.persistPage(t.Context(), Page{
						Slug: "image-review", Title: "Page image", Published: true, ChildrenDisplay: "hidden",
						Markdown: "![](/test/image.svg?size=tiny)",
					}); err != nil {
						t.Fatal(err)
					}
					return h
				},
			})
		})
	}
}

func TestBrowserMarkdownImport(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/markdown-import.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserMarkdownRequirements(t *testing.T) {
	browser := requireFirefox(t)
	for _, enhanced := range []bool{true, false} {
		t.Run(map[bool]string{true: "enhanced", false: "native"}[enhanced], func(t *testing.T) {
			testBrowser(t, browser, "390", browserScenario{
				scriptFile: "testdata/markdown-requirements.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
				prepareScript: func(t *testing.T, h *harness, script []byte) []byte {
					file := testDownload(t, h, "Optional body.txt", "A component can replace the post body")
					return append([]byte(fmt.Sprintf("const savedFile = %s; const enhanced = %t;\n", downloadSource(t, file), enhanced)), script...)
				},
				routes: func(*harness) map[string]http.HandlerFunc {
					if enhanced {
						return nil
					}
					return map[string]http.HandlerFunc{"/assets/lib/easymde/easymde.min.js": func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Content-Type", "text/javascript")
					}}
				},
			})
		})
	}
}
