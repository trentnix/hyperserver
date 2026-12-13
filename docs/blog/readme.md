# Blog

The included application supports Markdown posts, nested pages, media, search, RSS, and Admin and Poster roles. It is experimental. Run one instance per content database and uploads directory. Its process lock supports Linux, macOS, and BSD, not Windows.

## Run locally

Use the Go version in [go.mod](../../go.mod), CGO, and a C compiler. From the repository root, copy the [application](../../config-template.yaml) and [module](../../modules/blog/config-template.yaml) templates only if the destination files do not exist:

```sh
cp config-template.yaml config.yaml
cp modules/blog/config-template.yaml modules/blog/config.yaml
```

Set `adminEmail` in `modules/blog/config.yaml`. That address must register first and becomes the first Admin. The supplied email configuration requires verification before administrative access. [Google authentication](../google-authentication.md) can run alongside email or on its own. Connect existing administrators to Google before disabling their previous login method.

For local email authentication, start Mailpit in one terminal. The test credentials and both ports are for loopback use only. If you use Google alone, skip Mailpit.

```sh
docker run --rm --name blog-mailpit \
  -p 127.0.0.1:1025:1025 -p 127.0.0.1:8025:8025 \
  -e MP_SMTP_AUTH_ACCEPT_ANY=1 -e MP_SMTP_AUTH_ALLOW_INSECURE=1 \
  axllent/mailpit@sha256:1c0beb8db617aa61841cfcbb166529a6c246f606059038e3b0bf08d609fbfb3d
```

In another terminal, run `go run ./cmd/web` from the repository root. Open <http://127.0.0.1:8080/> and register as the configured administrator. If email verification is required, open the verification link in [Mailpit](http://127.0.0.1:8025), then sign in. Google registration signs in immediately.

First sign-in opens **Site Profile**. Add your name and bio, then save. To add About or Projects, create them through **Pages**. Stop with Ctrl+C. Restart after changing configuration. Keep registration enabled until the administrator is set up. You can then disable it unless you need invitations.

## Users and invitations

Set `multiUser: true` in the blog configuration and restart to enable invitations. Admins manage access through **Users**.

| Role | Access |
| --- | --- |
| Admin | All posts, pages, site settings, media, and users. |
| Poster | Create, publish, schedule, edit, and delete their own posts. Upload images in the post editor. |

Edits and restores preserve post ownership. Posters cannot manage other authors' posts, pages, profile settings, the shared media library, or users.

Invitations require mail and `auth.registrationEnabled: true`. `inviteExpiration` defaults to `168h`. A valid link proves email ownership during registration. If the link expires or is not used, the recipient can still register at the invited address and complete required verification. Resending replaces the link. Canceling removes the invitation and access.

Role changes and access removal invalidate sessions. Removal preserves credentials, posts, and uploads so an Admin can invite the address again. Admins cannot remove themselves or demote the last active Admin. Changing `adminEmail` after setup grants no new access or ownership.

With `multiUser: false`, invitations and invited registration stop. Existing users keep access and can finish verification. Admins can still manage them. **Users** remains visible while multiple users or pending invitations exist. Unexpired invitations work again after re-enabling the setting. Initial administrator setup remains available.

## Guides

- [Writing and site content](content.md): scheduling, series, pages, profile, revisions, and recovery.
- [Content components](components.md) for posts and pages.
- [Images](media.md): uploads, galleries, privacy, cleanup, and optimization.
- [Backup and recovery](backup.md): offline archives and staged recovery.
- [Component development](component-development.md): registration, formats, rendering, and editor contracts.
- [Tests](../testing.md) and [deployment rehearsal](../deployment.md).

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

## Public deployment

Configure HTTPS, `http.publicOrigin`, and mail when enabled features need it. Mailpit is for local testing. Review [proxy settings](../http.md#addresses-tls-and-proxies), [backup procedures](backup.md), and [security status](../../SECURITY.md). Keep databases and uploads on persistent storage, protect configuration, and store verified backups off-host.
