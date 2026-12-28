package analytics

import (
	"cmp"
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"time"

	dbsqlite "github.com/trentnix/hyperserver/pkg/database/sqlite"
)

const (
	reportDays      = 30
	retentionDays   = 90
	referrersPerDay = 200
	topLimit        = 10
	unknownCountry  = "Unknown"
	otherDomains    = "Other domains"
)

type store struct {
	db     *sql.DB
	pruned string // Only the writer uses this after initialization.
}

type bucket struct{ day, dimension, name string }

// Count is an aggregate, not an individual request or reader.
type Count struct {
	Name  string
	Views int64
}

// Report shows the last 30 UTC days, including today. Unclassified views
// and excess domains are separate from the top ten in each ranking.
type Report struct {
	From, Through                         string
	Total                                 int64
	Days, Pages, Countries, Referrers     []Count
	UnknownCountryViews, OtherDomainViews int64
}

//go:embed migrations/000001_analytics.up.sql
var schema string

const requiredSchemaVersion = 1

func openStore(ctx context.Context, path string, now time.Time) (_ *store, err error) {
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_busy_timeout=500"}
	db, err := dbsqlite.Open(uri.String())
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, db.Close())
		}
	}()

	if err := prepareSchema(ctx, db); err != nil {
		return nil, err
	}
	// Journal mode persists in the file. Never change it on a rejected database.
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode = WAL`).Scan(&mode); err != nil {
		return nil, err
	}
	if mode != "wal" {
		return nil, fmt.Errorf("analytics requires WAL journal mode, got %q", mode)
	}
	s := &store{db: db}
	if err := s.write(ctx, nil, now); err != nil {
		return nil, err
	}
	return s, nil
}

// Bootstrap only an empty file. Existing stores must be compatible before
// retention can delete rows or a collector can accept views.
func prepareSchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var empty bool
	if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*')`).Scan(&empty); err != nil {
		return err
	}
	if empty {
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE analytics_schema_version (version uint64, dirty bool);
			INSERT INTO analytics_schema_version (version, dirty) VALUES (?, false)`, requiredSchemaVersion); err != nil {
			return err
		}
	}
	var valid bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*) = 1 AND count(*) FILTER (WHERE version = ? AND dirty = 0) = 1
		FROM analytics_schema_version`, requiredSchemaVersion).Scan(&valid); err != nil {
		return fmt.Errorf("read analytics schema version: %w", err)
	}
	if !valid {
		return fmt.Errorf("analytics requires clean schema version %d", requiredSchemaVersion)
	}
	const columns = `SELECT count(*) = 4 AND count(*) FILTER (WHERE hidden = 0 AND "notnull" = 1
		AND (name, upper(type), pk) IN (('day','TEXT',1), ('dimension','TEXT',2), ('name','TEXT',3), ('views','INTEGER',0))) = 4
		FROM pragma_table_xinfo('analytics_daily')`
	if err := tx.QueryRowContext(ctx, columns).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return errors.New("incompatible analytics_daily columns or primary key")
	}
	// Only the three primary key columns may enforce uniqueness. Extra
	// non-unique indexes do not change which counters can be written.
	const keys = `SELECT count(*) = 3 AND count(*) FILTER (WHERE i.origin = 'pk' AND upper(c.coll) = 'BINARY') = 3
		FROM pragma_index_list('analytics_daily') AS i
		JOIN pragma_index_xinfo(i.name) AS c
		WHERE i."unique" = 1 AND c.key = 1`
	if err := tx.QueryRowContext(ctx, keys).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return errors.New("incompatible analytics_daily unique keys")
	}
	return tx.Commit()
}

func day(t time.Time) string { return t.UTC().Format(time.DateOnly) }

func retentionCutoff(now time.Time) string { return day(now.UTC().AddDate(0, 0, 1-retentionDays)) }

func (s *store) write(ctx context.Context, counts map[bucket]int, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cutoff := retentionCutoff(now)
	if s.pruned != cutoff {
		if _, err := tx.ExecContext(ctx, `DELETE FROM analytics_daily WHERE day < ?`, cutoff); err != nil {
			return err
		}
	}
	var referrers []bucket
	for key, count := range counts {
		if key.day < cutoff {
			continue
		}
		if key.dimension == "referrer" {
			referrers = append(referrers, key)
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO analytics_daily (day, dimension, name, views) VALUES (?, ?, ?, ?)
			ON CONFLICT (day, dimension, name) DO UPDATE SET views = views + excluded.views`, key.day, key.dimension, key.name, count); err != nil {
			return err
		}
	}
	// Keep previously admitted domains. Give remaining slots to the busiest
	// domains in this batch, breaking ties by name rather than map order.
	slices.SortFunc(referrers, func(a, b bucket) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a.name, b.name))
	})
	for _, key := range referrers {
		if _, err := tx.ExecContext(ctx, `INSERT INTO analytics_daily (day, dimension, name, views) VALUES (?1, 'referrer', CASE
			WHEN EXISTS (SELECT 1 FROM analytics_daily WHERE day = ?1 AND dimension = 'referrer' AND name = ?2)
			OR (SELECT count(*) FROM analytics_daily WHERE day = ?1 AND dimension = 'referrer') < ?3
			THEN ?2 ELSE ?4 END, ?5)
			ON CONFLICT (day, dimension, name) DO UPDATE SET views = views + excluded.views`, key.day, key.name, referrersPerDay, otherDomains, counts[key]); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.pruned = cutoff
	return nil
}

func (s *store) report(ctx context.Context, now time.Time) (Report, error) {
	now = now.UTC()
	r := Report{From: day(now.AddDate(0, 0, 1-reportDays)), Through: day(now)}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	r.Days, err = queryCounts(ctx, tx, `SELECT day, views FROM analytics_daily
		WHERE day BETWEEN ? AND ? AND dimension = 'total' ORDER BY day DESC`, r.From, r.Through)
	if err != nil {
		return r, err
	}
	for _, d := range r.Days {
		r.Total += d.Views
	}
	err = tx.QueryRowContext(ctx, `SELECT
		coalesce(sum(views) FILTER (WHERE dimension = 'country' AND name = ?), 0),
		coalesce(sum(views) FILTER (WHERE dimension = 'referrer' AND name = ?), 0)
		FROM analytics_daily WHERE day BETWEEN ? AND ?`, unknownCountry, otherDomains, r.From, r.Through).
		Scan(&r.UnknownCountryViews, &r.OtherDomainViews)
	if err != nil {
		return r, err
	}
	for _, group := range []struct {
		dimension string
		counts    *[]Count
	}{{"page", &r.Pages}, {"country", &r.Countries}, {"referrer", &r.Referrers}} {
		*group.counts, err = queryCounts(ctx, tx, `SELECT name, sum(views) FROM analytics_daily
			WHERE day BETWEEN ? AND ? AND dimension = ? AND name NOT IN (?, ?)
			GROUP BY name ORDER BY sum(views) DESC, name LIMIT ?`,
			r.From, r.Through, group.dimension, unknownCountry, otherDomains, topLimit)
		if err != nil {
			return r, fmt.Errorf("read analytics %s counts: %w", group.dimension, err)
		}
	}
	return r, tx.Commit()
}

func queryCounts(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]Count, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var counts []Count
	for rows.Next() {
		var count Count
		if err := rows.Scan(&count.Name, &count.Views); err != nil {
			return nil, err
		}
		counts = append(counts, count)
	}
	return counts, rows.Err()
}
