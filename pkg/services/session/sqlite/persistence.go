package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/trentnix/hyperserver/internal/opaquetoken"
	"github.com/trentnix/hyperserver/pkg/database"
	sessions "github.com/trentnix/hyperserver/pkg/services/session"
)

// SQLiteSession is the database representation of an encoded session.
type SQLiteSession struct {
	ID         string
	Session    string
	Expires_at time.Time
	Created_at time.Time
	Updated_at time.Time
}

type sessionDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *SQLiteStore) readSession(ctx context.Context, db sessionDB, sessionID, name string) (*sessions.Session, error) {
	if s.tableName == "" {
		return nil, ErrSQLiteStoreNotConfigured
	}
	var dbSession SQLiteSession

	// Read only a bounded prefix so corrupt oversized rows cannot allocate their
	// entire payload in Go. LoadSession rejects the extra byte before decoding.
	query := fmt.Sprintf("SELECT id, substr(CAST(session AS BLOB), 1, ?) AS session, expires_at, created_at, updated_at FROM %s WHERE id = ?", quoteIdentifier(s.tableName))
	err := db.QueryRowContext(ctx, query, sessions.MaxEncodedSessionSize+1, sessionKey(sessionID, name)).
		Scan(&dbSession.ID, &dbSession.Session, &dbSession.Expires_at, &dbSession.Created_at, &dbSession.Updated_at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !dbSession.Expires_at.After(time.Now()) {
		return nil, nil
	}

	return sessions.LoadSession(sessionID, name, dbSession.Expires_at, s, dbSession.Session, s.Serializer)
}

func (s *SQLiteStore) save(ctx context.Context, session *sessions.Session) error {
	if s.db == nil {
		return database.ErrDatabaseUnavailable
	}

	valueData, err := session.EncodedData(s.Serializer)
	if err != nil {
		return err
	}

	dbSession := &SQLiteSession{
		ID:         sessionKey(session.ID, session.Name),
		Session:    valueData,
		Expires_at: session.ExpiresAt,
	}

	if session.IsNew {
		err = s.create(ctx, s.db, dbSession)
	} else {
		err = s.update(ctx, s.db, dbSession)
	}

	if err != nil {
		return err
	}

	session.IsNew = false
	return nil
}

func (s *SQLiteStore) create(ctx context.Context, db sessionDB, session *SQLiteSession) error {
	if session.ID == "" {
		return sessions.ErrSessionInvalid
	}

	session.Created_at = time.Now()
	session.Updated_at = session.Created_at

	query := fmt.Sprintf("INSERT INTO %s (id, session, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", quoteIdentifier(s.tableName))
	_, err := db.ExecContext(ctx, query, session.ID, session.Session, session.Expires_at, session.Created_at, session.Updated_at)

	return err
}

func (s *SQLiteStore) update(ctx context.Context, db sessionDB, session *SQLiteSession) error {
	if session.ID == "" {
		return sessions.ErrSessionInvalid
	}

	session.Updated_at = time.Now()

	// Saving data must not extend stored expiry or recreate a revoked session.
	query := fmt.Sprintf("UPDATE %s SET session = ?, updated_at = ? WHERE id = ?", quoteIdentifier(s.tableName))
	result, err := db.ExecContext(ctx, query, session.Session, session.Updated_at, session.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sessions.ErrSessionInvalid
	}
	return nil
}

// Bind tokens to their cookie name even when several stores share a table.
// The prefix also separates hashed identifiers from legacy plaintext row IDs.
func sessionKey(token, name string) string {
	return "sha256:" + opaquetoken.Hash(name+"\x00"+token)
}
