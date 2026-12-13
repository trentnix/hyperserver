package blog

import (
	"os"
	"testing"
)

func TestBrowserEditorRequestLifecycle(t *testing.T) {
	browser := os.Getenv("HS_TEST_FIREFOX")
	if browser == "" {
		t.Skip("set HS_TEST_FIREFOX=firefox to check overlapping editor requests")
	}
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
