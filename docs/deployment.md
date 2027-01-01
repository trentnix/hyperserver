# Local deployment and recovery

This rehearsal runs the [blog](../cmd/web), Nginx, and Mailpit on host loopback with disposable data. Do not expose it through a tunnel or use real accounts. For actual deployment, see [blog deployment requirements](blog/readme.md#public-deployment).

## Start and test

Requirements: Docker Engine with Compose on Linux, Git, OpenSSL, Bash, and `flock`. Run the tests with the Go version in `go.mod`. The containers share a network namespace so the application can keep its loopback-only listener.

From the repository root:

```sh
bash deploy/local/init.sh
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml --profile tools build
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml up -d --wait
```

Open [the blog](https://localhost:18443) and [Mailpit](http://localhost:18025) for a manual walkthrough. Register `admin@example.invalid`, the address in [blog.yaml](../deploy/local/blog.yaml), and verify through Mailpit. If you plan to run the automated tests, let them create the administrator with their fixed disposable password.

The generated certificate is self-signed and valid for 30 days. Tests trust only that certificate. For command-line checks, use `curl --cacert deploy/local/state/tls/cert.pem https://localhost:18443/health/ready`. Do not disable certificate verification globally.

Run the destructive recovery/failure exercises only against this disposable stack, with no other writers or tests running:

```sh
HS_TEST_DEPLOYMENT=1 go test -v -count=1 -timeout=10m ./internal/test/deployment -run '^TestDeployment(Recovery|Failures|Load|Upload)$'
```

Run the optional soak separately. It is not a CI requirement:

```sh
HS_TEST_DEPLOYMENT=1 HS_TEST_SOAK=1 go test -v -count=1 -timeout=35m ./internal/test/deployment -run '^TestDeploymentSoak$'
```

`HS_SOAK_DURATION` overrides the default `30m`. Increase the Go test timeout with it. The soak checks stability across anonymous and signed-in traffic. It does not establish capacity.

Stop the stack with `docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml down`. Commands pin the Docker context and project so inherited settings cannot select another stack. Data and backups remain under the ignored `deploy/local/state` directory. Other applications and the repository's own `config.yaml` are untouched.

## Configuration and ownership

[Compose](../deploy/local/compose.yaml) owns process limits, mounts, ports, and shutdown grace. [config.yaml](../deploy/local/config.yaml) selects application capabilities. [Nginx](../deploy/local/nginx.conf) owns TLS and its bounded HTTP cache. Mailpit captures mail and has no relay configured. Its plaintext SMTP and permissive authentication are strictly local test settings, not production recommendations.

The containers run as the invoking user's numeric UID/GID with a read-only root filesystem and dropped capabilities. Compose bounds memory, CPU, processes, temporary storage, and logs. SQLite data and backups use host storage without a quota. Remove obsolete rehearsal backups yourself.

`init.sh` creates TLS files with private permissions and preserves existing certificates and keys. Docker administrators can inspect container environment values. Do not put real secrets in build arguments or source control.

Rerun `init.sh` before building to refresh the image's revision label. A dirty checkout adds `-dirty`. Pinning Go and the base images does not make builds byte-identical because OS packages can change. Record the image digest when testing or deploying.

The proxy preserves Host and origin headers and overwrites forwarding headers. The app trusts only its loopback peer.

Nginx allows 34 MiB at `/post/files/upload` for a [32 MiB attachment](blog/components.md#file-downloads) plus multipart overhead. Other routes keep the 10 MiB limit.

The proxy buffers requests in 64 MiB of temporary space shared with a 16 MiB cache. It accepts one attachment at a time and returns 429 for overlapping uploads. Retry after the first upload finishes. The app has its own 64 MiB of temporary space.

Cache keys include `HX-Request`, `HX-History-Restore-Request`, and `HX-Request-Type`. The proxy honors `Cache-Control`, `Vary`, and `Set-Cookie`. Requests with cookies or authorization bypass the cache. Tests check public-asset cache hits and uncached pages/fragments.

Nginx's runtime error log is disabled because request URLs can contain tokens. Its access log records method, path without query, response status, and duration. Startup checks the proxy configuration.

## Health and logs

`GET /health/live` returns 204 when the process can respond. `GET /health/ready` returns 204 only after startup and while the selected checks pass. It returns a generic 503 during shutdown or a dependency failure. Both forbid caching.

Readiness checks supported account and session stores and reads current blog content. It does not test writes or upload storage. Only sites with email registration enabled check SMTP connectivity. The check does not test authentication or delivery. See [application health](application.md#shutdown-and-health).

Request logs include method, path, request ID, response status, duration in nanoseconds, and aborted/hijacked flags. Status zero means no HTTP status was observed before an abort or connection hijack. Queries, headers, and bodies are not recorded.

Security events record login, logout, registration, verification, and password-change/reset outcomes after the corresponding operation. They share the request ID and omit account addresses and tokens. Application/provider log messages must also avoid secrets. Metrics and tracing remain optional.

## Migrations, backup, and restore

The operator owns schema upgrades. Stop the app and any cleanup jobs, take a backup, run one migration process, verify the result, then start a compatible binary. Never run competing migrators or use `force` to conceal a failed migration.

Fresh empty stores bootstrap during startup. Existing stores are validated, not automatically upgraded. See [provider migration commands](storage.md#account-schema-migrations).

Accounts and sessions share `/data/hyperserver.db`. Blog content uses `/data/blog.db`, and uploaded images and download files use `/data/uploads`. Each schema has its own version table. The maintenance image carries the pinned `golang-migrate` CLI and account/blog SQL. Custom session table names require the provider's rendered migration files described in the [session guide](../pkg/services/session/readme.md).

```sh
bash deploy/local/storage.sh backup before-upgrade
# The app remains stopped. Apply only the intended provider's migrations.
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml run --rm --no-deps maintenance \
  migrate -path /migrations/accounts \
  -database 'sqlite3:///data/hyperserver.db?x-migrations-table=hyperserver_account_version&_foreign_keys=on' up
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml up -d --wait app
```

The rehearsal script creates directory backups, not the [blog maintenance ZIP](blog/backup.md). Each backup contains both SQLite snapshots and an uploads archive. Treat them as private. The script refuses to overwrite a backup. It stops the app and leaves it stopped, including after failure.

The script holds `state/maintenance.lock` to prevent overlapping script runs. After stopping the app, it also acquires `state/data/.blog-maintenance.lock`, the same file the container sees at `/data/.blog-maintenance.lock`. It holds both locks through backup or restore. A cooperating blog restart or offline command cannot access storage during that operation.

If another process acquires the blog lock first, the script fails before accessing storage. Cleanup jobs, raw SQL tools, and older binaries do not honor this lock and must be stopped separately. Do not remove either lock file. See [maintenance locking](blog/backup.md#maintenance-locking).

If a script or Docker command is interrupted, confirm that no maintenance container is still running before restarting the app. Host process locks do not track work that continues inside a container after its Docker client exits.

```sh
bash deploy/local/storage.sh restore before-upgrade
docker --context default compose -p hyperserver-rehearsal -f deploy/local/compose.yaml up -d --wait app
```

Restore checks database integrity and foreign keys, then extracts and validates the uploads archive before replacing either stopped database. Restore works even when the uploads directory is missing. Existing uploads remain in a `state/data/restore-*/previous-uploads` directory for recovery. Remove staging directories manually after verification.

Restore loses writes made after the backup. Off-host encrypted backup storage and retention remain deployment-specific decisions.

## Dependency review

[Vulnerability CI](../.github/workflows/vulnerabilities.yml) scans Go code. [Dependabot](../.github/dependabot.yml) proposes dependency updates. The Go scan does not cover container packages or browser assets. Review those separately before deployment. CI builds both images but does not run recovery or soak tests.
