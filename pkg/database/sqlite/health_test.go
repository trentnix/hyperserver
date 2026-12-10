package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
)

func TestReadHealthFailsFastUnderLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readiness.db")
	db, err := Open(path + "?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE probe (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	other, err := OpenExisting(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	lock, err := other.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := lock.ExecContext(t.Context(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	defer lock.ExecContext(context.Background(), "ROLLBACK")

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var value bool
	var busy sqlite3.Error
	start := time.Now()
	err = ReadHealth(ctx, db, "SELECT EXISTS(SELECT 1 FROM probe)", &value)
	if !errors.As(err, &busy) || busy.Code != sqlite3.ErrBusy || time.Since(start) >= 2*time.Second {
		t.Fatalf("locked readiness probe: %v after %s", err, time.Since(start))
	}
	if _, err := lock.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := ReadHealth(t.Context(), db, "SELECT EXISTS(SELECT 1 FROM probe)", &value); err != nil || value {
		t.Fatalf("unlocked readiness probe = %t, %v", value, err)
	}
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertConnection(t, conn, 5000)
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if err := ReadHealth(canceled, db, "SELECT 1", &value); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled probe while pool is occupied: %v", err)
	}
}
