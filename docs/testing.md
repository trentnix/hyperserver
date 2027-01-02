# Testing and browser diagnostics

Run from the repository root with the Go version in [go.mod](../go.mod). SQLite and race tests require CGO and a C compiler.

```sh
go test ./...
go vet ./...
go test -race -timeout=25m ./...
```

[CI](../.github/workflows/ci.yml) runs these checks, tests the [stateless framework](../internal/test/stateless/application_test.go) without CGO and runs browsers separately. [Container recovery and soak tests](deployment.md#start-and-test) are opt-in. Run them separately against disposable data.

## Standalone quickstart

[Hello](../examples/hello) has its own module. Root tests skip it. To test its pinned dependency, run

```sh
(cd examples/hello && GOWORK=off CGO_ENABLED=0 go test ./...)
```

CI also tests Hello against the checkout. The [published dependency check](../.github/workflows/quickstart.yml) tests the pin weekly and on relevant pull requests. Try documentation examples in a [fresh copy](quickstart.md#make-it-yours) and check what readers should see.

## Framework fixtures

Use the [HTTP fixtures](../internal/test/web/module_fixture_test.go) for ordinary forms, HTMX, authentication and notifications. See [provider replacement](../internal/test/web/provider_replacement_test.go) for test doubles and [lifecycle tests](../pkg/application/run_drain_test.go) for shutdown. Set [HS_TEST_MIGRATE](storage.md#account-schema-migrations) to include migration CLI tests.

## Browser tests

Browser scenarios use isolated data and skip unless you select a browser. Firefox runs the full suite and takes precedence if both settings are present.

```sh
HS_TEST_FIREFOX=firefox go test ./modules/blog -run '^TestBrowser' -count=1 -timeout=30m
HS_TEST_FIREFOX=firefox go test -count=1 -timeout=10m ./internal/test/web -run '^TestBrowser(SiteErrors|NativeForms|ResponseDispatch|History|ErrorReporting)$'
```

Chromium covers shared framework behavior, keyboard accessibility and component placement.

```sh
HS_TEST_CHROMIUM=google-chrome go test -count=1 -timeout=5m ./internal/test/web -run '^TestBrowser(SiteErrors|ResponseDispatch|History)$'
HS_TEST_CHROMIUM=google-chrome go test -count=1 -timeout=3m ./modules/blog -run '^TestBrowser(Accessibility|ComponentPlacement)$'
```

Group blog scenarios by workflow, such as [reading](../modules/blog/browser_reading_test.go) and [editing](../modules/blog/browser_editor_test.go). The [fixture](../modules/blog/browser_fixture_test.go) manages startup, reporting and cleanup.

When [updating HTMX](../internal/test/web/testdata/js/vendor/htmx/README.md), use identical builds in the fixtures, blog and Hello. Test both browsers. Keep PDF.js and its worker at the same version and run the PDF scenarios. The [dependency check](../.github/workflows/browser-dependencies.yml) flags updates to [bundled libraries](../modules/blog/static/lib/README.md).

### Blog accessibility

```sh
HS_TEST_FIREFOX=firefox go test ./modules/blog -run '^TestBrowserAccessibility$' -count=1
```

Also check keyboard navigation and focus, screen reader announcements for errors and updates, high contrast and zoom at 200% and 400%. Try the editor with the on-screen keyboard open in iOS Safari and Android Chrome.

## Startup diagnostics

Set `HS_TEST_BROWSER_ARTIFACTS` to retain startup logs and available crash reports. CI keeps them for seven days. To investigate intermittent failures, run CI with `browser_diagnostics` enabled. It repeats `TestBrowserErrorReporting` ten times with fresh profiles. If Firefox sends no requests but the server probe succeeds, check browser startup first.
