package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strconv"
	"time"
)

// ReadHealth runs one read-only probe with SQLite lock waiting disabled. Acquiring
// the connection honors ctx. Restore the original timeout before returning the
// connection to the pool, even if the probe's context expired.
func ReadHealth(ctx context.Context, db *sql.DB, query string, destinations ...any) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var wait int
	if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&wait); err != nil {
		return err
	}
	if wait != 0 {
		// Restore even if disabling the timeout returns a cancellation error.
		defer func() {
			restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			if _, restoreErr := conn.ExecContext(restore, "PRAGMA busy_timeout="+strconv.Itoa(wait)); restoreErr != nil {
				// Do not reuse a connection with uncertain settings.
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				err = errors.Join(err, restoreErr)
			}
		}()
		if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout=0"); err != nil {
			return err
		}
	}
	return conn.QueryRowContext(ctx, query).Scan(destinations...)
}
