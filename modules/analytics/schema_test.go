package analytics

import (
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreRejectsIncompatibleSchemaBeforePruning(t *testing.T) {
	const version = `CREATE TABLE analytics_schema_version (version uint64, dirty bool);
		INSERT INTO analytics_schema_version VALUES (1, false);`
	for name, setup := range map[string]string{
		"unversioned":       schema,
		"dirty":             version + schema + `UPDATE analytics_schema_version SET dirty = true`,
		"future":            version + schema + `UPDATE analytics_schema_version SET version = 2`,
		"duplicate":         version + schema + `INSERT INTO analytics_schema_version VALUES (1, false)`,
		"wrong key":         version + strings.Replace(schema, "day, dimension, name", "day, dimension", 1),
		"wrong type":        version + strings.Replace(schema, "views INTEGER", "views TEXT", 1),
		"unique index":      version + schema + `CREATE UNIQUE INDEX extra ON analytics_daily(day, dimension)`,
		"unique constraint": version + strings.Replace(schema, "PRIMARY KEY", "UNIQUE(name), PRIMARY KEY", 1),
		"nonbinary key":     version + strings.Replace(schema, "name TEXT", "name TEXT COLLATE NOCASE", 1),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "analytics.db")
			db, err := sql.Open("sqlite3", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(setup); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO analytics_daily VALUES ('2000-01-01', 'page', '/a', 3)`); err != nil {
				t.Fatal(err)
			}
			if s, err := openStore(t.Context(), path, time.Now()); err == nil {
				s.db.Close()
				t.Fatal("accepted incompatible analytics database")
			}
			var views int
			if err := db.QueryRow(`SELECT views FROM analytics_daily`).Scan(&views); err != nil || views != 3 {
				t.Fatalf("existing views = %d, %v", views, err)
			}
		})
	}
}

func TestStoreChangesJournalModeOnlyAfterValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unrelated.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode = DELETE; CREATE TABLE unrelated (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err := openStore(t.Context(), path, time.Now()); err == nil {
		s.db.Close()
		t.Fatal("accepted unrelated database")
	}
	db, err = sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "delete" {
		t.Fatalf("rejected database journal = %q, %v", mode, err)
	}

	s, err := openStore(t.Context(), filepath.Join(t.TempDir(), "analytics.db"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	if err := s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("analytics journal = %q, %v", mode, err)
	}
	if _, err := s.db.Exec(`CREATE INDEX by_name ON analytics_daily(name)`); err != nil {
		t.Fatal(err)
	}
	if err := prepareSchema(t.Context(), s.db); err != nil {
		t.Fatalf("ordinary secondary index rejected: %v", err)
	}
}

func TestAnalyticsMigration(t *testing.T) {
	binary := os.Getenv("HS_TEST_MIGRATE")
	if binary == "" {
		t.Skip("set HS_TEST_MIGRATE to the pinned migrate executable")
	}
	path := filepath.Join(t.TempDir(), "analytics.db")
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "x-migrations-table=analytics_schema_version"}
	migrate := func(args ...string) {
		t.Helper()
		args = append([]string{"-path", "migrations", "-database", "sqlite3://" + uri.String()}, args...)
		if out, err := exec.CommandContext(t.Context(), binary, args...).CombinedOutput(); err != nil {
			t.Fatalf("migrate: %v: %s", err, out)
		}
	}
	now := time.Now()
	s, err := openStore(t.Context(), path, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.write(t.Context(), map[bucket]int{{day(now), "total", ""}: 1}, now); err != nil {
		t.Fatal(err)
	}
	s.db.Close()
	migrate("up") // Startup and the CLI must agree on the baseline.
	migrate("down", "1")
	if s, err := openStore(t.Context(), path, now); err == nil {
		s.db.Close()
		t.Fatal("startup undid an explicit downgrade")
	}
	migrate("up")
	s, err = openStore(t.Context(), path, now)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	if r, err := s.report(t.Context(), now); err != nil || r.Total != 0 {
		t.Fatalf("recreated database has %d views, %v", r.Total, err)
	}
}
