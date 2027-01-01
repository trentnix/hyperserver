package blog

import "testing"

// TestBrowserSetup follows registration, verification, and login into the profile editor.
func TestBrowserSetup(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "2560"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/setup.js",
				startPath:  "/",
				setup:      setupBrowserHarness,
				routes:     setupBrowserRoutes,
			})
		})
	}
}

// TestBrowserAuthStyles compares authentication panels in full-page and HTMX responses.
func TestBrowserAuthStyles(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/auth-styles.js",
				startPath:     "/login",
				prepareScript: resetBrowserScript,
			})
		})
	}
}

// TestBrowserAuthChoices checks login and registration controls at each layout.
func TestBrowserAuthChoices(t *testing.T) {
	browser := requireFirefox(t)
	for _, scenario := range []struct {
		name, startPath      string
		email, setupComplete bool
	}{
		{"auth-choices-both", "/login?email=true", true, true},
		{"auth-choices-google", "/login?email=false", false, true},
		{"auth-choices-register-both", "/register?email=true", true, false},
		{"auth-choices-register-google", "/register?email=false", false, false},
	} {
		for _, width := range []string{"320", "390", "500", "767", "1100", "3440"} {
			t.Run(scenario.name+"/"+width, func(t *testing.T) {
				testBrowser(t, browser, width, browserScenario{
					scriptFile: "testdata/auth-choices.js",
					startPath:  scenario.startPath,
					setup:      authChoicesBrowserHarness(scenario.email, scenario.setupComplete),
				})
			})
		}
	}
}

// TestBrowserAdminNavigation keeps the page shell during management navigation.
func TestBrowserAdminNavigation(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/admin-navigation.js",
				startPath:  "/post/manage",
				setup:      adminNavigationBrowserHarness,
			})
		})
	}
}

// TestBrowserAccount checks the Account layout and inline password enrollment.
func TestBrowserAccount(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "390", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile:    "testdata/account.js",
				startPath:     "/auth/account",
				setup:         accountBrowserHarness,
				routes:        accountBrowserRoutes,
				authenticated: true,
			})
		})
	}
}

func TestBrowserUsers(t *testing.T) {
	browser := requireFirefox(t)
	for _, width := range []string{"320", "1100", "3440"} {
		t.Run(width, func(t *testing.T) {
			testBrowser(t, browser, width, browserScenario{
				scriptFile: "testdata/users.js",
				startPath:  "/login",
			})
		})
	}
}
