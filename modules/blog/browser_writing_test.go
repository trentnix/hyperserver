package blog

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

// TestBrowserProjects checks project editing, preview uploads, and responsive cards.
func TestBrowserProjects(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/projects.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserPages checks standalone content management with the shared editor.
func TestBrowserPages(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/pages.js",
				startPath:  "/login",
				setup:      pagesBrowserHarness,
			})
		})
	}
}

// TestBrowserPostManagement checks action alignment beside wrapping post titles.
func TestBrowserPostManagement(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "767", "768", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/post-management.js",
				startPath:  "/login",
				setup:      postManagementBrowserHarness,
			})
		})
	}
}

// TestBrowserPostPublication exercises publication choices through creation and edits.
func TestBrowserPostPublication(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/post-publication.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserScheduling checks scheduling in the site time zone, recovery, and cancellation.
func TestBrowserScheduling(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/scheduling.js",
				startPath:  "/login",
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					var err error
					h.blog.location, err = writing.LoadTimeZone("America/Chicago")
					if err != nil {
						t.Fatal(err)
					}
					return h
				},
				// Expose clipped time options at the editor's scroll limit.
				height: 600,
			})
		})
	}
}

// TestBrowserSlugWarnings checks publication-aware confirmation without losing edits.
func TestBrowserSlugWarnings(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/slug-warnings.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserConfirmations exercises real styled confirmations and their default actions.
func TestBrowserConfirmations(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/confirmations.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserTags checks suggestions and browser recovery in both writing forms.
func TestBrowserTags(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/tags.js",
				startPath:  "/login",
				setup:      tagsBrowserHarness,
			})
		})
	}
}

func TestBrowserRelatedPosts(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "375", "390", "414", "520", "1100"} {
		t.Run(width, func(t *testing.T) {
			height := 0
			if width == "520" {
				height = 430
			}
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/related.js", startPath: "/post/create", authenticated: true, height: height,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					for _, post := range []Post{
						{Title: "A long target " + strings.Repeat("with wrapping words ", 8), Markdown: "Body"},
						{Title: "Private draft target", Markdown: "Body", Draft: true},
					} {
						if _, err := h.blog.persistPost(t.Context(), post); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Title: "Second target page", Slug: "second-target-page", Published: true}); err != nil {
						t.Fatal(err)
					}
					for i := range 9 {
						if _, err := h.blog.persistPost(t.Context(), Post{Title: "Capacity target " + strconv.Itoa(i), Markdown: "Body"}); err != nil {
							t.Fatal(err)
						}
					}
					return h
				},
			})
		})
	}
}

func TestBrowserSeries(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100"} {
		t.Run(width, func(t *testing.T) {
			var sourceID string
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/series.js", startPath: "/post/manage", authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					post := seriesPost(t, h, "Series starting point")
					sourceID = post.ID
					seriesPost(t, h, "Ferry")
					for i := range 28 {
						seriesPost(t, h, "Ferry notes "+strconv.Itoa(i))
					}
					for range 2 {
						seriesPost(t, h, "Ferry"+strings.Repeat(" crossing times", 6))
					}
					for _, post := range []Post{
						{Title: "Series target second", Markdown: "Body"},
						{Title: "Series target " + strings.Repeat("with a long wrapping title ", 5), Markdown: "Body"},
						{Title: "Series target private draft", Markdown: "Body", Draft: true},
					} {
						if _, err := h.blog.persistPost(t.Context(), post); err != nil {
							t.Fatal(err)
						}
					}
					return h
				},
				prepareScript: func(t *testing.T, _ *harness, source []byte) []byte {
					return []byte(strings.ReplaceAll(string(source), "SOURCE_ID", sourceID))
				},
			})
		})
	}
}

func TestBrowserSeriesRecovery(t *testing.T) {
	browser := requireFirefox(t)
	for _, mode := range []string{"pending", "recover_none", "stale_untouched", "stale", "removed", "series_only", "undo_removal", "last_member", "without_htmx"} {
		t.Run(mode, func(t *testing.T) {
			startPath := "/post/manage"
			if mode == "without_htmx" {
				startPath = "/test/series-editor"
			}
			var sourceID, collectionID string
			testBrowser(t, browser, "390", browserScenario{
				scriptFile: "testdata/series-recovery.js", startPath: startPath, authenticated: true,
				setup: func(t *testing.T) *harness {
					h := registeredHarness(t)
					h.login(t)
					first, second := seriesPost(t, h, "Review first"), seriesPost(t, h, "Review second")
					ids := []string{first.ID, second.ID}
					if mode == "last_member" {
						ids = ids[:1]
					}
					value, err := h.blog.writeSeries(adminWritingContext(t.Context()), Series{Title: "Review shared series"}, ids)
					if err != nil {
						t.Fatal(err)
					}
					collectionID, sourceID = value.ID, first.ID
					if mode == "pending" {
						sourceID = seriesPost(t, h, "Review unassigned").ID
					}
					return h
				},
				prepareScript: func(t *testing.T, _ *harness, source []byte) []byte {
					return []byte(strings.NewReplacer("TEST_MODE", mode, "SOURCE_ID", sourceID).Replace(string(source)))
				},
				routes: func(h *harness) map[string]http.HandlerFunc {
					routes := map[string]http.HandlerFunc{
						"/test/change-series": func(w http.ResponseWriter, r *http.Request) {
							value, err := h.blog.series.GetSeries(r.Context(), collectionID)
							if err != nil {
								t.Error(err)
								http.Error(w, "lookup failed", http.StatusInternalServerError)
								return
							}
							value.Title = "Changed in another editor"
							ids := seriesSelection(value).Posts
							if mode == "removed" {
								ids = []string{}
							}
							if _, err := h.blog.writeSeries(adminWritingContext(r.Context()), *value, ids); err != nil {
								t.Error(err)
								http.Error(w, "save failed", http.StatusInternalServerError)
								return
							}
							w.WriteHeader(http.StatusNoContent)
						},
					}
					if mode == "without_htmx" {
						routes["/test/series-editor"] = func(w http.ResponseWriter, r *http.Request) {
							http.Redirect(w, r, "/post/update/"+sourceID, http.StatusSeeOther)
						}
						routes["/assets/lib/htmx/htmx.min.js"] = func(w http.ResponseWriter, _ *http.Request) {
							w.Header().Set("Content-Type", "text/javascript")
						}
					}
					return routes
				},
			})
		})
	}
}
