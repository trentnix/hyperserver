package blog

import "testing"

// TestBrowserEditorHistory checks editor initialization after history restoration.
func TestBrowserEditorHistory(t *testing.T) {
	browser := requireFirefox(t)
	testBrowser(t, browser, "1100", browserScenario{
		scriptFile: "testdata/editor-history.js",
		startPath:  "/login",
		setup:      editorHistoryBrowserHarness,
	})
}

// TestBrowserRevisions follows full-page history, loading, recovery, and explicit
// saving with the real editor. History must never open inside an editor dialog.
func TestBrowserRevisions(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/revisions.js",
				startPath:     "/login",
				prepareScript: revisionBrowserScript(2),
			})
		})
	}
}

// TestBrowserRevisionRestore applies saved writing directly and selects the new history entry.
func TestBrowserRevisionRestore(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/revision-restore.js",
				startPath:     "/login",
				prepareScript: revisionBrowserScript(2),
			})
		})
	}
}

// TestBrowserRevisionNavigation keeps long history lists and scroll positions intact during selection.
func TestBrowserRevisionNavigation(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/revision-navigation.js",
				startPath:     "/login",
				prepareScript: revisionBrowserScript(40),
			})
		})
	}
}

// TestBrowserDraftRecovery checks unsaved-edit warnings and browser-local recovery.
func TestBrowserDraftRecovery(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:  "testdata/draft-recovery.js",
				startPath:   "/login",
				allowFrames: true,
			})
		})
	}
}

func TestBrowserPageParentRecovery(t *testing.T) {
	testBrowser(t, requireFirefox(t), "1100", browserScenario{
		scriptFile: "testdata/page-parent-recovery.js", startPath: "/pages/create", authenticated: true,
		setup: func(t *testing.T) *harness {
			h := registeredHarness(t)
			h.login(t)
			for _, slug := range []string{"draft-parent", "existing", "moved"} {
				if _, err := h.blog.persistPage(t.Context(), Page{Title: slug, Slug: slug, ChildrenDisplay: "hidden"}); err != nil {
					t.Fatal(err)
				}
			}
			return h
		},
	})
}

// TestBrowserProfile checks profile edits across the header, favicon, and theme.
func TestBrowserProfile(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/profile.js",
				startPath:  "/login",
			})
		})
	}
}

// TestBrowserProfileHistory checks responsive previews, stable selection, and explicit restoration.
func TestBrowserProfileHistory(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/profile-history.js",
				startPath:  "/login",
				setup:      profileHistoryBrowserHarness,
			})
		})
	}
}
