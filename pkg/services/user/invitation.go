package user

import (
	"context"
	"time"
)

// InvitationTokenPurpose identifies tokens issued to accept an invitation.
const InvitationTokenPurpose = "auth-invitation"

type invitationKey struct{}

// WithInvitation carries the link token through the application's registration
// handler. It is not authorization until storage validates and consumes it.
func WithInvitation(ctx context.Context, raw string) context.Context {
	return context.WithValue(ctx, invitationKey{}, raw)
}

// NewInvitationToken creates an unsaved token bound to u's ID and email.
// The lifetime must be positive. Pass [AuthToken.Metadata] to
// [AdministrationRepository.InviteUser] and send the raw token to the recipient.
func NewInvitationToken(u *User, expiration time.Duration) (*AuthToken, error) {
	return newAuthToken(u, expiration, InvitationTokenPurpose)
}

// RegistrationInvitation checks the token supplied by [WithInvitation]
// without consuming it. A nonempty email must match the recipient. If no
// token was supplied, it returns nil, nil.
func RegistrationInvitation(ctx context.Context, accounts AccountRepository, email string) (*TokenMetadata, error) {
	raw, _ := ctx.Value(invitationKey{}).(string)
	if raw == "" {
		return nil, nil
	}
	token, err := loadToken(ctx, accounts, raw, InvitationTokenPurpose)
	if err != nil {
		return nil, err
	}
	if email != "" && EmailKey(token.Email) != EmailKey(email) {
		return nil, ErrToken
	}
	return &token, nil
}

// ValidateInvitation returns the account for a valid, unexpired invitation
// whose recipient still matches the account email. It does not consume the
// token or grant access. Use [InvitationRepository] to complete acceptance.
func ValidateInvitation(ctx context.Context, accounts AccountRepository, raw string) (*User, error) {
	return validateToken(ctx, accounts, raw, InvitationTokenPurpose)
}
