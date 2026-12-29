package user

import (
	"context"
	"time"
)

const (
	// ResetTokenPurpose identifies a password-reset token in account storage.
	ResetTokenPurpose = "auth-reset"
	// VerificationTokenPurpose identifies an email-verification token in account storage.
	VerificationTokenPurpose = "auth-verification"
	// PasswordSetupTokenPurpose authorizes authenticated password enrollment, not recovery.
	PasswordSetupTokenPurpose = "auth-password-setup"
)

// PasswordSetupRepository optionally supports authenticated password enrollment.
// SetupPassword must atomically consume an unexpired setup token bound to u's ID
// and current email, require a verified account with no password and the same
// SessionVersion, store the supplied hash, and increment SessionVersion.
// Recheck stored and supplied expiry after acquiring the write lock. Reject other
// token purposes. Failure preserves both account and token. Success refreshes u.
// The caller must authenticate u and validate and hash the new password.
type PasswordSetupRepository interface {
	TokenRepository
	SetupPassword(ctx context.Context, u *User, token TokenMetadata, passwordHash string) error
}

// TokenMaintenance is an optional account-provider capability, separate from
// AccountRepository. A batch deletes at most limit expired tokens. Implementations
// must honor cancellation, preserve live tokens, and report the deleted count.
type TokenMaintenance interface {
	DeleteExpiredTokens(ctx context.Context, limit int) (int64, error)
}

// SingleAccountReader optionally identifies a site's sole registered account.
// Return an independent User when exactly one account exists, or nil without an
// error for zero or multiple accounts. Reads must honor context cancellation.
type SingleAccountReader interface {
	SingleAccount(context.Context) (*User, error)
}

// AccountRepository stores accounts for authentication. Reads of missing accounts
// must return ErrUserNotFound. Other failures must remain errors. Implementations
// must honor cancellation and support concurrent calls. Successful reads must
// return independent, non-nil User values.
// Callers must not share mutable User arguments between concurrent operations.
// Successful writes must be committed and visible to subsequent reads. Providers
// must document restart and crash durability for their storage configuration.
// Accounts do not expire. Passwords, tokens, and email verification use optional capabilities.
type AccountRepository interface {
	GetByID(context.Context, string) (*User, error)
	// GetByEmail matches by EmailKey. Create and Update must enforce uniqueness
	// using the same key, while preserving the original address in User.Email.
	GetByEmail(context.Context, string) (*User, error)
	// Create inserts only. Duplicate emails return an error matching ErrEmailAlreadyExists.
	// Failure must leave stored accounts and u unchanged. Success fills in the ID,
	// timestamps, and initial SessionVersion of 1. Password is already hashed.
	Create(context.Context, *User) error
	// Update changes an existing account by ID. Missing accounts return ErrUserNotFound,
	// stale SessionVersion values return ErrUserChanged, and duplicate emails return
	// an error matching ErrEmailAlreadyExists. The caller must preserve the version from its
	// account read and validate and hash any new password before calling.
	// Changes to Password, EmailKey(Email), RegistrationAuthType, Verified, VerificationRequired, Role, or Invited
	// must increment SessionVersion. Otherwise, the version must stay unchanged.
	// ID and CreatedAt must stay unchanged. An email key change must also revoke the account's
	// reset, verification, and invitation tokens. These changes must commit together and preserve other tokens.
	// Success updates u's UpdatedAt and SessionVersion. Failure must leave u and storage unchanged.
	// SessionVersion guards security changes, not every edit. Concurrent edits that
	// leave the version unchanged can overwrite each other.
	Update(context.Context, *User) error
}

// PasswordRepository optionally supports authenticated password changes.
type PasswordRepository interface {
	// ChangePassword atomically replaces the password hash and increments SessionVersion
	// only if the stored password, registration provider, and SessionVersion match u.
	// A missing account or a mismatch must return an error. Failure must leave storage
	// and u unchanged. Success updates u's Password, UpdatedAt, and SessionVersion.
	// The caller must validate and hash the new password before calling.
	ChangePassword(ctx context.Context, u *User, passwordHash string) error
}

