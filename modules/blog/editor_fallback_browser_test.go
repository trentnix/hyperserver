package blog

import (
	"net/http"
	"os"
	"testing"
)

func TestBrowserEditorWithoutHTMX(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	if browser == "" {
		t.Skip("set HS_TEST_FIREFOX=firefox to check the editor without HTMX")
	}
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/editor-without-htmx.js", startPath: "/post/create", authenticated: true, earlyScript: true,
		setup: func(t *testing.T) *harness {
			h := registeredBrowserHarness(t)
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
	browser := os.Getenv("HS_TEST_FIREFOX")
	if browser == "" {
		t.Skip("set HS_TEST_FIREFOX=firefox to check sign-in recovery in the editor")
	}
	testBrowser(t, browser, "390", browserScenario{
		scriptFile: "testdata/picker-sign-in.js", startPath: "/post/create", authenticated: true,
		setup: func(t *testing.T) *harness {
			h := registeredBrowserHarness(t)
			h.login(t)
			post := seriesPost(t, h, "Recovery target")
			if _, err := h.blog.writeSeries(adminWritingContext(t.Context()), Series{Title: "Recovery series"}, []string{post.ID}); err != nil {
				t.Fatal(err)
			}
			return h
		},
	})
}
