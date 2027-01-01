# Contributing to the HyperServer blog

See the [blog guide](../../docs/blog/readme.md) for local setup and the [repository guidance](../../AGENTS.md) for framework conventions.

## Application boundaries

- [cmd/web](../../cmd/web/application.go) selects services, authentication providers and modules. [Site.Configure](site.go) prepares shared rendering and checks the blog’s dependencies. Create one `Site` per application.
- Keep editorial rules, roles and themes in the blog. Enforce permissions on the server. Posters can manage only their own posts. Edits and restores must preserve authorship.
- Every blog role requires proof of email ownership. When changing authentication, check first-time setup and existing accounts. Cover email registration with verification and Google-only startup without mail.

## Where code lives

Keep HTTP handlers, authorization, transactions and storage in this package. The blog’s internal packages own the following work.

- [components](internal/components) parses and renders Markdown and content components, including editor forms.
- [linkpreview](internal/linkpreview) fetches public URLs and reads bounded preview metadata.
- [media](internal/media) validates uploads, processes images and identifies stored files.
- [writing](internal/writing) shares validation errors, JSON handling, URL rules, slugs and local times across features.

## Rendering and editing

- Share markup and navigation behavior across themes. Use CSS for visual differences and check light and dark modes at narrow and wide viewport sizes.
- Check full-page loads, HTMX navigation, browser history and keyboard interaction. Preserve unsaved editor content through previews and validation failures. Keep draft saves separate from publication and reject stale edits.

## Testing

Run `go test ./modules/blog/...` from the repository root. [Browser scenarios](../../docs/testing.md#browser-tests) use isolated data. Firefox runs the full suite. Chromium also runs the keyboard accessibility and component placement checks. To check [reader appearance and theme previews](browser_reading_test.go), run

```sh
HS_TEST_FIREFOX=firefox go test -v ./modules/blog -run '^TestBrowser(ReaderAppearance|ThemePreview)$' -count=1
```
