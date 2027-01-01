# Testing and browser diagnostics

Run commands from the repository root with the Go version in [go.mod](../go.mod). SQLite and race tests require CGO and a C compiler.

Unit tests live beside the code. Framework HTTP integration tests use public APIs in [internal/test/web](../internal/test/web). Run `go test ./modules/blog/...` to include the [blog](../modules/blog) and its internal packages.

Run:

```sh
go test ./...
go vet ./...
go test -race -timeout=25m ./...
```

The [CI workflow](../.github/workflows/ci.yml) runs these checks on pushes to `main` and on pull requests. Browser checks run in an independent job, so a browser failure does not prevent race checks. All required jobs must pass. See [AGENTS.md](../AGENTS.md) for working agreements and regression-test guidance.

[Container recovery and soak tests](deployment.md#start-and-test) are opt-in. Ordinary Go test runs and CI skip them. Never run failure/recovery tests alongside a soak test or against real data.

CI also builds the core and `application.New` without CGO. The [stateless fixture](../internal/test/stateless/application_test.go) covers full pages, HTMX fragments, history restoration, and HTML escaping without storage. Dependency checks keep concrete storage and authentication providers out of `pkg/application` and optional services out of the core.

## Standalone quickstart

The [Hello example](../examples/hello) has its own Go module, so the root test command skips it. Its [tests](../examples/hello/main_test.go) check that the configuration template loads with `127.0.0.1:8080`. Handler tests cover the form, both scripts, full pages, HTMX fragments, and history restoration.

[CI](../.github/workflows/ci.yml) tests a temporary copy against the checkout. The [published dependency check](../.github/workflows/quickstart.yml) tests the pinned revision on pull requests that change the example or its workflow, weekly, and on demand. To test the pin locally, run this from the repository root.

```sh
cd examples/hello
GOWORK=off CGO_ENABLED=0 go test ./...
```

## Framework fixtures

- [HTTP fixtures](../internal/test/web/module_fixture_test.go) retain ordinary and HTMX forms, error responses, notifications, authenticated navigation, and optional authentication. Templates and browser assets live under `internal/test/web/testdata`.
- [Provider replacement](../internal/test/web/provider_replacement_test.go) injects account, session, mail, and form-storage doubles through public APIs. [Independent storage](../internal/test/web/storage_test.go) checks failure isolation.
- [Application tests](../pkg/application) cover optional services, module selection, startup failure cleanup, readiness, and borrowed-resource ownership.
- [Lifecycle integration tests](../pkg/application/run_drain_test.go) cover HTTP/TLS draining, drain deadlines, and resource cleanup. [Shared-pool tests](../pkg/handlers/storage_initialization_test.go) cover dependency order and native queries.
- Account and session packages cover provider contracts and migration behavior. Set `HS_TEST_MIGRATE` to the pinned migration CLI to include its integration tests. See [storage maintenance](storage.md#account-schema-migrations).

## Browser tests

Ordinary Go tests skip browser scenarios unless a supported browser setting is present. Run the blog and framework checks in Firefox:

```sh
HS_TEST_FIREFOX=firefox go test ./modules/blog -run '^TestBrowser' -count=1 -timeout=30m
HS_TEST_FIREFOX=firefox go test -count=1 -timeout=10m ./internal/test/web -run '^TestBrowser(SiteErrors|NativeForms|ResponseDispatch|History|ErrorReporting)$'
```

An independent Chromium job runs the shared error, form, response, navigation, and history scenarios. Use Chrome or Chromium with an isolated temporary profile:

```sh
HS_TEST_CHROMIUM=google-chrome go test -count=1 -timeout=5m ./internal/test/web -run '^TestBrowser(SiteErrors|ResponseDispatch|History)$'
```

The blog's keyboard accessibility and component placement checks also run in Chromium. Other blog scenarios require Firefox. If both browser settings are present, Firefox takes precedence.

```sh
HS_TEST_CHROMIUM=google-chrome go test -count=1 ./modules/blog -run '^TestBrowser(Accessibility|ComponentPlacement)$'
```

Blog scenarios use isolated data. Group scenarios by workflow in `browser_*_test.go`, such as [reading](../modules/blog/browser_reading_test.go) and [editing](../modules/blog/browser_editor_test.go). [browser_fixture_test.go](../modules/blog/browser_fixture_test.go) owns browser startup, reporting, and cleanup.

The [browser dependency check](../.github/workflows/browser-dependencies.yml) flags version differences without updating assets. See the [library inventory](../modules/blog/static/lib/README.md).

When [updating HTMX](../internal/test/web/testdata/js/vendor/htmx/README.md), use the same build in the HTTP fixtures, blog, and Hello example. CI compares all three files byte for byte. Test both browser engines. For PDF.js, keep the browser and worker modules on the same version and run the PDF browser checks.

### Blog accessibility

Run focused checks for keyboard focus, form labels, and responsive controls:

```sh
HS_TEST_FIREFOX=firefox go test ./modules/blog -run '^TestBrowserAccessibility$' -count=1
```

Automated checks do not establish accessibility compliance. Before release, also check:

- Keyboard-only navigation with Tab, Shift+Tab, Enter, Space, arrow keys, and Escape. Include the editor, menus, scheduling controls, and dialogs.
- A screen reader with forms, validation errors, search results, and history previews. Confirm that labels and updates make sense when spoken.
- Browser zoom at 200% and 400%, increased text size, and high-contrast settings. Controls and focus indicators must remain visible.
- Safari on iOS and Chrome on Android with the on-screen keyboard open. Desktop tests at mobile widths do not verify touch behavior or mobile browser chrome.

## Startup diagnostics

Set `HS_TEST_BROWSER_ARTIFACTS` to retain local startup logs and available crash reports. CI keeps those artifacts for seven days. To reproduce a startup failure, manually run CI with `browser_diagnostics` enabled. It repeats `TestBrowserErrorReporting` ten times with fresh profiles. If Firefox sends no requests but the independent server probe succeeds, investigate browser startup first.
