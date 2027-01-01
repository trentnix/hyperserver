# Build a tiny app

The [Hello example](../examples/hello) serves a greeting from a single Go handler. It includes HTMX and needs no database, sign-in, or C compiler. Its [Go module](../examples/hello/go.mod) pins a published HyperServer revision, so you can copy the directory into a project of your own.

## Run it

Use the Go version in the example’s `go.mod`. From the repository root, run these commands. The copy step preserves any existing local settings.

```sh
cd examples/hello
test -e config.yaml || cp config-template.yaml config.yaml
GOWORK=off CGO_ENABLED=0 go run .
```

Open <http://127.0.0.1:8080/>, enter a name, and choose **Greet**. Only the greeting changes. Disable JavaScript and reload to try the same form with a full page request. Stop the server with Ctrl+C.

## Follow a request

1. The [page template](../examples/hello/templates/page.html) submits a GET request to `/`. HTMX targets the element with `id="greeting"`.
2. The [handler](../examples/hello/main.go) reads the name and renders the [greeting](../examples/hello/templates/greeting.html) through a prepared view. Go escapes the name in both the input and the greeting.
3. An ordinary request or a history restore gets the whole page. An HTMX form submission gets the [fragment](../examples/hello/templates/fragment.html), which replaces the greeting.

Try changing the greeting text and restarting the server. Go embeds the templates and scripts at build time.

See the [example tests](../examples/hello/main_test.go) for the three responses and [application setup](application.md) for modules, optional services, and shutdown.
