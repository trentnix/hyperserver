package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/trentnix/hyperserver/pkg/database"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
)

//go:embed migrations/000001_sessions.up.sql
var sessionSchemaV1 string

//go:embed migrations/000001_sessions.down.sql
var sessionSchemaDownV1 string

func sessionVersionTable(table string) string {
	return "hyperserver_session_version_" + table
}

// Replace only complete quoted identifiers, never SQL fragments supplied by a
// caller. NewReplacer does not reprocess text inserted by a replacement.
func sessionMigrationSQL(table string) (up, down string) {
	replace := strings.NewReplacer(
		`"sessions"`, quoteIdentifier(table),
		`"sessions_expiration"`, quoteIdentifier(table+"_expiration"),
	)
	return replace.Replace(sessionSchemaV1), replace.Replace(sessionSchemaDownV1)
}

func prepareSessionVersion(ctx context.Context, tx *sql.Tx, table string) error {
	versionTable := sessionVersionTable(table)
	var objects int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name COLLATE NOCASE IN (?, ?, ?)`,
		table, table+"_expiration", versionTable).Scan(&objects)
	if err != nil {
		return fmt.Errorf("inspect SQLite session storage %q: %w", table, err)
	}
	if objects == 0 {
		up, _ := sessionMigrationSQL(table)
		if _, err := tx.ExecContext(ctx, up); err != nil {
			return fmt.Errorf("create SQLite session schema %q version 1: %w", table, err)
		}
		if _, err := tx.ExecContext(ctx, "CREATE TABLE "+quoteIdentifier(versionTable)+" (version uint64, dirty bool)"); err != nil {
			return fmt.Errorf("create SQLite session version table %q: %w", table, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+quoteIdentifier(versionTable)+" VALUES (1, false)"); err != nil {
			return fmt.Errorf("record SQLite session version %q: %w", table, err)
		}
		return nil
	}
	var hasVersion bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_master
		WHERE type = 'table' AND name = ? COLLATE NOCASE)`, versionTable).Scan(&hasVersion)
	if err != nil {
		return fmt.Errorf("inspect SQLite session schema version %q: %w", table, err)
	}
	if !hasVersion {
		return fmt.Errorf("unversioned SQLite session storage %q: no upgrade path is supported", table)
	}
	var count int
	var version sql.NullInt64
	var dirty sql.NullBool
	err = tx.QueryRowContext(ctx, "SELECT count(*), min(version), min(dirty) FROM "+quoteIdentifier(versionTable)).Scan(&count, &version, &dirty)
	if err != nil {
		return fmt.Errorf("read SQLite session schema version %q: %w", table, err)
	}
	if count != 1 || !version.Valid || !dirty.Valid {
		return fmt.Errorf("invalid SQLite session schema version %q: expected one version and dirty flag", table)
	}
	if dirty.Bool {
		return fmt.Errorf("SQLite session schema %q version %d is dirty: explicit migration repair is required", table, version.Int64)
	}
	if version.Int64 != 1 {
		return fmt.Errorf("unsupported SQLite session schema %q version %d: this provider supports version 1", table, version.Int64)
	}
	return nil
}

// configureDatabase initializes fresh storage and checks the schema version,
// column declarations, and session-ID uniqueness without reading stored values.
func (s *SQLiteStore) configureDatabase(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return hs_errors.WithCause(database.ErrDatabase, err)
	}
	defer tx.Rollback()
	if err := prepareSessionVersion(ctx, tx, s.tableName); err != nil {
		return err
	}

	if err := validateSessionSchema(ctx, tx, s.tableName); err != nil {
		return err
	}

	return tx.Commit()
}

func validateSessionSchema(ctx context.Context, tx *sql.Tx, table string) error {
	for _, column := range []struct{ name, kind string }{
		{"id", "text"},
		{"session", "text"},
		{"expires_at", "timestamp"},
		{"created_at", "timestamp"},
		{"updated_at", "timestamp"},
	} {
		var declaredType string
		var hidden int
		err := tx.QueryRowContext(ctx, `SELECT type, hidden
			FROM pragma_table_xinfo(?) WHERE name = ? COLLATE NOCASE`, table, column.name).
			Scan(&declaredType, &hidden)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check SQLite session schema columns in %q: missing %s", table, column.name)
		}
		if err != nil {
			return fmt.Errorf("check SQLite session schema columns in %q: %w", table, err)
		}
		if hidden != 0 {
			return fmt.Errorf("incompatible SQLite session schema in %q: %s must be an ordinary writable column", table, column.name)
		}
		if !compatibleSessionColumnType(declaredType, column.kind) {
			return fmt.Errorf("incompatible SQLite session schema in %q: %s requires a supported %s type, got %q", table, column.name, column.kind, declaredType)
		}
	}

	// Count all key columns before checking their names so composite and
	// expression indexes cannot satisfy single-column session-ID uniqueness.
	var uniqueID bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pragma_index_list(?) AS indexes
		JOIN pragma_index_xinfo(indexes.name) AS columns
		WHERE indexes."unique" = 1 AND indexes.partial = 0 AND columns."key" = 1
		GROUP BY indexes.name
		HAVING count(*) = 1 AND columns.name = 'id' COLLATE NOCASE AND columns.coll = 'BINARY' COLLATE NOCASE
	)`, table).Scan(&uniqueID)
	if err != nil {
		return fmt.Errorf("check SQLite session unique key in %q: %w", table, err)
	}
	if !uniqueID {
		return fmt.Errorf("incompatible SQLite session schema in %q: id requires a non-partial unique key with BINARY comparison", table)
	}
	return nil
}

// compatibleSessionColumnType follows SQLite's text-affinity rules. Timestamps
// require an exact declaration the driver decodes into time.Time.
func compatibleSessionColumnType(declaredType, kind string) bool {
	name := strings.ToUpper(declaredType)
	switch kind {
	case "text":
		return !strings.Contains(name, "INT") && (strings.Contains(name, "CHAR") || strings.Contains(name, "CLOB") || strings.Contains(name, "TEXT"))
	case "timestamp":
		return name == "DATE" || name == "DATETIME" || name == "TIMESTAMP"
	default:
		return false
	}
}

// quoteIdentifier treats configured names as single SQLite identifiers.
func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
