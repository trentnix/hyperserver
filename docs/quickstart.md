# Build a tiny app

The [Hello example](../examples/hello) serves a greeting from a single Go handler. It includes HTMX and needs no database, sign-in, or C compiler. Its [Go module](../examples/hello/go.mod) pins a published HyperServer revision. `GOWORK=off` uses that revision even in a workspace.

## Run it

Use the Go version in the example’s `go.mod`. From the HyperServer repository root, run the following commands. They preserve any existing `config.yaml`.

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

The [tests](../examples/hello/main_test.go) check all three responses through `app.Handler` without opening a port.

## Make it yours

From the HyperServer repository root, copy the example into a new sibling directory. These commands use Git and tar to copy tracked files, including `.gitignore`. They leave local settings behind.

```sh
mkdir ../myapp &&
  git archive HEAD:examples/hello | tar -xf - -C ../myapp
```

After the copy succeeds, set your module path and run the tests. Replace `example.com/myapp` with your path.

```sh
cd ../myapp
go mod edit -module=example.com/myapp
test -e config.yaml || cp config-template.yaml config.yaml
go test ./...
```

To serve the greeting at `/hello`, change `GET /{$}` to `GET /hello` in `main.go`. Set both `action` and `hx-get` to `/hello` in `templates/page.html`. In `main_test.go`, change the request to `/hello?name=Reader` and update both expected attributes. Run `go test ./...` again, start with `go run .` and open <http://127.0.0.1:8080/hello>.

Next, [set up your application](application.md) or [add sign-in](application.md#authentication-providers).
