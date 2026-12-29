# Backup and recovery

The blog creates an ordinary ZIP containing SQLite snapshots, uploads, configuration files, and optional local assets and TLS files. Database snapshots include content, history, media metadata, accounts, and sessions. Shared databases are copied once.

Backup copies two files unchanged: the main `config.yaml` it loads and `modules/blog/config.yaml` under `app.workingDirectory`. **Save environment overrides separately**, especially signing keys and credentials. Remote images remain URLs. Their contents are not downloaded.

## Create and verify

Build the command from the repository root:

```sh
go build -o /tmp/blog-maintenance ./cmd/blog-maintenance
```

Stop the blog and other processes that write its data. Use the same environment overrides as the blog. From the directory containing the blog's main `config.yaml`, run:

```sh
/tmp/blog-maintenance backup /backups/blog.zip
/tmp/blog-maintenance verify /backups/blog.zip
```

The destination's parent directory must exist. Existing archives are never overwritten. Keep backups outside uploads, local assets, and web-served directories.

Verification checks the inventory, file checksums, SQLite integrity, foreign keys, and supported schema version markers. Blog snapshots also undergo the same structural validation as application startup. Verification does not load archived configuration, restore files, or run migrations. Backup verifies the archive before publishing it.

## Compatibility

The maintenance binary supports ZIP format **1** and schema **1** for [blog](readme.md#database-migrations), [accounts](../storage.md#account-schema-migrations), and [SQLite sessions](../../pkg/services/session/readme.md#sqlite-schema-migrations). Each version table must have a clean, supported version.

All session names, including `default`, must use the same enabled `sqliteStore`. You can use a custom session table name.

Use a compatible maintenance binary and recover to a separate directory before migrating to another release. Verification does not prove that credentials, configuration, or session payloads work with the recovered app. Check them during recovery. Keep the original archive.

The ZIP format and database schemas have independent versions. When adding a migration, update compatibility checks and recovery tests without rewriting deployed migration files.

## Maintenance locking

The lock is the persistent `.blog-maintenance.lock` file under `app.workingDirectory`. It coordinates cooperating processes that use the same application directory, not every process that opens a database. Two different application directories can reference the same storage without sharing a lock. Run only one blog instance per content database and uploads directory.

| Operation | Lock ownership |
| --- | --- |
| `cmd/web` | Holds the lock from before application initialization until shutdown finishes. |
| `blog-maintenance backup` | Holds the lock through snapshots, file copying, verification, and archive publication. |
| `optimize-images` | Holds the lock for the entire optimization run. |
| `blog-maintenance verify` | Reads only the archive. No application lock is needed. |
| `cmd/cleanup` | Does not acquire the blog lock. Can run alongside the server, but must be stopped before offline maintenance. |
| SQL tools, migrations, manual recovery, and older binaries | Do not acquire the lock. Stop conflicting writers and prevent restarts yourself. |

If another cooperating process holds the lock, maintenance fails before accessing storage. The operating system releases the lock on process exit. The lock does not roll back partial work.

Do not delete or replace the lock file, even after a crash. Its presence does not mean it is held. Removing it could let another process start while the original owner still holds its handle. Use a filesystem that supports process locking.

The [deployment rehearsal script](../deployment.md) also holds this lock after stopping the app. Its separate script lock serializes the stop-and-maintain sequence. Stop cleanup jobs and noncooperating writers separately.

## Recover manually

1. Verify a trusted archive. Use a compatible blog binary.
2. Extract the ZIP into a new, private staging directory with an ordinary ZIP utility.
3. Copy `config.yaml` into a new, empty directory. Check `app.workingDirectory` and any environment override before restoring data. If the setting is relative, resolve it from the directory containing `config.yaml`. If omitted, use that directory. Place `modules/blog/config.yaml` under the working directory. Relative database, upload, asset, and TLS paths also start there.
4. Use `manifest.json` to place the database snapshots, uploads, and optional assets/TLS files. Each resource records its archive `Path` and original `Source`. Database `Roles` identifies blog, account, and session storage. If the locations change, update the configuration yourself. Do not copy snapshots over existing databases or reuse old `-wal` and `-shm` files.
5. Restore environment overrides. Review storage paths, public origin, listener, mail settings, and administrator email before starting the recovered application. Confirm login, content, images, and downloads before switching traffic.

The archive groups snapshots under `databases/`, image bundles and download files under `uploads/`, local assets under `assets/`, and TLS files under `tls/`. These archive paths do not rewrite the configuration. There is no automated restore command.

## Limits

Archives contain private content and can contain credentials. The command requests owner-only permissions, but filesystems such as exFAT do not enforce them. Store backups on a filesystem that enforces permissions and check access. The archive is **not encrypted**. Checksums detect corruption, not a forged archive.

Backup requires local SQLite storage and regular files. Symlinks in file trees and unsupported SQLite options are rejected. The process lock currently supports Linux, macOS, and BSD, not Windows.

Archives are limited to 64 GiB of uncompressed data and 100,000 files/directories. Backup stages a copy beside the destination and needs space for that copy, the ZIP, and one database verification copy. Standalone verification uses the system temporary directory for one database at a time.

A machine failure can leave an empty destination or temporary files. Verify an interrupted backup before using it. Unsaved browser recovery copies, application binaries, scheduling, retention, and off-host transfer are not included.
