# HyperServer

HyperServer is an experimental Go framework for server-rendered applications with HTMX 4. One `net/http` handler can render a full page or replace part of it using the same `html/template` partial.

**[Build a tiny app](docs/quickstart.md)** · **[Run the blog](docs/blog/readme.md#run-locally)**

You choose the routes, templates and business rules. HyperServer prepares views, connects modules, applies middleware and shuts down services after requests finish. A stateless app needs no database, sign-in service or C compiler.

Use the Go version in [go.mod](go.mod). SQLite requires CGO and a C compiler. **HyperServer is not production-ready.** [Pin a revision](docs/compatibility.md) and test upgrades during `v0`. See [security reporting](SECURITY.md).

## Build an application

- [Follow a request](docs/quickstart.md#follow-a-request) from a form to the HTML the browser replaces.
- [Set up modules and routes](docs/application.md) and [load configuration](docs/configuration.md).
- [Render pages, forms and HTMX responses](pkg/components/readme.md).

## Add services

- [Sessions](pkg/services/session/readme.md) and [account storage](docs/storage.md)
- [Email sign-in](docs/application.md#authentication-providers) and [Google sign-in](docs/google-authentication.md)
- [Image processing example](pkg/imaging/example_test.go)

## Test and operate

- [HTTP limits, TLS and proxies](docs/http.md)
- [Shutdown and health checks](docs/application.md#shutdown-and-health)
- [Testing](docs/testing.md) and [performance checks](docs/performance.md)

## See it in the blog

<img src="docs/images/post-editor.png" width="49%" alt="Markdown editor in dark mode with a Preview button and a bulleted list of ferry tips."> <img src="docs/images/published-post.png" width="49%" alt="Published post “The first ferry to Bainbridge” with a “Before you board” heading, Colman Dock in bold and three tips.">

[Publish a post](docs/blog/readme.md#publish-a-post) to see how validation preserves your draft and how search works with browser history. Explore the [application code](cmd/web/application.go) or try the [local blog rehearsal](docs/deployment.md).

## Feedback and license

Inspired by [Pagoda](https://github.com/mikestefanello/pagoda). Email design feedback to [trentnix@gmail.com](mailto:trentnix@gmail.com). HyperServer uses the [MIT License](LICENSE), copyright Trent Nix. Third-party components retain their own licenses.
