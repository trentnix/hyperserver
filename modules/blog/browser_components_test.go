package blog

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"os"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestBrowserComparisonAspectRatio(t *testing.T) {
	browser := requireFirefox(t)
	const slug = "comparison-sizing"
	for _, tc := range []struct {
		name, path, width         string
		beforeHeight, afterHeight int
	}{
		{"wide post", "/post/s/" + slug, "1200", 72, 72},
		{"narrow page", "/page/" + slug, "320", 72, 160},
		{"tall images", "/post/s/" + slug, "390", 768, 768},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testBrowser(t, browser, tc.width, browserScenario{
				scriptFile: "testdata/comparison-sizing.js", startPath: tc.path, height: 800,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					upload := func(height int, color byte) string {
						pixels := image.NewRGBA(image.Rect(0, 0, 128, height))
						copy(pixels.Pix, []byte{color, 0, 0, 255})
						var data bytes.Buffer
						if err := png.Encode(&data, pixels); err != nil {
							t.Fatal(err)
						}
						id, err := h.blog.images.Put(t.Context(), testImageUpload("image/png", data.Bytes()), nil)
						if err != nil {
							t.Fatal(err)
						}
						return id
					}
					comparison := components.Comparison{BeforeID: upload(tc.beforeHeight, 50), AfterID: upload(tc.afterHeight, 100)}
					body, err := components.Join("", components.Input{"comparison": writing.JSON(comparison)})
					if err != nil {
						t.Fatal(err)
					}
					if tc.path == "/page/"+slug {
						_, err = savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: slug, Title: "Comparison sizing", Markdown: body, Published: true})
					} else {
						_, err = savePostFixture(h.blog.posts, t.Context(), Post{Slug: slug, Title: "Comparison sizing", Markdown: body})
					}
					if err != nil {
						t.Fatal(err)
					}
					return h
				},
			})
		})
	}
}

func TestBrowserComparison(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/comparison.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					mediaUpload(t, h.blog, "Before comparison")
					mediaUpload(t, h.blog, "After comparison")
					return h
				},
			})
		})
	}
}

func TestBrowserEmbed(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/embed.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := embedTestHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserComponentPlacement(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	for _, width := range []string{"240", "320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/component-placement.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := embedTestHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserComponentTransactions(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "320", browserScenario{
		scriptFile: "testdata/component-transactions.js", startPath: "/post/create", authenticated: true,
		setup: func(t *testing.T) *harness {
			h := embedTestHarness(t)
			h.login(t)
			return h
		},
	})
}

func TestBrowserComponentInstances(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/component-instances.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := embedTestHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserEvent(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "680", "767", "768", "1100", "2560"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/event.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					var err error
					h.blog.location, err = writing.LoadTimeZone("America/Denver")
					if err != nil {
						t.Fatal(err)
					}
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserLink(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/link.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					installLinkFixture(t, h.blog)
					return h
				},
			})
		})
	}
}

func TestBrowserPageComponents(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/page-components.js", startPath: "/pages/create", authenticated: true,
		setup: func(t *testing.T) *harness {
			h := registeredHarness(t)
			h.login(t)
			return h
		},
	})
}

func TestBrowserComponentsWithoutEditorScript(t *testing.T) {
	browser := requireFirefox(t)
	const slug = "native-editor-review"
	pageBody := "Original writing.\n\n" + placementMarker("callout")
	for _, tc := range []struct{ name, path, body, missingScript string }{
		{"page", "/page/" + slug, pageBody, "/assets/js/writing.js"},
		{"post", "/post/s/" + slug, "", "/assets/js/writing.js"},
		{"post_without_media", "/post/s/" + slug, "", "/assets/js/media.js"},
		{"page_without_editor_fragment", "/page/" + slug, pageBody, "/assets/js/editor-fragment.js"},
		{"page_without_easymde", "/page/" + slug, pageBody, "/assets/lib/easymde/easymde.min.js"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testBrowser(t, browser, "390", browserScenario{
				scriptFile: "testdata/components-native.js", startPath: tc.path, authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					source, err := components.Join(tc.body, components.Input{"callout": `{"body":"Keep this callout."}`})
					if err != nil {
						t.Fatal(err)
					}
					if tc.body != "" {
						_, err = h.blog.persistPage(t.Context(), Page{Slug: slug, Title: "Native editor review", Markdown: source, Published: true, ChildrenDisplay: "hidden"})
					} else {
						_, err = h.blog.persistPost(t.Context(), Post{Slug: slug, Title: "Native editor review", Markdown: source})
					}
					if err != nil {
						t.Fatal(err)
					}
					return h
				},
				routes: func(*harness) map[string]http.HandlerFunc {
					emptyScript := func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "text/javascript") }
					return map[string]http.HandlerFunc{
						tc.missingScript:               http.NotFound,
						"/assets/lib/htmx/htmx.min.js": emptyScript,
					}
				},
			})
		})
	}
}

func TestBrowserPageOutline(t *testing.T) {
	browser := requireFirefox(t)
	for _, display := range []string{"list", "blocks"} {
		t.Run(display, func(t *testing.T) {
			testBrowser(t, browser, "2560", browserScenario{
				scriptFile: "testdata/page-outline.js", startPath: "/page/outline-review", height: 720,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					body := placementMarker("table-of-contents") + "\n\n## Prepare\n\n## Finish"
					source, err := components.Join(body, components.Input{"tableOfContents": "{}"})
					if err != nil {
						t.Fatal(err)
					}
					_, err = h.blog.persistPage(t.Context(), Page{
						Slug: "outline-review", Title: "Outline review", Markdown: source, Published: true, ChildrenDisplay: display,
					})
					if err != nil {
						t.Fatal(err)
					}
					return h
				},
			})
		})
	}
}

func TestBrowserTableOfContents(t *testing.T) {
	browser := requireFirefox(t)
	for _, viewport := range []struct {
		width  string
		height int
	}{{"390", 850}, {"1440", 600}, {"1920", 1080}, {"1680", 720}, {"2560", 1080}} {
		t.Run(viewport.width, func(t *testing.T) {
			testBrowser(t, browser, viewport.width, browserScenario{
				scriptFile: "testdata/table-of-contents.js", startPath: "/post/create",
				height: viewport.height, authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserVideo(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/video.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					installVideoFixture(t, h.blog)
					return h
				},
			})
		})
	}
}

func TestBrowserActionLink(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "320", browserScenario{
		scriptFile: "testdata/action-link.js", startPath: "/pages/create", authenticated: true,
		setup: func(t *testing.T) *harness {
			h := registeredHarness(t)
			h.login(t)
			return h
		},
	})
}

func TestBrowserMarkdownComponents(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/markdown-components.js", startPath: "/post/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}

func TestBrowserTimeline(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/timeline.js", startPath: "/pages/create", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					return h
				},
			})
		})
	}
}
