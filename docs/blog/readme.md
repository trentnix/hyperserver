# Blog

The blog demonstrates Markdown publishing, nested pages, media, search and RSS. Run one instance per content database and uploads directory on Linux, macOS or BSD.

## Run locally

Use the Go version in [go.mod](../../go.mod), CGO and a C compiler. The email walkthrough uses Docker for Mailpit.

From the repository root, copy the [application](../../config-template.yaml) and [blog](../../modules/blog/config-template.yaml) templates. Skip this step if you already have a [configuration](../configuration.md). A root `config.yaml` takes precedence.

```sh
test -e config.yaml || cp config-template.yaml config.yaml
test -e modules/blog/config.yaml || cp modules/blog/config-template.yaml modules/blog/config.yaml
```

Set `adminEmail` in `modules/blog/config.yaml`. Only this address can register during setup. For [Google alone](#use-google-instead), configure it now and skip Mailpit.

Start Mailpit to capture verification emails. Keep these ports and test credentials on loopback.

```sh
docker run --rm --name blog-mailpit \
  -p 127.0.0.1:1025:1025 -p 127.0.0.1:8025:8025 \
  -e MP_SMTP_AUTH_ACCEPT_ANY=1 -e MP_SMTP_AUTH_ALLOW_INSECURE=1 \
  axllent/mailpit@sha256:1f1a10999bb1ff72519f4d2693b1e08d878dd90f3beeb6abb5ecf1889f960721
```

In another terminal, start the blog from the repository root.

```sh
go run ./cmd/web
```

Stop with Ctrl+C. Restart after configuration changes.

### Register by email

1. Open [the blog](http://127.0.0.1:8080/) and register with `adminEmail`.
2. Follow the link in [Mailpit](http://127.0.0.1:8025/) and choose **Verify email address**.
3. Sign in, add your display name and bio in **Site Profile**, then choose **Save profile**.

If the email is missing, check Mailpit, sign in and choose **Send verification email**. With the supplied settings, [readiness](http://127.0.0.1:8080/health/ready) returns 503 while Mailpit is offline.

### Use Google instead

[Configure Google](../google-authentication.md) and choose **Sign up with Google** using the [eligible address](../google-authentication.md#first-time-setup) in `adminEmail`. Registration opens **Site Profile**. Connect existing administrators before disabling email sign-in.

## Publish a post

Sign in as an Admin or Poster.

1. Open **Posts → New post**. Use `⛴️` as a temporary title and leave **URL slug** blank. Type `Walk on at **Colman Dock**.` in the body. Choose **Preview**, then **Edit Markdown**.
2. Choose **Save draft**. The [save handler](../../modules/blog/post_handlers.go#L189) can’t generate a slug from the ferry symbol. The [editor](../../modules/blog/templates/post-editor.html) shows the error and keeps your Markdown.
3. Change the title to **The first ferry to Bainbridge**. Choose **Publish**, then **Publish post**. The [published page](../../modules/blog/templates/posts.html) has its own URL.
4. In a signed-out window, open `/posts`, search for `Bainbridge` and open the result. Press **Back** to return to the same search. The [browser test](../../modules/blog/testdata/search.js) checks this round trip.

## Guides

- [Write, schedule and restore content](content.md)
- [Add components](components.md) and [manage images](media.md)
- [Back up and recover the blog](backup.md)
- [Develop a component](component-development.md), [run tests](../testing.md) or [rehearse deployment](../deployment.md)

## Users and invitations

| Role | Access |
| --- | --- |
| Admin | All posts, pages, site settings, media, and users. |
| Poster | Create, publish, schedule, edit, and delete their own posts. Upload images in the post editor. |

[Restoring a post](../../modules/blog/users_test.go#L182) preserves ownership. To invite others, enable `multiUser` in the blog configuration and `auth.registrationEnabled` in the application, configure mail and restart. Open **Users** as an Admin.

Invitation links prove email ownership and expire after `168h` by default. Resending invalidates the previous link even if delivery fails. Without a valid link, recipients must verify the invited address by email or Google.

Role changes and removal invalidate sessions. Removing access preserves posts, uploads and credentials. Turning off `multiUser` suspends invitations while existing users keep access. Changing `adminEmail` after setup grants no permissions.

## Analytics

Copy the [template](../../modules/analytics/config-template.yaml) to `modules/analytics/config.yaml` under `app.workingDirectory`, set `enabled: true` and restart. Admins can view 30 days of anonymous page views, popular pages, referring domains and countries. Counts include HTMX navigation and cached views. Bot filtering and delivery failures can affect totals.

For approximate countries, set `geoIP` to a local [GeoLite2 Country](https://dev.maxmind.com/geoip/geolite2-free-geolocation-data/) or GeoIP2 Country file. Configure [trusted forwarding](../http.md#addresses-tls-and-proxies) behind a proxy.

Analytics keeps daily counts for up to 90 days without tracking cookies, visitor identifiers or raw IP addresses. Back up its SQLite database and GeoIP file separately.

## Code and storage

[main.go](../../cmd/web/main.go) starts the server. [application.go](../../cmd/web/application.go) selects modules, providers and admission rules. The [layout](../../modules/blog/templates/layout.html) composes [named components](../../pkg/components/readme.md). Direct database writes bypass access checks, media tracking and cache invalidation.

## Database migrations

First startup creates [blog schema 1](../../modules/blog/migrations/000001_blog.up.sql). For offline changes, [install the CLI](../storage.md#account-schema-migrations), stop writers and cleanup jobs, prevent restarts and verify a [backup](backup.md). Run one migration at a time. Reversing the baseline deletes all content and ownership records.

Replace the path with your blog database’s absolute path and run from the repository root.

```sh
migrate -path modules/blog/migrations \
  -database 'sqlite3://file:///absolute/path/blog.db?x-migrations-table=blog_schema_version&_foreign_keys=on' up
```

Confirm clean version 1 in `blog_schema_version` before restarting. For [analytics](../../modules/analytics/migrations), use the analytics database, `-path modules/analytics/migrations` and `x-migrations-table=analytics_schema_version`. Reversing that baseline deletes all counts.

## Public deployment

Set up HTTPS, `http.publicOrigin`, persistent storage, private configuration and off-host [backups](backup.md). Replace Mailpit if you need mail. Check [proxy settings](../http.md#addresses-tls-and-proxies), [attachment limits](components.md#file-downloads) and [security status](../../SECURITY.md).
