// Package sqlite provides SQLite-backed sessions with opaque bearer cookies.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/internal/opaquetoken"
	sqlitedb "github.com/trentnix/hyperserver/pkg/database/sqlite"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	"github.com/trentnix/hyperserver/pkg/requestinfo"
	sessions "github.com/trentnix/hyperserver/pkg/services/session"
	"github.com/trentnix/hyperserver/pkg/services/session/internal/sessioncookie"
)

// SQLiteStore persists session data under hashed, name-bound token identifiers.
// Each store owns its pool. Close it after its consumers stop.
type SQLiteStore struct {
	// Serializer selects the payload format. Nil uses JSON. Set it before use
	// and do not change it while requests are active.
	Serializer sessions.Serializer
	// lifetime of the stored session
	TokenLifetime time.Duration
	// lifetime of the cookie containing the opaque token
	CookieLifetime time.Duration
	// table that will store sessions
	tableName string
	// database connection
	db *sql.DB
}

var (
	// ErrSQLiteStoreNotConfigured indicates that SQLite session settings are missing.
	ErrSQLiteStoreNotConfigured = errors.New("the sqliteStore is not configured")
	// ErrDatabaseNotConfigured indicates that the session store has no database connection.
	ErrDatabaseNotConfigured = errors.New("the session database is not configured")
)

// Options configures a SQLite session store. Application setup decides whether
// to construct the store.
type Options struct {
	// Connection is a SQLite connection string. Application setup must resolve its path.
	Connection string
	// Table names the session table to prepare and use.
	Table string
	// TokenLifetime and CookieLifetime must each be at least one second.
	TokenLifetime  time.Duration
	CookieLifetime time.Duration
}

// NewSQLiteStore opens an owned pool and prepares the session table before use.
// Existing tables must have writable columns with supported types and a unique
// session-ID key, with clean version 1 metadata for each configured table.
// Setup does not migrate tables or validate stored payloads.
// Setup honors ctx and closes the pool on failure. The caller must close the store.
func NewSQLiteStore(ctx context.Context, options Options) (*SQLiteStore, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := config.ValidateLifetime("session token lifetime", options.TokenLifetime); err != nil {
		return nil, err
	}
	if err := config.ValidateLifetime("session cookie lifetime", options.CookieLifetime); err != nil {
		return nil, err
	}
	if strings.TrimSpace(options.Connection) == "" || strings.TrimSpace(options.Table) == "" {
		return nil, ErrSQLiteStoreNotConfigured
	}

	// Acquire the write lock before inspecting schema or changing session rows.
	// Deferred transactions can race when several stores initialize an empty DB.
	path, query, _ := strings.Cut(options.Connection, "?")
	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, fmt.Errorf("invalid SQLite session connection options")
	}
	params.Set("_txlock", "immediate")
	db, err := sqlitedb.Open(path + "?" + params.Encode())
	if err != nil {
		return nil, err
	}
	sqliteStore := &SQLiteStore{
		TokenLifetime:  options.TokenLifetime,
		CookieLifetime: options.CookieLifetime,
		tableName:      options.Table,
		db:             db,
	}
	if err := sqliteStore.configureDatabase(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}

	return sqliteStore, nil
}

// Get loads the session identified by the opaque request cookie.
// A missing or expired cookie or stored session returns a new session. Invalid
// cookies, database failures, and corrupt unexpired data return an error.
func (s *SQLiteStore) Get(r *http.Request, name string) (*sessions.Session, error) {
	if s.db == nil {
		return nil, ErrDatabaseNotConfigured
	}

	cookie, err := r.Cookie(name)
	if errors.Is(err, http.ErrNoCookie) {
		return s.New(r, name)
	}
	if err != nil {
		return nil, err
	}
	if err := sessioncookie.Validate(cookie); err != nil {
		return nil, hs_errors.WithCause(sessions.ErrInvalidToken, err)
	}
	if !opaquetoken.Valid(cookie.Value) {
		return nil, sessions.ErrInvalidToken
	}

	session, err := s.readSession(r.Context(), s.db, cookie.Value, name)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return s.New(r, name)
	}
	return session, nil
}

// New returns a fresh, unsaved session.
func (s *SQLiteStore) New(r *http.Request, name string) (*sessions.Session, error) {
	if s.db == nil {
		return nil, ErrDatabaseNotConfigured
	}

	return sessions.NewSession(s, name), nil
}

// Save stores session data and writes its opaque identifier to an HTTP cookie.
// Updating a session does not extend its stored lifetime or recreate a deleted row.
func (s *SQLiteStore) Save(w http.ResponseWriter, r *http.Request, session *sessions.Session) error {
	if s.db == nil {
		return ErrDatabaseNotConfigured
	}

	// Prepare state locally. Failed saves must leave the caller's session intact.
	pending := *session
	cookie, err := s.sessionCookie(&pending, requestinfo.IsHTTPS(r))
	if err != nil {
		return err
	}
	if err := s.save(r.Context(), &pending); err != nil {
		return err
	}

	http.SetCookie(w, cookie)
	session.ExpiresAt = pending.ExpiresAt
	session.IsNew = pending.IsNew
	return nil
}

