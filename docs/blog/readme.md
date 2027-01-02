# Blog

The included application supports Markdown posts, nested pages, media, search, RSS, and Admin and Poster roles. It is experimental. Run one instance per content database and uploads directory. Its process lock supports Linux, macOS, and BSD, not Windows.

## Run locally

Use the Go version in [go.mod](../../go.mod) with CGO enabled and a C compiler. The supplied settings enable email registration and send mail to Mailpit. The Mailpit command below requires Docker.

If you already have a [configuration](../configuration.md), skip the copy step. A new `config.yaml` in the repository root takes precedence over other locations.

For a fresh installation with the default layout, copy the [application](../../config-template.yaml) and [blog](../../modules/blog/config-template.yaml) templates from the repository root.

```sh
test -e config.yaml || cp config-template.yaml config.yaml
test -e modules/blog/config.yaml || cp modules/blog/config-template.yaml modules/blog/config.yaml
```

Set `adminEmail` in `modules/blog/config.yaml` for the first Admin. Only that address can register during setup. For [Google-only setup](#use-google-instead), use a Gmail or Google Workspace address, configure Google now, and skip Mailpit.

Start Mailpit in one terminal. It captures the verification email locally. Keep both ports and the test credentials on loopback.

```sh
docker run --rm --name blog-mailpit \
  -p 127.0.0.1:1025:1025 -p 127.0.0.1:8025:8025 \
  -e MP_SMTP_AUTH_ACCEPT_ANY=1 -e MP_SMTP_AUTH_ALLOW_INSECURE=1 \
  axllent/mailpit@sha256:1f1a10999bb1ff72519f4d2693b1e08d878dd90f3beeb6abb5ecf1889f960721
```

Start the blog from the repository root in a separate terminal.

```sh
go run ./cmd/web
```

Stop with Ctrl+C. Restart after changing configuration. After setup, you can disable registration unless you need invitations.

### Register by email

1. Open [the blog](http://127.0.0.1:8080/). On **Set up your blog**, register with the address you set in `adminEmail`.
2. Open the message in [Mailpit](http://127.0.0.1:8025/). Follow the link and choose **Verify email address**.
3. Sign in to open **Site Profile**. Enter a display name and short bio, then choose **Save profile**. The home page shows your changes.

**No verification email?** Make sure Mailpit is running, sign in, and choose **Send verification email**. With the supplied settings, [readiness](http://127.0.0.1:8080/health/ready) returns 503 while Mailpit is offline, even if the registration page loads and [liveness](http://127.0.0.1:8080/health/live) returns 204.

### Use Google instead

[Configure Google](../google-authentication.md) alongside email or on its own. Start the blog and choose **Sign up with Google** using the [eligible address](../google-authentication.md#first-time-setup) in `adminEmail`. Registration signs you in and opens **Site Profile**. Connect existing administrators to Google before disabling email sign-in.

## Users and invitations

Set `multiUser: true` in the blog configuration and restart to enable invitations. Admins manage access through **Users**.

| Role | Access |
| --- | --- |
| Admin | All posts, pages, site settings, media, and users. |
| Poster | Create, publish, schedule, edit, and delete their own posts. Upload images in the post editor. |

Edits and restores preserve post ownership. Posters cannot manage other authors' posts, pages, profile settings, the shared media library, or users.

Invitations require mail and `auth.registrationEnabled: true`. `inviteExpiration` defaults to `168h`. A valid invitation link proves email ownership. Without a valid link, the recipient must verify the invited address by email or through Google. Canceling removes the invitation and access.

If the mail server’s acceptance is uncertain, check with the recipient before resending. Both **Resend invitation** and **Invite user** with the same address invalidate the previous link when the replacement is saved, even if the new email never arrives.

Role changes and access removal invalidate sessions. Removal preserves credentials, posts, and uploads so an Admin can invite the address again. Admins cannot remove themselves or demote the last active Admin. Changing `adminEmail` after setup grants no new access or ownership.

With `multiUser: false`, invitations and invited registration stop. Existing users keep access and can finish verification. Admins can still manage them. **Users** remains visible while multiple users or pending invitations exist. Unexpired invitations work again after re-enabling the setting. Initial administrator setup remains available.

## Guides

- [Writing and site content](content.md): scheduling, series, pages, profile, revisions, and recovery.
- [Content components](components.md) for posts and pages.
- [Images](media.md): uploads, galleries, privacy, cleanup, and optimization.
- [Backup and recovery](backup.md): offline archives and staged recovery.
- [Component development](component-development.md): registration, formats, rendering, and editor contracts.
- [Tests](../testing.md) and [deployment rehearsal](../deployment.md).

## Analytics

Analytics is off by default. Copy the [analytics template](../../modules/analytics/config-template.yaml) to `modules/analytics/config.yaml` under `app.workingDirectory`, set `enabled: true`, and restart. Admins can open **Analytics** in the administration menu. The report shows daily counts and the top 10 pages, referring domains, and countries over the last 30 UTC days. Counts can take a few seconds to appear.

The blog counts anonymous views of the home page, post archive, published posts, and public pages, including cached responses and HTMX navigation. It skips signed-in users, previews, search, feed requests, and known automation. Bot filtering uses user-agent markers and optional `crawlerRanges` such as [Google's published crawler ranges](https://developers.google.com/crawling/docs/crawlers-fetchers/verify-google-requests). Some bots still look like browsers. Counts are page views, not unique readers.

Set `geoIP` to a local [GeoLite2 Country](https://dev.maxmind.com/geoip/geolite2-free-geolocation-data/) or GeoIP2 Country `.mmdb` file to show approximate countries. Without the file, country is **Unknown**. Stop the app before replacing the database file. Behind a proxy, configure [trusted forwarding](../http.md#addresses-tls-and-proxies) to classify the client address.

Analytics tracks up to 200 distinct external referring domains per UTC day. Each batch fills the remaining slots by view count, then alphabetically for ties. **Beyond daily domain limit** counts views from new domains after that day’s slots fill. Domains tracked individually but ranked below the top 10 do not contribute to this row. The report also lists **Unknown** countries separately and omits missing and same-site referrers.

Analytics uses no tracking cookies or JavaScript. The module keeps daily counts for up to 90 UTC days in a separate SQLite file. It does not store raw IP addresses, user agents, full referrer URLs, query strings, or visitor identifiers. Traffic can be undercounted if the queue fills, storage fails, or the process stops unexpectedly. Proxy and application access logs have their own settings. The standard blog backup does not include the analytics database or GeoIP file.

## Code and storage

[main.go](../../cmd/web/main.go) loads configuration, holds the maintenance lock, and starts the server. [application.go](../../cmd/web/application.go) selects storage providers, modules, and blog admission policy. The framework owns services it opens. [modules/blog](../../modules/blog) owns writing rules, templates, content storage, and uploads.

The [layout](../../modules/blog/templates/layout.html) composes named components. Applications can override defaults after `Site.Configure` and before template preparation. See [rendering and composition](../../pkg/components/readme.md).

Current post, page, and profile rows point to revisions. Identity and publication settings stay on the current rows. Direct database writes bypass access rules, reference tracking, and cache invalidation.

## Database migrations

Fresh storage bootstraps blog schema 1 from [the initial migration](../../modules/blog/migrations/000001_blog.up.sql). Startup checks the schema version and database structure. An older development database with a different baseline is not an upgrade source. Archive it before switching to an empty database. Keep any separate account and session databases if you need to preserve logins.

Stop all writers and verify a [backup](backup.md) before migrating. Install the CLI and follow the shared [migration precautions](../storage.md#account-schema-migrations), using the blog path and version table:

```sh
migrate -path modules/blog/migrations \
  -database 'sqlite3://file:///absolute/path/blog.db?x-migrations-table=blog_schema_version&_foreign_keys=on' up
```

Reversing the baseline deletes all blog content and ownership metadata. Accounts and sessions have independent version tables. Never change a version marker to bypass validation. Add new changes as numbered migration pairs and update bootstrap, validation, repositories, and backup compatibility together.

If analytics is enabled, startup initializes an empty analytics database and checks existing storage before pruning counts. Back up that file separately. For offline [analytics migrations](../../modules/analytics/migrations), use `-path modules/analytics/migrations` and `x-migrations-table=analytics_schema_version` with the analytics database path. Reversing the baseline deletes all counts.

## Public deployment

Configure HTTPS, `http.publicOrigin`, and mail when enabled features need it. Mailpit is for local testing. Review [proxy settings](../http.md#addresses-tls-and-proxies), [backup procedures](backup.md), and [security status](../../SECURITY.md). Keep databases and uploads on persistent storage, protect configuration, and store verified backups off-host.

Check the [attachment size limit](components.md#file-downloads) at your reverse proxy. If it buffers uploads, allow enough temporary space for concurrent requests or [limit concurrent uploads](../../deploy/local/nginx.conf).
