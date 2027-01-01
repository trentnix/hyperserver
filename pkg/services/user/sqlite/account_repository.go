// Package sqlite provides account and token storage using a borrowed SQLite pool.
// Applications initialize the repository before use and close the pool after its consumers stop.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/mattn/go-sqlite3"
	"github.com/trentnix/hyperserver/pkg/database"
	dbsqlite "github.com/trentnix/hyperserver/pkg/database/sqlite"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	accounts "github.com/trentnix/hyperserver/pkg/services/user"
)

// AccountRepository stores accounts using an existing SQLite pool.
// Call Initialize before use. The pool's owner must close it after consumers stop.
type AccountRepository struct{ db *sql.DB }

// NewAccountRepository borrows db. It does not open, initialize, or close storage.
func NewAccountRepository(db *sql.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

// accountColumns and scanAccount must use the same field order.
const accountColumns = "id, email, verified, verification_required, created_at, updated_at, registration_auth_type, password, session_version, role, invited"

func scanAccount(row interface{ Scan(...any) error }) (*accounts.User, error) {
	var u accounts.User
	if err := row.Scan(
		&u.ID, &u.Email, &u.Verified, &u.VerificationRequired,
		&u.CreatedAt, &u.UpdatedAt, &u.RegistrationAuthType, &u.Password, &u.SessionVersion, &u.Role, &u.Invited,
	); err != nil {
		return nil, err
	}
	return &u, nil
}

var _ accounts.AccountRepository = (*AccountRepository)(nil)
var _ accounts.PasswordRepository = (*AccountRepository)(nil)
var _ accounts.TokenRepository = (*AccountRepository)(nil)
var _ accounts.PasswordResetRepository = (*AccountRepository)(nil)
var _ accounts.VerificationRepository = (*AccountRepository)(nil)
var _ accounts.PasswordSetupRepository = (*AccountRepository)(nil)
var _ accounts.TokenMaintenance = (*AccountRepository)(nil)
var _ accounts.SingleAccountReader = (*AccountRepository)(nil)

// SingleAccount returns the sole account without counting the entire table.
func (s *AccountRepository) SingleAccount(ctx context.Context) (*accounts.User, error) {
	if s.db == nil {
		return nil, database.ErrDatabaseUnavailable
	}
	query := `SELECT ` + accountColumns + ` FROM user
		WHERE (SELECT count(*) FROM (SELECT 1 FROM user LIMIT 2)) = 1 LIMIT 1`
	u, err := scanAccount(s.db.QueryRowContext(ctx, query))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// Initialize prepares the account schema using the borrowed pool. It can be
// repeated or retried after failure and never closes the pool.
func (s *AccountRepository) Initialize(ctx context.Context) error {
	return PrepareDatabase(ctx, s.db)
}

// CheckHealth checks that the account table can be read without loading an account.
// It is safe for concurrent calls and honors ctx.
func (s *AccountRepository) CheckHealth(ctx context.Context) error {
	if s.db == nil {
		return database.ErrDatabaseUnavailable
	}
	var count int
	return dbsqlite.ReadHealth(ctx, s.db, "SELECT COUNT(*) FROM (SELECT 1 FROM "+userTableName+" LIMIT 1)", &count)
}

// GetByID loads an account by ID, or returns [accounts.ErrUserNotFound].
func (s *AccountRepository) GetByID(ctx context.Context, id string) (*accounts.User, error) {
	if s.db == nil {
		return nil, hs_errors.WithCause(database.ErrDatabaseUnavailable, fmt.Errorf("no database connection is specified"))
	}

	if id == "" {
		return nil, fmt.Errorf("a users.id value must be specified to retrieve a user")
	}

	query := `SELECT ` + accountColumns + ` FROM ` + userTableName + ` WHERE id = ?`

	u, err := scanAccount(s.db.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, hs_errors.WithCause(accounts.ErrUserNotFound, err)
	}
	if err != nil {
		return nil, err
	}

	return u, nil
}

// GetByEmail loads an account using [accounts.EmailKey], or returns [accounts.ErrUserNotFound].
func (s *AccountRepository) GetByEmail(ctx context.Context, email string) (*accounts.User, error) {
	if s.db == nil {
		return nil, hs_errors.WithCause(database.ErrDatabaseUnavailable, fmt.Errorf("no database connection is specified"))
	}

	if email == "" {
		return nil, fmt.Errorf("a users.email value must be specified to retrieve a user")
	}

	query := `SELECT ` + accountColumns + ` FROM ` + userTableName + ` WHERE email_key = ?`

	user, err := scanAccount(s.db.QueryRowContext(ctx, query, accounts.EmailKey(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, hs_errors.WithCause(accounts.ErrUserNotFound, err)
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

// Create inserts a new account. An existing email returns an error matching [accounts.ErrEmailAlreadyExists].
// The supplied user is unchanged if insertion fails.
func (s *AccountRepository) Create(ctx context.Context, user *accounts.User) error {
	if user == nil {
		return accounts.ErrUserNotSpecified
	}
	if user.ID != "" {
		return fmt.Errorf("a new user must not already have an id")
	}
	if user.Email == "" {
		return fmt.Errorf("a user email must be specified to create a user")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.db == nil {
		return hs_errors.WithCause(database.ErrDatabaseUnavailable, fmt.Errorf("no database connection is specified"))
	}

	created := *user
	created.ID = uuid.New().String()
	created.CreatedAt = time.Now()
	created.UpdatedAt = created.CreatedAt
	created.SessionVersion = 1

	query := fmt.Sprintf(`
        INSERT INTO %s (id, email, email_key, verified, verification_required, created_at, updated_at, registration_auth_type, password, role, invited)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `, userTableName)

	if _, err := s.db.ExecContext(ctx, query,
		created.ID, created.Email, accounts.EmailKey(created.Email), created.Verified, created.VerificationRequired,
		created.CreatedAt, created.UpdatedAt, created.RegistrationAuthType, created.Password, created.Role, created.Invited); err != nil {
		return accountWriteError(err)
	}
	*user = created
	return nil
}

// Update changes an existing account by ID. It never inserts an account and
// returns [accounts.ErrUserNotFound] if the ID no longer exists. Changing the email address
// revokes reset, verification, and invitation tokens in the same transaction. Changes to credentials,
// email, provider, or verification settings also invalidate authenticated sessions.
// The supplied user must carry the security version from Create or an account read.
// Equivalent email spellings preserve tokens and the session version.
// If security state has since changed, Update returns [accounts.ErrUserChanged] without
// changing the account, its tokens, or the supplied user. Reload the account and
// reapply the intended edit before retrying. Do not copy only the new version.
func (s *AccountRepository) Update(ctx context.Context, user *accounts.User) error {
	if user == nil {
		return accounts.ErrUserNotSpecified
	}
	if user.ID == "" {
		return fmt.Errorf("a user.id value must be specified to update a user record")
	}
	if user.Email == "" {
		return fmt.Errorf("a user email must be specified to update a user")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.db == nil {
		return hs_errors.WithCause(database.ErrDatabaseUnavailable, fmt.Errorf("no database connection is specified"))
	}

	updated := *user
	updated.UpdatedAt = time.Now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Revoke before updating so the comparison uses the stored email address.
	// Starting with a write also avoids upgrading a SQLite read transaction.
	_, err = tx.ExecContext(ctx, `DELETE FROM `+userTokenTableName+`
		WHERE user_id = ? AND token_type IN (?, ?, ?)
		AND EXISTS (SELECT 1 FROM `+userTableName+` WHERE id = ? AND email_key <> ?)`,
		user.ID, accounts.ResetTokenPurpose, accounts.VerificationTokenPurpose, accounts.InvitationTokenPurpose,
		user.ID, accounts.EmailKey(user.Email))
	if err != nil {
		return err
	}

	query := fmt.Sprintf(`
        UPDATE %s
        SET email = :email,
			email_key = :email_key,
            verified = :verified,
			verification_required = :verification_required,
            updated_at = :updated_at,
            registration_auth_type = :registration_auth_type,
            session_version = session_version + CASE WHEN password IS NOT :password
                OR email_key IS NOT :email_key OR verified IS NOT :verified
                OR verification_required IS NOT :verification_required
                OR registration_auth_type IS NOT :registration_auth_type
                OR role IS NOT :role OR invited IS NOT :invited THEN 1 ELSE 0 END,
            role = :role, invited = :invited,
            password = :password
        WHERE id = :id AND session_version = :session_version
    `, userTableName)

	result, err := tx.ExecContext(ctx, query,
		sql.Named("email", updated.Email),
		sql.Named("email_key", accounts.EmailKey(updated.Email)),
		sql.Named("verified", updated.Verified),
		sql.Named("verification_required", updated.VerificationRequired),
		sql.Named("updated_at", updated.UpdatedAt),
		sql.Named("registration_auth_type", updated.RegistrationAuthType),
		sql.Named("password", updated.Password),
		sql.Named("role", updated.Role),
		sql.Named("invited", updated.Invited),
		sql.Named("id", updated.ID),
		sql.Named("session_version", updated.SessionVersion))
	if err != nil {
		return accountWriteError(err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}

	err = tx.QueryRowContext(ctx, `SELECT session_version FROM user WHERE id = ?`, user.ID).Scan(&updated.SessionVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return hs_errors.WithCause(accounts.ErrUserNotFound, sql.ErrNoRows)
	}
	if err != nil {
		return err
	}
	if count == 0 {
		return accounts.ErrUserChanged
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	user.UpdatedAt = updated.UpdatedAt
	user.SessionVersion = updated.SessionVersion
	return nil
}

func accountWriteError(err error) error {
	var constraint sqlite3.Error
	// The email key is the account table's only UNIQUE constraint. Primary-key conflicts
	// and other constraint failures must remain storage errors.
	if errors.As(err, &constraint) && constraint.ExtendedCode == sqlite3.ErrConstraintUnique {
		return fmt.Errorf("%w: %w", accounts.ErrEmailAlreadyExists, err)
	}
	return err
}
