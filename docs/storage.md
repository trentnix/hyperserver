# Storage providers and maintenance

## Account storage

To use SQLite with [application.New](application.md#services-and-serving), set `AccountProviders: configured.AccountProviders(cfg),` in `application.Options`. Set `auth.enabled: true`, set `auth.accountStorage.provider` to `sqlite` and set `auth.accountStorage.options.connection` to the database path. Relative paths start at `app.workingDirectory`.

The application opens and closes the selected repository. To reuse an existing repository, pass it through `Options.Services.Accounts` and close it yourself after consumers stop. See [sessions](../pkg/services/session/readme.md) for session storage.

For a custom provider, add a [user.StorageProvider](../pkg/services/user/storage.go) to the [provider map](../pkg/services/configured/accounts.go). Names are case-sensitive. Release partial resources on failure. If you support cleanup, `OpenMaintenance` must open existing storage without creating or migrating it.

### Account capabilities

[AccountRepository](../pkg/services/user/account_repository.go) defines four methods for reading, creating and updating accounts. Features require additional interfaces. SQLite implements them all.

| Feature | Additional interfaces |
| --- | --- |
| Email sign-in | `PasswordRepository`, `PasswordResetRepository` and `VerificationRepository` |
| Google sign-in | `ExternalIdentityRepository` |
| Password enrollment | `PasswordSetupRepository` |
| Blog, including single-user mode | [`AdministrationRepository`](../pkg/services/user/administration.go) |
| Multi-user blog | Also requires `InvitationRepository` |

Even with registration closed, existing accounts may still need verification. Wrappers must forward optional methods explicitly. Missing required capabilities stop startup.

## Storage guarantees

- Use [EmailKey](../pkg/services/user/email.go) for uniqueness and lookup. It handles case and internationalized domains while preserving distinctions such as dots and tags.
- Check account versions and apply security changes atomically. Check a reset token’s stored recipient against the current address in the reset transaction. When `EmailKey` changes, revoke reset, verification and invitation tokens in the same transaction.
- Use [documented errors](../pkg/services/user/errors.go) so callers can distinguish rejected tokens from storage failures with `errors.Is`. Keep secrets out of errors.
- For [session stores](../pkg/services/session/store.go), keep [serialization](../pkg/services/session/readme.md#replacing-serialization) independent of storage. Sign-in requires atomic rotation and revocation.

## Testing a replacement provider

Call the shared suites from your provider’s `_test.go` files. Each factory must return empty, initialized storage and register cleanup with `*testing.T`. Use isolated test data.

| Contract | Test entry point |
| --- | --- |
| Accounts | [accounttest.Run](../pkg/services/user/accounttest/contract.go) |
| Token-only storage | [accounttest.RunTokens](../pkg/services/user/accounttest/token_storage.go), with supported purposes |
| Common sessions | [sessiontest.RunCommon](../pkg/services/session/sessiontest/contract.go) |
| Revocable sessions | [sessiontest.Run](../pkg/services/session/sessiontest/contract.go), including common checks |

```go
func TestAccountContract(t *testing.T) {
	accounttest.Run(t, func(t *testing.T) user.AccountRepository {
		return openTestRepository(t)
	})
}
```

See the SQLite [account](../pkg/services/user/sqlite/contract_test.go) and [session](../pkg/services/session/sqlite/contract_test.go) examples. Add backend-specific failure, migration and concurrency tests. Run the suites and application flows with the race detector.

## Account schema migrations

First startup creates [schema 1](../pkg/services/user/sqlite/migrations/000001_accounts.up.sql). Existing databases must pass structural checks and report clean version 1 in `hyperserver_account_version`. Accounts, [sessions](../pkg/services/session/readme.md#sqlite-schema-migrations) and [blog content](blog/readme.md#database-migrations) have separate version tables even when they share a database.

For offline migrations, install `migrate` with SQLite support. Add `$(go env GOBIN)` to `PATH` or use `$(go env GOPATH)/bin` if `GOBIN` is empty.

```sh
go install -tags sqlite3 github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1
```

**Before migrating**, stop writers and cleanup jobs, prevent restarts and verify a backup. The CLI bypasses the blog lock. Run one migration process per database. Reversing the account baseline deletes accounts, linked identities and tokens.

From the repository root, replace the example path with the absolute path to your account database.

```sh
migrate -path pkg/services/user/sqlite/migrations \
  -database 'sqlite3://file:///absolute/path/database.db?x-migrations-table=hyperserver_account_version&_foreign_keys=on' up
```

Confirm version 1 with `dirty = 0` in `hyperserver_account_version`. Restart a compatible application and read an existing account before restoring traffic.

If a migration fails, keep writers stopped. Inspect the schema and repair the failure or restore a compatible backup. `force` changes metadata only. Never use it to bypass validation.

Keep deployed SQL unchanged. Add a numbered migration pair and update startup validation, repositories and recovery tests together. To include the CLI tests locally, run

```sh
HS_TEST_MIGRATE=migrate go test ./pkg/services/user/sqlite -run '^TestAccountMigration' -count=1
```

## SQLite connections and native access

The [built-in pools](../pkg/database/sqlite/pool.go) use one connection, enforce foreign keys and wait up to five seconds for locks. `_timeout` or `_busy_timeout` changes the wait. A lock wait can delay cancellation. Each `:memory:` pool has a separate database.

To borrow a pool, register `usersqlite.ConfiguredProvider(cfg, pool)`. Maintenance still needs a connection setting for the same file. Pass `*sql.DB` to other modules through constructors or a [shared capability](../pkg/handlers/storage_initialization_test.go). Only the owner closes the pool. Operations that need atomicity must share a transaction.

## Expired-record cleanup

Run with the same configuration as `cmd/web`. This removes up to 100 expired records per selected server-side session store and, when auth is enabled, up to 100 expired account tokens.

```sh
go run ./cmd/cleanup -batch-size 100 -timeout 10s
```

Schedule cleanup externally. Expiration checks work without it. SQLite files and tables must already exist. Include custom providers in the maintenance executable or their cleanup will fail.

Cleanup can run alongside the server. It bypasses the [blog lock](blog/backup.md#maintenance-locking), so pause it and wait for active runs before backups, restores or migrations.
