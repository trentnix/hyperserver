package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/trentnix/hyperserver/pkg/database"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	accounts "github.com/trentnix/hyperserver/pkg/services/user"
)

// ChangePassword stores a validated password hash and invalidates all existing
// authenticated sessions. A concurrent account change rejects the operation.
// The supplied user changes only after the database update succeeds.
func (s *AccountRepository) ChangePassword(ctx context.Context, u *accounts.User, passwordHash string) error {
	if u == nil || u.ID == "" {
		return accounts.ErrUserNotSpecified
	}
	if s.db == nil {
		return database.ErrDatabaseUnavailable
	}
	if passwordHash == "" {
		return errors.New("a password hash is required")
	}

	now := time.Now()
	result, err := s.db.ExecContext(ctx, `UPDATE user
		SET password = ?, updated_at = ?, session_version = session_version + 1
		WHERE id = ? AND password = ? AND registration_auth_type = ? AND session_version = ?`,
		passwordHash, now, u.ID, u.Password, u.RegistrationAuthType, u.SessionVersion)
	if err != nil {
		return err
	}

	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("account changed or no longer exists")
	}

	u.Password = passwordHash
	u.UpdatedAt = now
	u.SessionVersion++
	return nil
}

// ResetPassword consumes a validated reset token and updates the password in one
// transaction. The caller must read authorization metadata by token hash.
func (s *AccountRepository) ResetPassword(ctx context.Context, u *accounts.User, authorization accounts.ResetAuthorization, passwordHash string) error {
	return s.replacePassword(ctx, u, accounts.TokenMetadata{AccountID: authorization.AccountID, TokenHash: authorization.TokenHash, ExpiresAt: authorization.ExpiresAt, Purpose: accounts.ResetTokenPurpose}, passwordHash)
}

// SetupPassword enrolls a password only while the authenticated account snapshot
// is current. Setup tokens cannot be consumed by ResetPassword.
func (s *AccountRepository) SetupPassword(ctx context.Context, u *accounts.User, token accounts.TokenMetadata, passwordHash string) error {
	if token.Purpose != accounts.PasswordSetupTokenPurpose || accounts.EmailKey(token.Email) == "" {
		return accounts.ErrToken
	}
	if u == nil || u.Password != "" || u.NeedsVerification() {
		return accounts.ErrUserChanged
	}
	if accounts.EmailKey(token.Email) != accounts.EmailKey(u.Email) {
		return accounts.ErrToken
	}
	return s.replacePassword(ctx, u, token, passwordHash)
}

func (s *AccountRepository) replacePassword(ctx context.Context, u *accounts.User, authorization accounts.TokenMetadata, passwordHash string) error {
	if u == nil || u.ID == "" {
		return accounts.ErrUserNotSpecified
	}
	if s.db == nil {
		return database.ErrDatabaseUnavailable
	}
	if passwordHash == "" {
		return errors.New("a password hash is required")
	}
	if authorization.AccountID != u.ID || authorization.TokenHash == "" || authorization.ExpiresAt.IsZero() {
		return hs_errors.WithCause(accounts.ErrToken, errors.New("invalid reset authorization"))
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	recipientKey, err := deleteTokenAndCheckExpiry(ctx, tx, authorization.AccountID, authorization.TokenHash, authorization.Purpose, u.Email, authorization.ExpiresAt)
	if err != nil {
		return err
	}
	now := time.Now()

	// Only update the password. Do not overwrite unrelated account changes with
	// the snapshot used for form validation or the previous-password check.
	updated, err := scanAccount(tx.QueryRowContext(ctx, `UPDATE `+userTableName+` SET password = ?, updated_at = ?, session_version = session_version + 1
		WHERE id = ? AND password = ? AND registration_auth_type = ? AND email_key = ?
		AND (? = 0 OR (password = '' AND session_version = ? AND (verified = 1 OR verification_required = 0)))
		RETURNING `+accountColumns,
		passwordHash, now, u.ID, u.Password, u.RegistrationAuthType, recipientKey, authorization.Purpose == accounts.PasswordSetupTokenPurpose, u.SessionVersion))
	if errors.Is(err, sql.ErrNoRows) {
		return hs_errors.WithCause(accounts.ErrToken, errors.New("account changed or no longer exists"))
	}
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	*u = *updated
	return nil
}
