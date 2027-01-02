# Backup and recovery

`blog-maintenance` saves SQLite snapshots, uploads, both YAML configuration files and any local assets and TLS files in an **unencrypted ZIP**. Keep it private. It can contain credentials, sessions and private keys.

## Create and verify

Build the tool from the repository root.

```sh
go build -o "$HOME/blog-maintenance" ./cmd/blog-maintenance
```

Choose an unused filename in an existing private directory outside uploads, assets and public paths. Allow space for the ZIP, a staged copy of the data and one extra copy of the largest database.

Stop the blog, cleanup jobs and other writers. Prevent restarts until backup finishes. Save environment overrides and any [analytics](readme.md#analytics) configuration, database and GeoIP file separately.

Run from the directory containing the main `config.yaml` with the blog’s environment overrides.

```sh
"$HOME/blog-maintenance" backup /backups/blog.zip
```

`backup` verifies the file list, checksums, SQLite integrity, foreign keys and schemas automatically. You can recheck a saved ZIP without stopping the blog.

```sh
"$HOME/blog-maintenance" verify /backups/blog.zip
```

## Recover manually

1. Verify a trusted ZIP and extract it into a new private directory. Checksums alone cannot prove authenticity.
2. Restore `config.yaml` and environment overrides in a fresh installation. By default, `app.workingDirectory` is the directory containing `config.yaml`. Resolve relative values from there.
3. Place `modules/blog/config.yaml` under the working directory. All relative data paths start there. Use `manifest.json` to place snapshots, uploads, assets and TLS files. `Path` shows where each item is in the ZIP and `Source` shows where it came from. `Roles` lists what each database stores.
4. Update paths to point to the restored files. Never overwrite existing databases or reuse old `-wal` or `-shm` files. Restore analytics separately.
5. Check the public origin, listener, mail settings and administrator email. Start a compatible blog build and test login, posts, images and downloads before switching traffic.

## Compatibility

- ZIP format 1 and schema version 1 for [blog](readme.md#database-migrations), [accounts](../storage.md#account-schema-migrations) and [sessions](../../pkg/services/session/readme.md#sqlite-schema-migrations).
- Local SQLite databases. All sessions, including `default`, must use the same enabled `sqliteStore`.
- Up to 64 GiB uncompressed and 100,000 files and directories. File trees cannot contain symlinks.

## Maintenance locking

Backup requires Linux, macOS or BSD. The blog, `backup`, `optimize-images` and the [deployment rehearsal](../deployment.md) share `.blog-maintenance.lock` in `app.workingDirectory`. Keep the file even after a crash. The OS releases the lock on exit.

The lock cannot stop cleanup jobs, SQL tools or processes using another working directory.