// TokenRepository optionally stores recipient-bound account tokens.
// Token redemption must enforce expiry without depending on cleanup.
type TokenRepository interface {
	// GetToken reads metadata matching the token hash and purpose without consuming it.
	// Missing tokens return ErrTokenNotFound. Expired tokens remain readable so the
	// caller can distinguish expiry from absence. Other failures must remain errors.
	GetToken(ctx context.Context, tokenHash, purpose string) (TokenMetadata, error)
	// InsertToken inserts only. The account ID and token hash identify the record.
	// Duplicate records must return an error without replacing the stored token.
	// Failure must leave storage unchanged. Success must not change other tokens or accounts.
	// Token generation and delivery belong to the caller. Preserve the recipient Email.
	InsertToken(context.Context, TokenMetadata) error
}

// PasswordResetRepository optionally supports atomic password recovery.
type PasswordResetRepository interface {
	TokenRepository
	// ResetPassword atomically consumes the exact reset token, replaces the password,
	// and increments SessionVersion. The caller must validate the token's stored hash,
	// reset purpose, account identity, and recipient, and validate and hash the new password.
	// Implementations must match the stored token's hash, account, and reset purpose.
	// The stored recipient must be nonempty and match both u.Email and the current
	// account email by EmailKey. Recheck the recipient and both supplied and stored
	// expiry when consuming the token, including after any wait for storage.
	// A missing token returns ErrTokenNotFound. Expiry returns ErrTokenExpired.
	// A recipient mismatch returns ErrToken. A missing account or changed password
	// or provider returns ErrToken, ErrUserNotFound, or ErrUserChanged.
	// Storage failures must remain separate from token rejections.
	// Success refreshes u from storage. Failure must leave u and storage unchanged.
	// Other account fields and tokens must remain unchanged.
	ResetPassword(ctx context.Context, u *User, authorization ResetAuthorization, passwordHash string) error
}

// VerificationRepository optionally supports atomic email verification.
type VerificationRepository interface {
	TokenRepository
	// Verify atomically consumes the exact verification token and marks its account
	// verified only if the current and stored recipient emails have the same EmailKey.
	// The caller must validate the stored hash, verification purpose, account ID, and email.
	// Implementations must match the stored token's hash, account, and verification
	// purpose and recipient email and recheck supplied and stored expiry, including after
	// any wait for storage. Missing tokens return ErrTokenNotFound. Expiry returns ErrTokenExpired.
	// A missing account or changed email returns ErrToken or ErrUserNotFound.
	// Storage failures must remain separate from token rejections.
	// Success updates UpdatedAt and increments SessionVersion only if the account
	// was not already verified or was invited. For a registered invited account,
	// success also clears Invited and revokes invitation tokens. It returns the
	// committed account. Other fields and tokens must stay unchanged.
	// Failure must return nil and leave storage unchanged.
	Verify(context.Context, VerificationAuthorization) (*User, error)
}

// TokenMetadata contains only the fields needed to store an issued account token.
// AccountID, TokenHash, and ExpiresAt must be set. Purpose must be ResetTokenPurpose,
// VerificationTokenPurpose, PasswordSetupTokenPurpose, or InvitationTokenPurpose
// when storage supports those operations.
// TokenHash is the lowercase hexadecimal SHA-256 hash of the opaque token.
// The raw token must not be passed to storage. Email must contain the recipient at issuance.
type TokenMetadata struct {
	AccountID string
	TokenHash string
	Purpose   string
	ExpiresAt time.Time
	Email     string
}

// ResetAuthorization carries metadata read by hash from account storage.
// Providers must recheck the metadata when consuming the token.
type ResetAuthorization struct {
	AccountID string
	TokenHash string
	ExpiresAt time.Time
}

// VerificationAuthorization carries metadata read by hash from account storage.
// Providers must recheck the recipient email and expiry when consuming the token.
type VerificationAuthorization struct {
	AccountID string
	Email     string
	TokenHash string
	ExpiresAt time.Time
}
