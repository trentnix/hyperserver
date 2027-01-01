package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/trentnix/hyperserver/pkg/database"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	accounts "github.com/trentnix/hyperserver/pkg/services/user"
)

// GetToken reads stored metadata without consuming or checking the expiry of the token.
func (s *AccountRepository) GetToken(ctx context.Context, tokenHash, purpose string) (accounts.TokenMetadata, error) {
	if purpose != accounts.ResetTokenPurpose && purpose != accounts.VerificationTokenPurpose && purpose != accounts.PasswordSetupTokenPurpose && purpose != accounts.InvitationTokenPurpose {
		return accounts.TokenMetadata{}, hs_errors.WithCause(accounts.ErrToken, errors.New("invalid token purpose"))
	}
	if tokenHash == "" {
		return accounts.TokenMetadata{}, hs_errors.WithCause(accounts.ErrTokenNotSpecified, fmt.Errorf("get token by value"))
	}
	if s.db == nil {
		return accounts.TokenMetadata{}, database.ErrDatabaseUnavailable
	}

	var metadata accounts.TokenMetadata
	err := s.db.QueryRowContext(ctx, `SELECT user_id, token_hash, expires_at, token_type, email
		FROM `+userTokenTableName+` WHERE token_hash = ? AND token_type = ?`, tokenHash, purpose).
		Scan(&metadata.AccountID, &metadata.TokenHash, &metadata.ExpiresAt, &metadata.Purpose, &metadata.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return accounts.TokenMetadata{}, hs_errors.WithCause(accounts.ErrTokenNotFound, fmt.Errorf("get token by value"))
	}
	if err != nil {
		return accounts.TokenMetadata{}, hs_errors.WithCause(database.ErrDatabase, fmt.Errorf("get token by value: %w", err))
	}
	return metadata, nil
}

// InsertToken inserts token metadata without replacing or revoking existing tokens.
// The account schema must already exist. The raw token is never passed to storage.
func (s *AccountRepository) InsertToken(ctx context.Context, metadata accounts.TokenMetadata) error {
	if s.db == nil {
		return database.ErrDatabaseUnavailable
	}
	errInsertToken := errors.New("error creating a new token in the database")
	if metadata.AccountID == "" {
		return hs_errors.WithCause(accounts.ErrUserNotSpecified, errInsertToken)
	}
	if metadata.TokenHash == "" {
		return hs_errors.WithCause(accounts.ErrTokenNotSpecified, errInsertToken)
	}
	if metadata.ExpiresAt.IsZero() {
		return hs_errors.WithCause(accounts.ErrTokenExpirationNotSpecified, errInsertToken)
	}
	if metadata.Purpose != accounts.ResetTokenPurpose && metadata.Purpose != accounts.VerificationTokenPurpose && metadata.Purpose != accounts.PasswordSetupTokenPurpose && metadata.Purpose != accounts.InvitationTokenPurpose {
		return hs_errors.WithCause(accounts.ErrToken, errors.New("invalid token purpose"))
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO `+userTokenTableName+`
		(user_id, token_hash, expires_at, token_type, email) VALUES (?, ?, ?, ?, ?)`,
		metadata.AccountID, metadata.TokenHash, metadata.ExpiresAt, metadata.Purpose, metadata.Email)
	return err
}

// Verify consumes a validated verification token and verifies its email address
// in one transaction. The caller must read authorization metadata by token hash.
func (s *AccountRepository) Verify(ctx context.Context, authorization accounts.VerificationAuthorization) (*accounts.User, error) {
	if s.db == nil {
		return nil, database.ErrDatabaseUnavailable
	}
	if authorization.AccountID == "" || authorization.Email == "" || authorization.TokenHash == "" || authorization.ExpiresAt.IsZero() {
		return nil, hs_errors.WithCause(accounts.ErrToken, errors.New("invalid verification authorization"))
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	recipientKey, err := deleteTokenAndCheckExpiry(ctx, tx, authorization.AccountID, authorization.TokenHash, accounts.VerificationTokenPurpose, authorization.Email, authorization.ExpiresAt)
	if err != nil {
		return nil, err
	}

	account, err := scanAccount(tx.QueryRowContext(ctx, `UPDATE `+userTableName+`
		SET session_version = session_version + CASE WHEN verified AND NOT invited THEN 0 ELSE 1 END,
		invited = CASE WHEN registration_auth_type<>'' THEN FALSE ELSE invited END,
		verified = TRUE, updated_at = ? WHERE id = ? AND email_key = ?
		RETURNING `+accountColumns,
		time.Now(), authorization.AccountID, recipientKey))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, hs_errors.WithCause(accounts.ErrToken, errors.New("verification address changed or account no longer exists"))
	}
	if err != nil {
		return nil, err
	}

	if !account.Invited {
		if _, err := tx.ExecContext(ctx, "DELETE FROM usertoken WHERE user_id=? AND token_type=?", account.ID, accounts.InvitationTokenPurpose); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return account, nil
}

// deleteTokenAndCheckExpiry checks both expiry times and the recipient after
// acquiring the write lock. It returns the recipient's EmailKey for the account
// update. The caller must roll back on any error to restore the token.
func deleteTokenAndCheckExpiry(ctx context.Context, tx *sql.Tx, accountID, tokenHash, purpose, email string, suppliedExpiry time.Time) (string, error) {
	var expiresAt time.Time
	var storedEmail string
	err := tx.QueryRowContext(ctx, `DELETE FROM `+userTokenTableName+`
		WHERE user_id = ? AND token_hash = ? AND token_type = ?
		RETURNING expires_at, email`, accountID, tokenHash, purpose).
		Scan(&expiresAt, &storedEmail)
	if errors.Is(err, sql.ErrNoRows) {
		return "", hs_errors.WithCause(accounts.ErrTokenNotFound, err)
	}
	if err != nil {
		return "", err
	}

	now := time.Now()
	if !now.Before(expiresAt) || !now.Before(suppliedExpiry) {
		return "", accounts.ErrTokenExpired
	}
	recipientKey := accounts.EmailKey(storedEmail)
	if recipientKey == "" || recipientKey != accounts.EmailKey(email) {
		return "", accounts.ErrToken
	}
	return recipientKey, nil
}

// DeleteExpiredTokens removes a bounded batch without initializing or closing storage.
func (s *AccountRepository) DeleteExpiredTokens(ctx context.Context, limit int) (int64, error) {
	return DeleteExpiredTokens(ctx, s.db, limit)
}
