# HyperServer

HyperServer is an experimental Go framework for server-rendered applications with HTMX 4. It uses `net/http` handlers and `html/template` views. The included Markdown blog shows how a single handler can serve an ordinary form and update part of a page.

**[Run the blog](docs/blog/readme.md#run-locally)** · **[Build a tiny app](docs/quickstart.md)**

**Not production-ready.** Public APIs can change during `v0.x`. [Pin a revision](docs/compatibility.md) and test upgrades. See [security reporting](SECURITY.md).

<img src="docs/images/post-editor.png" width="49%" alt="Markdown editor in dark mode with a Preview button and a bulleted list of ferry tips."> <img src="docs/images/published-post.png" width="49%" alt="Published post “The first ferry to Bainbridge” with a “Before you board” heading, Colman Dock in bold and three tips.">

## From draft to reader in two minutes

Sign in with the Admin account you created during [local setup](docs/blog/readme.md#run-locally). If you’ve [invited a Poster](docs/blog/readme.md#users-and-invitations), they can follow the same steps.

1. Open **Posts → New post**. Use `⛴️` as a temporary title and leave **URL slug** blank. Type `Walk on at **Colman Dock**.` in the body. Choose **Preview**, then **Edit Markdown**.
2. Choose **Save draft**. The server can’t generate a slug from the ferry symbol. The [save handler](modules/blog/post_handlers.go#L188) returns an error to the [editor form](modules/blog/templates/post-editor.html). Your Markdown stays in place.
3. Change the title to **The first ferry to Bainbridge**. Choose **Publish**, then **Publish post**. The [published page](modules/blog/templates/posts.html) now has its own URL.
4. In a signed-out window, open `/posts`, search for `Bainbridge` and open the result. Press **Back** to return to the same search. The [browser test](modules/blog/testdata/search.js) checks this round trip.

A Poster can edit their own post. An Admin can also edit another author’s post and manage access through **Users**. See the [permission tests](modules/blog/users_test.go#L184).

## Building with HyperServer

Use the Go version in [go.mod](go.mod). Stateless applications can build without CGO. SQLite and race tests require CGO and a C compiler.

Inspired by [Pagoda](https://github.com/mikestefanello/pagoda), HyperServer packages startup, middleware, rendering and shutdown as a Go library. [Application setup](docs/application.md) shows how to select modules and optional authentication, session, storage and mail services. No ORM is required.

## Guides

| Topic | Guide |
| --- | --- |
| Configuration | [Files, environment overrides, signing keys, and email](docs/configuration.md) |
| Rendering | [Prepared views, composition, HTMX, and forms](pkg/components/readme.md) |
| HTTP | [TLS, proxies, middleware, body limits, and rate limits](docs/http.md) |
| Storage | [Providers, contracts, SQLite migrations, and cleanup](docs/storage.md) |
| Sessions | [Reading, saving, rotation, and serialization](pkg/services/session/readme.md) |
| Google login | [Configuration and account linking](docs/google-authentication.md) |
| Images | [Processing example](pkg/imaging/example_test.go) |
| Verification | [Tests](docs/testing.md) and [performance checks](docs/performance.md) |
| Deployment | [Local container rehearsal and recovery](docs/deployment.md) |

The framework, blog, and maintenance commands share one Go module. Run `go test ./...` and `go vet ./...` from the repository root. See [testing](docs/testing.md) for race, browser, and migration checks. Coding agents must follow [AGENTS.md](AGENTS.md).

## Feedback and license

Email design feedback to [trentnix@gmail.com](mailto:trentnix@gmail.com). HyperServer uses the [MIT License](LICENSE), copyright Trent Nix. Third-party components retain their own licenses.
