package blog

import (
	"context"
	"database/sql"
	"errors"
)

// setupStatus distinguishes an upgrade from a restart during onboarding.
func (s *sqliteRepository) setupStatus(ctx context.Context, email string) (complete, found bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT complete FROM blog_setup WHERE email=?", email).Scan(&complete)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return complete, err == nil, err
}

// initializeSetup records the initial state before the application accepts requests.
func (s *sqliteRepository) initializeSetup(ctx context.Context, email string, complete bool) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO blog_setup (email, complete) VALUES (?, ?)", email, complete)
	return err
}

// completeSetup is idempotent so concurrent authenticated requests can finish safely.
func (s *sqliteRepository) completeSetup(ctx context.Context, email string) error {
	result, err := s.db.ExecContext(ctx, "UPDATE blog_setup SET complete=1 WHERE email=?", email)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("setup record is missing")
	}
	return nil
}

func (s *sqliteRepository) initialSetupEmail(ctx context.Context, fallback string) (string, error) {
	var email string
	err := s.db.QueryRowContext(ctx, "SELECT email FROM blog_setup ORDER BY rowid LIMIT 1").Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	return email, err
}

// assignUnownedContent adopts legacy posts and uploads without changing existing
// owners. Both updates commit together and repeated startup leaves them unchanged.
func (s *sqliteRepository) assignUnownedContent(ctx context.Context, owner string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE blog_current_posts SET author_id=? WHERE author_id=''", owner); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE blog_media SET uploaded_by=? WHERE uploaded_by=''", owner); err != nil {
		return err
	}
	return tx.Commit()
}
