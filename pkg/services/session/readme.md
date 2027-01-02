# Sessions

Use [SQLite](sqlite/store.go) for sign-in or any session you need to revoke. Data stays on the server. The browser receives only an opaque token.

For small, non-sensitive values, [cookie storage](cookie/store.go) works without a database. It requires a [signing key](../../../docs/configuration.md#signing-keys). Users can read the data, and copies of the cookie remain valid after logout until the token expires.

## Add SQLite sessions to Hello

Start with [your copy of Hello](../../../docs/quickstart.md#make-it-yours). SQLite requires CGO and a C compiler. You can use sessions without accounts or mail.

1. Copy the `session` block from the [template](../../../config-template.yaml) under `http` in `config.yaml`. Add `accounts.db*` to `.gitignore`.
2. In `main.go`, import `fmt`, `github.com/trentnix/hyperserver/pkg/services/configured` and `github.com/trentnix/hyperserver/pkg/services/session`.
3. Add `SessionProviders: configured.SessionProviders(cfg),` to `application.Options`. The application opens the selected stores, makes sessions available through `app.Handler` and closes the stores on shutdown.

## Reading and saving

Register `routes.HandleFunc("GET /visits", countVisits)` in `Routes` before `return routes.Err()`. Add this handler to `main.go`.

```go
func countVisits(w http.ResponseWriter, r *http.Request) {
	s, err := session.Get(r, "visits")
	if err != nil {
		http.Error(w, "Unable to load session", http.StatusInternalServerError)
		return
	}

	var count int
	if err := s.DecodeValue("count", &count); err != nil {
		http.Error(w, "Invalid counter", http.StatusInternalServerError)
		return
	}
	s.Data["count"] = count + 1
	if err := s.Save(w, r); err != nil {
		http.Error(w, "Unable to save session", http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(w, "Visit %d", count+1)
}
```

Run `go mod tidy`, then `CGO_ENABLED=1 go run .`. Open [/visits](http://127.0.0.1:8080/visits) twice in the same browser. Expect “Visit 1” then “Visit 2”.

- `session.Get` reuses the named session within a request. Missing or expired sessions start empty. Invalid cookies and storage failures return errors.
- Use `DecodeValue` for numbers and structs. The default JSON serializer reads numbers as `json.Number`. A missing key leaves the destination unchanged.
- Call `Save` before writing headers or a response body. Later saves preserve the original expiration. Failed saves issue no cookie.

## Storage guarantees

**Concurrent saves can lose updates.** Each save replaces the whole session. SQLite keeps the last write. Browsers keep the last cookie they apply. Keep exact counts in transactional storage.

[Flash messages](../flash/messages.go) use atomic updates for an existing SQLite session. Acknowledging messages removes only those rendered and keeps the cookie even when the queue empties. Overlapping requests can still display a message twice.

### Rotation and logout

- `s.Rotate(w, r, data)` replaces a SQLite session’s ID, data and expiration in one transaction. Only one concurrent rotation can succeed. Failure preserves the original session. Cookie storage cannot rotate sessions.
- `s.End(w, r)` expires the cookie, clears the request’s session data and revokes the SQLite session. A later save cannot revive it.
- Both stores check expiration on every load, independently of [cleanup](../../../docs/storage.md#expired-record-cleanup).

### Storage and limits

`http.session.types` maps session names to enabled stores. A named mapping overrides `default`. Session names are case-sensitive, including in environment overrides. Provider names such as `sqliteStore` and `cookieStore` ignore case.

Set `tokenAge` and `cookieAge` to at least one second. Each session allows 64 KiB of serialized data before base64 encoding. Each cookie must fit in 4 KiB including its name, attributes and any signed payload.

## SQLite schema migrations

First startup creates the [session table and index](sqlite/migrations/000001_sessions.up.sql). Existing tables must pass [schema checks](sqlite/schema.go) and have clean version 1 in `hyperserver_session_version_<table>`.

For offline migrations, [install the CLI](../../../docs/storage.md#account-schema-migrations), stop writers and cleanup jobs, prevent restarts and verify a backup. Run one migration at a time per database. Reversing the baseline deletes all sessions.

For the default `sessions` table, replace the database path and run from the repository root.

```sh
migrate -path pkg/services/session/sqlite/migrations \
  -database 'sqlite3://file:///absolute/path/database.db?x-migrations-table=hyperserver_session_version_sessions&_foreign_keys=on' up
```

For a custom table, copy the migration files and replace `"sessions"` and `"sessions_expiration"` with your table and index names wherever they appear in the up and down SQL. Set `x-migrations-table` to `hyperserver_session_version_<table>`. If the name needs SQL quoting, URL-encode the quoted name.

Before restarting, confirm version 1 with `dirty = 0` in the version table.

## Custom stores

Implement [SessionStore](store.go) and, for authentication, [RotatingStore](session.go). Register a [ConfiguredProvider](configuration.go) in the map returned by [configured.SessionProviders](../configured/sessions.go). Validate settings without I/O. Release partial resources on failure and implement `io.Closer` for resources the store owns. Run the [provider tests](../../../docs/storage.md#testing-a-replacement-provider).

For [explicit setup](../../../docs/application.md#explicit-setup), pass your providers to `session.NewConfiguredManager(ctx, &cfg, providers)` after resolving paths. Close the manager after requests drain, even if you pass it to `Options.Services.Sessions`.

## Replacing serialization

Set the store’s [Serializer](serializer.go) in its factory before serving requests. A nil serializer uses JSON. Custom serializers must handle concurrent calls, preserve numeric precision, bound decoding work and return independent maps.

The default format is `[1,{"key":"value"}]` in URL-safe base64. The payload version is independent of the SQLite schema. Unversioned JSON objects remain readable until the next save writes version 1. Unknown versions and malformed data return errors.

Before changing formats, make sure the new reader can decode existing sessions. Otherwise, invalidate them first.
