# Compatibility

HyperServer is experimental. Public APIs, configuration, HTTP behavior, and stored formats can change during `v0`, even between commits. Applications must pin a revision and test upgrades. Packages under `internal` and blog internals are not reusable framework contracts.

Storage changes must specify migration, invalidation of disposable data, or recreation of development storage. Never silently discard durable data. Follow [schema migrations](storage.md#account-schema-migrations), [session format rules](../pkg/services/session/readme.md#replacing-serialization), and [backup compatibility](blog/backup.md#compatibility).

Run [provider contracts](storage.md#testing-a-replacement-provider) and application tests when replacing services. SQLite coverage does not prove another backend's guarantees. A stable release must define its public surface and validate a separately pinned application.
