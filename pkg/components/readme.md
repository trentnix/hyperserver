# Rendering and forms

One handler can render a full page or replace part of it with HTMX. Both responses use the same partial. [Follow a request through Hello](../../docs/quickstart.md#follow-a-request).

## Prepare views once

In [application setup](../../docs/application.md#services-and-serving), register page and fragment layouts that call `{{renderPartial .PartialName .}}`. In your module’s `Init`, prepare the named partial with the content manager `cm` and an `fs.FS` such as `embed.FS`.

```go
view, err := content.PrepareView(cm, "home",
	content.TemplatePath{FS: templateFiles, Path: "templates/home.html"})
if err != nil {
	return err
}
```

Store the view on the module. Create fresh response data in the handler.

```go
page := view.Content(r, data)
if err := page.Render(w, r); err != nil {
	page.HandleRenderError(w, r, "Unable to render the page", err)
}
```

Preparation checks both template sets for the partial. `Render` buffers the HTML before writing. `HandleRenderError` avoids sending a second response if delivery fails.

## Forms

The [contact form](../../internal/test/web/testdata/templates/partials/contact-form.html) sends ordinary and HTMX submissions to the same [POST handler](../../internal/test/web/contact_fixture_test.go).

```html
<section id="contact">
  <form method="post" action="/contact" hx-post="/contact"
        hx-target="#contact" hx-swap="outerHTML">
    <!-- Fields, validation errors and submit button -->
  </form>
</section>
```

The handler’s `ContactForm` embeds `form.Form`. `Bind` copies parsed fields and `Validate` returns plain-text errors keyed by field name.

Pass the same form to the view and validator.

```go
contactForm := &ContactForm{}
page := contactView.Content(r, contactForm)

if err := form.ParseAndValidate(r, contactForm); err != nil {
	form.HandleFormError(w, r, page, contactForm, "Unable to process submission", err)
	return
}

// Save the validated submission and handle the operation's result.
```

On validation failure, show the submitted values and field errors together. Leave passwords blank. Keep the target ID on the returned section so the next HTMX submission works. An ordinary submission gets that section inside the page layout.

`HandleFormError` renders field errors inline and rejects [parsing failures](../../docs/http.md#responses-and-body-limits) without echoing submitted values. For other failures it logs the error and displays your public message.

## HTMX responses

Use `page.IsFragment()` to decide which markup to return. Some HTMX requests, including `hx-select`, need a full page.

| Request | Default render | `page.RedirectURL = "/saved"` |
| --- | --- | --- |
| Ordinary or history restoration | Full page | 303 with `Location` |
| HTMX with `HX-Request-Type: full` | Full page | 200 with `HX-Redirect` |
| HTMX fragment | Partial | 200 with `HX-Redirect` |

For redirects, set `page.RedirectURL` to a local path. Redirects skip templates and notifications. For validation errors, the bundled HTMX swaps form HTML with either 200 or 422.

Set response instructions before rendering. Only fragment requests use them.

```go
page.HTMX.Response = &htmx.Response{
	Trigger:  "saved",
	Retarget: "#editor",
	Reswap:   "outerHTML",
}
```

- To trigger an event without a swap, use `&htmx.Response{NoContent: true, Trigger: "saved"}`. For a 204 on every request, set `page.ResponseStatusCode = http.StatusNoContent`.
- To update another region, set `page.OutOfBand = []string{"notice"}`. The named partial shares the main view’s data and supplies its own `hx-swap-oob` markup.
- In HTMX 4, opt into inheritance with `hx-target:inherited="#content"` or `hx-boost:inherited="true"`.

Pages and fragments default to [no-store](../../docs/http.md#responses-and-body-limits). Use `http.ResponseWriter` directly for streaming and downloads.

### Browser errors

HTMX swaps HTML errors into the target. Return only markup that belongs there. For connection failures and non-HTML errors, register the [optional error script](htmx/errors.js).

```go
routes.HandleFunc("GET /js/htmx-errors.js", htmx.ServeErrorScript)
```

Load it after HTMX in the page layout.

```html
<script src="/js/htmx-errors.js" defer></script>
<div data-request-errors></div>
```

The script preserves inputs and shows an alert near the form or in the fallback container. It displays plain-text errors directly. It never retries a submission because the change may already have succeeded. Keep scripts in the layout. The error script removes script elements from swapped fragments.

## Messages

Set `Content.Messages` or `Content.Notifications` for one response. For messages that survive a redirect, enable [sessions](../services/session/readme.md) and `app.renderNotifications`. Display the loaded notifications in your templates.

```go
// Before redirecting after a successful operation
if err := flash.AddSuccessNotification(w, r, "Your settings were saved."); err != nil {
	// The operation succeeded, but its notification could not be stored.
	logger.LogRequestError(r, err)
}
```

Rendering acknowledges notifications after the templates succeed and before writing headers. HEAD, redirects, refreshes, empty responses and failed templates leave them queued. Overlapping requests can show a notification twice.

For explicit setup, set `contentManager.LoadNotifications = flash.LoadNotifications`. Use [flash.LoadErrorNotifications](../services/flash/notifications.go) to display and acknowledge errors only.

## Shared rendering policy

Configure `content.Manager` before preparing views. `AddLayout`, `AddContent` and `AddComponent` append paths. The corresponding `Register*` methods replace them. Use `content.PageType` for pages and `content.HTMXType` for fragments.

For shared HTML responses, configure three named partials during startup.

```go
err := content.ConfigureResponses(cm, content.ResponseTemplates{
	Message:         "message",
	Error:           "error",
	NotFound:        "not-found",
	NotFoundMessage: "That page could not be found.",
}, content.TemplatePath{FS: templateFiles, Path: "templates/responses.html"})
```

Return any error to the caller. Each partial receives the public message as `.Data`. All three can use the same partial. `handlers.Setup` prepares these templates before module initialization. The helper installs response handlers without registering routes. See the [blog setup](../../modules/blog/presentation.go).

## Reuse a template set

For partials in the same files, call `content.PrepareTemplates` once. Select a view with `templates.View("notes.list")` or validate several together with `templates.Views("notes.list", "notes.detail")`.

### Select layouts

Call `templates.WithLayouts("site.compact", "")` during initialization to select a different page layout and keep the fragment layout. It returns a new set that shares the parsed templates. Check the error before creating views from it.

## Compose pages from loaded modules

To build a dashboard, define a [module capability](../../docs/application.md#module-dependencies) that supplies a component name and template paths. Use `Multiple: true` to collect all providers. In `Init`, prepare their templates together. Qualify names such as `news.summary` to avoid collisions.

For each request, select the components the visitor may see. Put an ordered slice of these values in `Content.Data`.

```go
type Component struct {
	Name string
	Data any
}
```

```gotemplate
{{define "dashboard"}}
    {{range .Data}}{{renderPartial .Name .}}{{end}}
{{end}}
```

Each partial reads its own `.Data`. HTMX can refresh the whole dashboard or a single component. See the [working example](../../internal/test/web/composition_test.go).

For independent template sets, use `View.RenderPartial`. Use `View.RenderFragment` to skip `BuildLayoutData` when a component only needs its data and request metadata.
