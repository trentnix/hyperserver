package user

import (
	"context"
	"errors"
)

var (
	// ErrLastAdministrator protects the last eligible administrator from losing that role.
	ErrLastAdministrator = errors.New("Keep at least one active admin.")
	// ErrAccessDenied indicates insufficient authority to manage accounts.
	ErrAccessDenied = errors.New("You don't have permission to manage users.")
	// ErrAlreadyActive indicates an invitation targeted an account with accepted access.
	ErrAlreadyActive = errors.New("This user already has site access.")
	// ErrRemoveSelf indicates an administrator tried to remove their own access.
	ErrRemoveSelf = errors.New("You can't remove your own access.")
)

// EligibleForRole reports whether a registered account has verified its email
// and accepted access. Optional login verification does not waive this check.
func (u *User) EligibleForRole() bool {
	return u != nil && u.ID != "" && u.RegistrationAuthType != "" && u.Verified && !u.Invited
}

// AdministrationRepository manages application-defined roles and invitations.
// After initial setup, writes must recheck the actor's administrator role and
// [User.EligibleForRole] in the transaction. Role changes check SessionVersion
// and invalidate existing sessions. An empty role removes access while retaining
// the account and its content. The last eligible administrator must keep that role.
type AdministrationRepository interface {
	// ListUsers returns accounts with a role, including pending invitations.
	ListUsers(context.Context) ([]User, error)
	// InitializeRole assigns the initial role only if the account satisfies
	// EligibleForRole and no account has a role. Otherwise it leaves accounts unchanged.
	InitializeRole(ctx context.Context, email, role string) error
	// InviteUser creates a pending account or reinvites a pending or removed
	// account. Set u.SessionVersion to zero for a new account or supply the
	// version read from storage. Replace earlier invitation tokens atomically
	// and preserve existing credentials and verification requirements.
	InviteUser(ctx context.Context, actorID, administratorRole string, u *User, token TokenMetadata) error
	// ChangeUserRole applies u.Role at the supplied session version. It returns
	// [ErrUserNotFound] for accounts without a role and [ErrRemoveSelf] if the
	// actor tries to remove their own access. Use InviteUser to restore access.
	ChangeUserRole(ctx context.Context, actorID, administratorRole string, u *User) error
}

// InvitationRepository completes invitations without changing registered
// credentials. Callers must validate/hash passwords and authenticate external
// identities. All operations must be atomic and preserve inputs on failure.
type InvitationRepository interface {
	TokenRepository
	// RegisterInvited accepts only credential-free invited accounts. A valid
	// invitation token or verified external identity proves email ownership.
	// Otherwise email registration follows u.VerificationRequired before accepting access.
	RegisterInvited(ctx context.Context, u *User, token *TokenMetadata, identity *ExternalIdentity) error
	// AcceptInvitation requires an authenticated account snapshot. A verified
	// account, or one that does not require verification, can accept without a token.
	// Otherwise a valid email-bound token is required. Only a valid token proves
	// email ownership. Storage rechecks the version, pending flag, recipient, and expiry.
	AcceptInvitation(ctx context.Context, u *User, token *TokenMetadata) error
}
