# Local deployment and recovery

Run a disposable [blog](../cmd/web), Nginx and Mailpit on loopback. Use test accounts only. Keep the stack off public networks and tunnels. For a live site, see [blog deployment requirements](blog/readme.md#public-deployment).

## Start and test

Use Linux, Docker Engine with Compose, Git, OpenSSL, Bash and `flock`. Tests require the Go version in [go.mod](../go.mod). Run from the repository root.

```sh
bash deploy/local/init.sh
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml --profile tools build
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml up -d --wait
```

For a manual walkthrough, open [the blog](https://localhost:18443), register `admin@example.invalid` and verify through [Mailpit](http://localhost:18025). **If you plan to run automated tests, let them create the administrator.**

The self-signed certificate lasts 30 days. To check readiness, run `curl --cacert deploy/local/state/tls/cert.pem https://localhost:18443/health/ready`.

Run destructive recovery and failure tests only against this disposable stack. Stop other tests and writers first.

```sh
HS_TEST_DEPLOYMENT=1 go test -v -count=1 -timeout=10m ./internal/test/deployment -run '^TestDeployment(Recovery|Failures|Load|Upload)$'
```

Run the optional soak test separately.

```sh
HS_TEST_DEPLOYMENT=1 HS_TEST_SOAK=1 go test -v -count=1 -timeout=35m ./internal/test/deployment -run '^TestDeploymentSoak$'
```

If you increase `HS_SOAK_DURATION` beyond `30m`, increase the Go test timeout too.

To stop the stack, run `docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml down`. Data and backups remain in `deploy/local/state`. Remove obsolete backups yourself.

## Configuration and ownership

[Compose](../deploy/local/compose.yaml) controls resources, mounts and ports. The containers run as your numeric UID and GID. [config.yaml](../deploy/local/config.yaml) selects services. Mailpit captures local mail. Keep real credentials out of this stack.

Rerun `init.sh` before building to refresh the revision label. It preserves existing certificates and keys.

[Nginx](../deploy/local/nginx.conf) terminates TLS and overwrites forwarding headers. It allows 34 MiB for [attachments](blog/components.md#file-downloads) and 10 MiB elsewhere. Overlapping attachment uploads receive 429. Retry after the first finishes.

The proxy separates HTMX responses in its cache and bypasses caching for requests with cookies or authorization.

## Health and logs

`GET /health/live` returns 204 when the process responds. `GET /health/ready` returns 204 when ready or 503 during shutdown or dependency failure. [Readiness](application.md#shutdown-and-health) checks supported account and session stores, blog reads and SMTP connectivity when email registration is enabled. It skips writes, uploads and mail delivery.

Use request IDs to match application requests with sign-in and account events. Access logs omit query strings. Nginx runtime error logging is disabled because URLs can contain tokens.

## Migrations, backup, and restore

These steps apply only to the rehearsal. For a `blog-maintenance` ZIP, follow [manual recovery](blog/backup.md#recover-manually).

### Back up the rehearsal

Stop cleanup jobs and other writers and prevent restarts. The [script](../deploy/local/storage.sh) stops the app and leaves it stopped. Use a new name and keep backups private.

```sh
bash deploy/local/storage.sh backup before-upgrade
```

Wait for `backup complete`. Check `deploy/local/state/backups/` for both snapshots (`.db` and `.blog.db`), `.uploads.tar` and the `.complete` marker.

Keep `state/maintenance.lock` and `state/data/.blog-maintenance.lock`. [Other tools](blog/backup.md#maintenance-locking) can bypass them. After an interruption, check for running maintenance containers before retrying or restarting.

### Apply a migration

Fresh databases initialize automatically. Before migrating existing storage, verify the backup and keep the app stopped. Run one migration process at a time.

Accounts and [sessions](../pkg/services/session/readme.md#sqlite-schema-migrations) share `/data/hyperserver.db`. Blog content uses `/data/blog.db`. This command updates only accounts.

```sh
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml run --rm --no-deps maintenance \
  migrate -path /migrations/accounts \
  -database 'sqlite3:///data/hyperserver.db?x-migrations-table=hyperserver_account_version&_foreign_keys=on' up
```

Confirm a clean [account schema version](storage.md#account-schema-migrations), then [restart](#restart-and-check). If migration fails, leave the app stopped and investigate.

### Restore a backup

**Restoring discards later writes.** Skip this step after a successful migration. Stop other writers and choose a trusted, complete backup set.

```sh
bash deploy/local/storage.sh restore before-upgrade
```

Wait for `restore complete`. The script keeps previous uploads in `state/data/restore-*/previous-uploads`. On failure, leave the app stopped and check which files were replaced.

### Restart and check

Use a compatible application image.

```sh
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml up -d --wait app
```

Check [readiness](#health-and-logs), sign in and open a post with an upload before removing staging directories.

## Dependency review

[Vulnerability CI](../.github/workflows/vulnerabilities.yml) scans Go code. Review container packages and browser assets separately. CI builds both images and skips recovery and soak tests.
