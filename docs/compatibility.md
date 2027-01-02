# Compatibility

HyperServer is experimental. Public APIs, configuration, HTTP behavior, and stored formats can change during `v0`, even between commits. Pin a revision in your application’s `go.mod`, as [Hello](../examples/hello/go.mod) does. Test the new revision before deploying. Use public framework packages. The blog and packages under `internal` can change independently.

Back up persistent data before changing storage. Check [schema migrations](storage.md#account-schema-migrations), [session format rules](../pkg/services/session/readme.md#replacing-serialization), and [backup compatibility](blog/backup.md#compatibility).

Run [provider contracts](storage.md#testing-a-replacement-provider) and application tests when replacing services. SQLite coverage does not prove another backend's guarantees.