func (s *SQLiteStore) sessionCookie(session *sessions.Session, secure bool) (*http.Cookie, error) {
	if !opaquetoken.Valid(session.ID) {
		return nil, sessions.ErrSessionInvalid
	}
	if session.IsNew {
		session.ExpiresAt = time.Now().UTC().Add(s.TokenLifetime)
	}

	cookieAge := int(s.CookieLifetime / time.Second)

	cookie := &http.Cookie{
		Name:     session.Name,
		Value:    session.ID,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   cookieAge,
	}
	if err := sessioncookie.Validate(cookie); err != nil {
		return nil, err
	}
	return cookie, nil
}

// UpdateExisting edits stored data under an immediate write transaction.
// edit must only modify Data, report whether it changed, and avoid storage I/O.
// Success refreshes local data even for a no-op. The cookie and expiry are unchanged.
func (s *SQLiteStore) UpdateExisting(ctx context.Context, local *sessions.Session, edit func(*sessions.Session) (bool, error)) error {
	if s.db == nil {
		return ErrDatabaseNotConfigured
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := s.readSession(ctx, tx, local.ID, local.Name)
	if err != nil {
		return err
	}
	if current == nil {
		return sessions.ErrSessionGone
	}
	changed, err := edit(current)
	if err != nil {
		return err
	}
	if changed {
		encoded, err := current.EncodedData(s.Serializer)
		if err != nil {
			return err
		}
		row := SQLiteSession{ID: sessionKey(local.ID, local.Name), Session: encoded}
		if err := s.update(ctx, tx, &row); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	local.Data = current.Data
	return nil
}

// Rotate replaces the old row and inserts a fresh session in one transaction.
// A revoked or expired session cannot be rotated back into an active session.
func (s *SQLiteStore) Rotate(w http.ResponseWriter, r *http.Request, previous *sessions.Session, data map[string]any) (*sessions.Session, error) {
	if s.db == nil {
		return nil, ErrDatabaseNotConfigured
	}
	if s.tableName == "" {
		return nil, ErrSQLiteStoreNotConfigured
	}
	if previous == nil || previous.ID == "" {
		return nil, sessions.ErrSessionInvalid
	}

	next := sessions.NewSession(s, previous.Name)
	for key, value := range data {
		next.Data[key] = value
	}
	encoded, err := next.EncodedData(s.Serializer)
	if err != nil {
		return nil, err
	}
	cookie, err := s.sessionCookie(next, requestinfo.IsHTTPS(r))
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if !previous.IsNew {
		result, err := tx.ExecContext(r.Context(), "DELETE FROM "+quoteIdentifier(s.tableName)+" WHERE id = ? AND julianday(expires_at) > julianday(?)",
			sessionKey(previous.ID, previous.Name), time.Now())
		if err != nil {
			return nil, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, sessions.ErrSessionInvalid
		}
	}

	row := SQLiteSession{ID: sessionKey(next.ID, next.Name), Session: encoded, Expires_at: next.ExpiresAt}
	if err := s.create(r.Context(), tx, &row); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	next.IsNew = false
	http.SetCookie(w, cookie)
	return next, nil
}

// End deletes the stored session before expiring the browser cookie. Missing rows
// are already revoked. A storage failure leaves the browser cookie unchanged.
func (s *SQLiteStore) End(w http.ResponseWriter, r *http.Request, session *sessions.Session) error {
	if s.db == nil {
		return ErrDatabaseNotConfigured
	}
	if s.tableName == "" {
		return ErrSQLiteStoreNotConfigured
	}
	if session == nil || session.ID == "" {
		return sessions.ErrSessionInvalid
	}

	query := fmt.Sprintf("DELETE FROM %s WHERE id = ?", quoteIdentifier(s.tableName))
	if _, err := s.db.ExecContext(r.Context(), query, sessionKey(session.ID, session.Name)); err != nil {
		return err
	}

	sessions.ExpireCookie(w, r, session.Name)
	return nil
}

// CheckHealth verifies that the selected session table can be read.
func (s *SQLiteStore) CheckHealth(ctx context.Context) error {
	if s.db == nil {
		return ErrDatabaseNotConfigured
	}
	var count int
	return sqlitedb.ReadHealth(ctx, s.db, "SELECT COUNT(*) FROM (SELECT 1 FROM "+quoteIdentifier(s.tableName)+" LIMIT 1)", &count)
}

// Close releases the store's pool. Call it after requests and cleanup work finish.
func (s *SQLiteStore) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}
