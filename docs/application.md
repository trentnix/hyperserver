# Application setup and modules

Start with [Hello](quickstart.md). Its [main.go](../examples/hello/main.go) shows how to serve one page without a database.

## Services and serving

1. Load [configuration](configuration.md) with `cfg, err := config.GetConfig()`. Check the error, then call `application.New(ctx, cfg, options)`. It validates settings, resolves paths and opens selected services.
2. In `Options.Modules`, configure layouts and [shared responses](../pkg/components/readme.md#shared-rendering-policy). Return a descriptor for each module. Give it a unique `Name` and a `New` factory that creates a fresh instance without I/O. Imports alone activate nothing.
3. Implement [handlers.Handler](../pkg/handlers/handlers.go). In `Init`, validate settings, open resources and [prepare views](../pkg/components/readme.md#prepare-views-once). In `Routes`, register patterns such as `GET /{$}` and return `routes.Err()`.
4. Serve `app.Handler` with `server.NewHTTPServer` and `app.Run`. The handler includes [standard middleware](http.md) and loads configured sessions and identities. Modules decide which routes require sign-in.

Set `Options.ContentSecurityPolicy` for your assets. An empty policy omits the header. To supply a `*slog.Logger`, call `ctx = logger.Set(ctx, log)` before `application.New`.

### Optional services

| To use | Supply |
| --- | --- |
| [Sessions](../pkg/services/session/readme.md) | `Options.SessionProviders` and an enabled store selected by `http.session.types.default`. |
| [Accounts](storage.md) | `Options.AccountProviders`, `auth.enabled: true` and an explicit `auth.accountStorage.provider`. |
| [Sign-in](#authentication-providers) | Accounts, revocable sessions, a provider, the auth module and site routes. |
| [Page notifications](../pkg/components/readme.md#messages) | Sessions and `app.renderNotifications: true`. A custom `ContentManager.LoadNotifications` takes precedence. |
| Mail | Configure `mail` or supply a mail client. Check [delivery requirements](configuration.md#registration-and-email). |

Use [configured](../pkg/services/configured) for built-in factories. If you pass an initialized service through `Options.Services`, its original owner closes it. Register resources opened in callbacks with `app.OnShutdown`.

## Module dependencies

When one module needs a service from another, declare a capability on their descriptors.

- The provider declares `Provides: []string{"post-storage"}` and returns the service from `Capabilities() map[string]any` after `Init`.
- The consumer declares `Requires: []handlers.Requirement{{Capability: "post-storage"}}`. In `BindDependencies`, call `handlers.GetDependency[T]` before the consumer’s `Init`. The provider owns the service.

Startup rejects missing or ambiguous requirements and cycles. Use `Options.ProviderSelections` to choose a provider by name. Set `Optional: true` to allow no match or `Multiple: true` with `GetDependencies[T]` to receive all matches. See the [dependency example](../pkg/handlers/example_test.go) and [page composition](../pkg/components/readme.md#compose-pages-from-loaded-modules).

## Optional module configuration

Implement `handlers.Configurable` to load settings before dependency binding. Here `Module` has a `settings Settings` field.

```go
type Settings struct {
	PageSize int `yaml:"pageSize"`
}

func (m *Module) Configuration() any { return &m.settings }
```

Set defaults in the factory. For a module named `news`, the framework reads `modules/news/config.yaml` under `app.workingDirectory`. Missing or empty files preserve defaults. Invalid or unreadable files stop startup. Apply constructor overrides and validate in `Init`. Keep runtime files out of source control.

## Shutdown and health

Release partial resources if `Init` fails. Implement `Shutdown(context.Context) error` for resources the module owns. `app.Run` drains requests, then closes modules in reverse dependency order, callback resources and services. If draining fails, it returns `server.ErrHTTPDrainIncomplete` and leaves services open. Wait for active handlers before cleanup or exit.

| Budget | Control |
| --- | --- |
| Shared startup deadline | `app.initializationTimeout`, default `10s`. An earlier parent deadline wins. |
| HTTP draining | `http.shutdownTimeout`, default `10s`. |
| Resource cleanup | `Shutdown()` allows `10s`. `ShutdownContext(ctx)` accepts a deadline. |

Use request contexts for I/O. To add health checks, serve `app.HealthHandler(runContext, timeout, checks...)` in place of `app.Handler`. Pass the application’s run context. `GET /health/live` and `GET /health/ready` bypass sessions and rate limits. Readiness checks supported account and session stores, then custom checks under one deadline. Checks must tolerate cancellation and concurrent calls.

To include SMTP connectivity, add `health.Check{Name: "mail", Run: app.Mail.CheckHealth}`. It tests only the TCP connection.

## Authentication providers

### Add email sign-in to Hello

Use [your copy of Hello](quickstart.md#make-it-yours) with CGO and a C compiler for SQLite. Keep the app on loopback for this exercise. Add `accounts.db*` to `.gitignore`.

**Configure storage.** In `config.yaml`, copy `http.session` from the [blog template](../config-template.yaml) under the existing `http` key. Copy the whole top-level `auth` block too. Keep both token lifetimes, the account connection and the default session store. The template enables email and leaves Google disabled.

**Local use only.** Anyone who can reach this app can register without verifying email. To require verification, set `auth.registerRequiresVerification: true` and configure [mail](configuration.md#registration-and-email). For local delivery, copy the template’s `mail` block and start [Mailpit](blog/readme.md#run-locally). Password reset also needs mail.

**Select the modules.** Add these imports in `main.go`.

```go
import (
	"github.com/trentnix/hyperserver/auth"
	authmiddleware "github.com/trentnix/hyperserver/auth/middleware"
	_ "github.com/trentnix/hyperserver/auth/modules/email"
	"github.com/trentnix/hyperserver/pkg/services/configured"
)
```

Add these fields to `application.Options` in `newApplication`. Keep the existing security policy and layouts. If you moved the greeting to `/hello`, set `app.ContentManager.HomeURL = "/hello"` in `Modules`.

```go
AccountProviders: configured.AccountProviders(cfg),
SessionProviders: configured.SessionProviders(cfg),
```

Replace the return statement in `Modules` with the following. The manager is optional when auth is disabled, as it is in Hello’s tests.

```go
return []handlers.Descriptor{
	application.AuthModule(),
	{
		Name: "greeting",
		Requires: []handlers.Requirement{
			{Capability: auth.ManagerCapability, Optional: !cfg.Auth.Enabled},
		},
		New: func() handlers.Handler {
			return &greeting{
				requireLogin: authmiddleware.RequireAuthentication(app.Accounts, app.ContentManager),
			}
		},
	},
}, nil
```

**Bind the manager.** Replace the `greeting` type and add this method. The framework calls it before `Init`.

```go
type greeting struct {
	view         *content.View
	auth         *auth.AuthManager
	requireLogin func(http.Handler) http.Handler
}

func (m *greeting) BindDependencies(d handlers.Dependencies) error {
	var err error
	m.auth, err = handlers.GetDependency[*auth.AuthManager](d, auth.ManagerCapability)
	return err
}
```

**Register the site routes.** Insert this code before `return routes.Err()` in `greeting.Routes`. Keep these paths. `Submissions` applies auth limits and diagnostics to POSTs.

```go
if m.auth != nil {
	pages, err := m.auth.PageHandlers(routes)
	if err != nil {
		return err
	}
	routes.Handle("GET /login", pages.Login)
	pages.Submissions.Handle("POST /login", pages.LoginSubmit)
	routes.Handle("GET /register", pages.Registration)
	pages.Submissions.Handle("POST /register", pages.RegistrationSubmit)
	private := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Signed in"))
	})
	routes.Handle("GET /private", m.requireLogin(private))
}
```

In `templates/page.html`, wrap the greeting heading and form in `{{if eq .PartialName "hello.greeting"}}` and `{{end}}`. Leave `{{renderPartial .PartialName .}}` outside the condition so the same layout can display the sign-in form.

**Try it.** Run `go mod tidy`, `go test ./...` and `go run .` in your copy. Open [/private](http://127.0.0.1:8080/private) while signed out. You should reach `/login`. Submit an invalid email. The error stays in the form and the password clears. With JavaScript disabled the same error appears on a full page. [Register](http://127.0.0.1:8080/register), sign in and revisit `/private` to see “Signed in”.

If storage opens but `/login` returns 404, check that you selected `application.AuthModule()` and registered the site routes. With `auth.enabled: false`, the constructor skips auth before resolving dependencies. Sessions can still run independently.

### Choose providers and policy

Import the providers you support and enable them under `auth.services.<provider>.enabled`. For [Google](google-authentication.md), import `_ "github.com/trentnix/hyperserver/auth/modules/google"` and configure the callback and credentials.

By default the application uses `auth.Registered()`. To supply the whole catalog yourself, use named imports and set this field in `application.Options`. Alias the email package as `email` because it declares its name as `auth`.

```go
AuthProviders: func(context.Context, *application.Application) ([]auth.Descriptor, error) {
	return []auth.Descriptor{email.Provider(), google.Provider()}, nil
},
```

Use `Options.AuthPolicy` for admission, registration and login behavior. Enforce permissions in your handlers.

### Custom auth providers

Implement [auth.AuthService](../auth/auth_service.go) and supply an `auth.Descriptor`. Create fresh instances without I/O. Validate settings and prepare templates in `Init`. Use the supplied services because providers have no shutdown hook.

The hidden `provider` field selects the login or registration handler. Follow the [email provider](../auth/modules/email/email_auth.go) for inline forms and the [Google provider](../auth/modules/google/flow.go) for redirects. Check admission before creating or linking accounts and registration availability before signup. Recheck both as applicable on callbacks.

For external identities, validate the protocol and consume single-use, browser-bound state before calling `auth.ExternalAccounts.Resolve` with the original intent. Matching email addresses never link accounts automatically.

## Explicit setup

For a custom lifecycle or HTTP stack, use the lower-level APIs.

1. Create the core server with `server.NewApplicationServer(cfg)`. Resolve paths, open services and register cleanup with `app.OnShutdown`.
2. Configure rendering, then call `handlers.Setup(ctx, app, nil, catalog, selections)`. `application.New` already does this for you.
3. Wrap the mux with `authmiddleware.LoadSessionManagement(accounts, sessions)` or `session.WithSessionManager(sessions)`, then `middleware.Web`.
4. Use `server.NewHTTPServer` and `app.Run`. The preparation callback returns the server and listener before serving starts. If you manage HTTP yourself, drain requests before calling `Shutdown`.

## Blog setup

The [blog application](../cmd/web/application.go) requires email verification, sets `Options.AuthPolicy` and calls [Site.Configure](../modules/blog/site.go) before returning the blog, auth and analytics descriptors.
