package accounttest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

// memoryRepository is a test adapter, not a supported application provider.
// Values are copied at the boundary. A single lock makes each operation atomic.
// Unlike SQLite, it checks all preconditions before changing either map.
type memoryRepository struct {
	mu       sync.Mutex
	accounts map[string]user.User
	tokens   map[tokenKey]user.TokenMetadata
	now      func() time.Time
}

type tokenKey struct{ account, hash string }

func TestOptionalAccountContracts(t *testing.T) {
	for _, name := range []string{"core", "password", "tokens", "reset", "verification"} {
		t.Run(name, func(t *testing.T) {
			open := func(*testing.T) user.AccountRepository {
				repo := &restrictedTokenRepository{memoryRepository: &memoryRepository{accounts: make(map[string]user.User), tokens: make(map[tokenKey]user.TokenMetadata), now: time.Now}, purpose: user.VerificationTokenPurpose}
				if name == "reset" {
					repo.purpose = user.ResetTokenPurpose
				}
				switch name {
				case "password":
					return struct {
						user.AccountRepository
						user.PasswordRepository
					}{repo, repo}
				case "tokens":
					return struct {
						user.AccountRepository
						user.TokenRepository
					}{repo, repo}
				case "reset":
					return struct {
						user.AccountRepository
						user.PasswordResetRepository
					}{repo, repo}
				case "verification":
					return struct {
						user.AccountRepository
						user.VerificationRepository
					}{repo, repo}
				default:
					return struct{ user.AccountRepository }{repo}
				}
			}
			Run(t, open)
			if name == "tokens" {
				RunTokens(t, open, user.VerificationTokenPurpose)
			}
		})
	}
}

// Reject unsupported purposes rather than hiding methods on an unrestricted store.
type restrictedTokenRepository struct {
	*memoryRepository
	purpose string
}

func (r *restrictedTokenRepository) InsertToken(ctx context.Context, token user.TokenMetadata) error {
	if token.Purpose != r.purpose {
		return fmt.Errorf("unsupported token purpose: %s", token.Purpose)
	}
	return r.memoryRepository.InsertToken(ctx, token)
}

func TestMemoryAccountContract(t *testing.T) {
	for _, clock := range []string{"local", "coarse remote"} {
		t.Run(clock, func(t *testing.T) {
			Run(t, func(*testing.T) user.AccountRepository {
				now := time.Now
				if clock == "coarse remote" {
					// Model a backend clock with second precision and modest skew.
					now = func() time.Time { return time.Now().Add(-2 * time.Minute).Truncate(time.Second) }
				}
				return &memoryRepository{
					accounts: make(map[string]user.User),
					tokens:   make(map[tokenKey]user.TokenMetadata),
					now:      now,
				}
			})
		})
	}
}

func (m *memoryRepository) GetByID(ctx context.Context, id string) (*user.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	u, ok := m.accounts[id]
	if !ok {
		return nil, user.ErrUserNotFound
	}
	return &u, nil
}

func (m *memoryRepository) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, u := range m.accounts {
		if user.EmailKey(u.Email) == user.EmailKey(email) {
			return &u, nil
		}
	}
	return nil, user.ErrUserNotFound
}

func (m *memoryRepository) GetToken(ctx context.Context, hash, purpose string) (user.TokenMetadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return user.TokenMetadata{}, err
	}
	for _, token := range m.tokens {
		if token.TokenHash == hash && token.Purpose == purpose {
			return token, nil
		}
	}
	return user.TokenMetadata{}, user.ErrTokenNotFound
}

func (m *memoryRepository) Create(ctx context.Context, u *user.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if u == nil || u.ID != "" || u.Email == "" {
		return errors.New("invalid new account")
	}
	if m.emailExists(u.Email, "") {
		return user.ErrEmailAlreadyExists
	}

	created := *u
	created.ID = uuid.NewString()
	created.CreatedAt = m.now()
	created.UpdatedAt = created.CreatedAt
	created.SessionVersion = 1
	m.accounts[created.ID] = created
	*u = created
	return nil
}

func (m *memoryRepository) InsertToken(ctx context.Context, token user.TokenMetadata) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if token.AccountID == "" || token.TokenHash == "" || token.ExpiresAt.IsZero() ||
		(token.Purpose != user.ResetTokenPurpose && token.Purpose != user.VerificationTokenPurpose && token.Purpose != user.InvitationTokenPurpose) {
		return errors.New("invalid token metadata")
	}
	if _, ok := m.accounts[token.AccountID]; !ok {
		return user.ErrUserNotFound
	}
	key := tokenKey{token.AccountID, token.TokenHash}
	if _, ok := m.tokens[key]; ok {
		return errors.New("duplicate token")
	}
	m.tokens[key] = token
	return nil
}

func (m *memoryRepository) Update(ctx context.Context, u *user.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if u == nil || u.Email == "" {
		return errors.New("invalid account")
	}
	stored, ok := m.accounts[u.ID]
	if !ok {
		return user.ErrUserNotFound
	}
	if stored.SessionVersion != u.SessionVersion {
		return user.ErrUserChanged
	}
	if m.emailExists(u.Email, u.ID) {
		return user.ErrEmailAlreadyExists
	}

	updated := *u
	updated.CreatedAt = stored.CreatedAt
	updated.UpdatedAt = m.now()
	emailChanged := user.EmailKey(stored.Email) != user.EmailKey(u.Email)
	if emailChanged || stored.Password != u.Password || stored.RegistrationAuthType != u.RegistrationAuthType ||
		stored.Verified != u.Verified || stored.VerificationRequired != u.VerificationRequired ||
		stored.Role != u.Role || stored.Invited != u.Invited {
		updated.SessionVersion++
	}
	if emailChanged {
		for key, token := range m.tokens {
			if token.AccountID == u.ID {
				delete(m.tokens, key)
			}
		}
	}
	m.accounts[u.ID] = updated
	u.UpdatedAt, u.SessionVersion = updated.UpdatedAt, updated.SessionVersion
	return nil
}

func (m *memoryRepository) ChangePassword(ctx context.Context, u *user.User, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if u == nil || hash == "" {
		return errors.New("invalid password change")
	}
	stored, ok := m.accounts[u.ID]
	if !ok || stored.Password != u.Password || stored.RegistrationAuthType != u.RegistrationAuthType || stored.SessionVersion != u.SessionVersion {
		return errors.New("account changed or no longer exists")
	}

	stored.Password, stored.UpdatedAt = hash, m.now()
	stored.SessionVersion++
	m.accounts[u.ID] = stored
	u.Password, u.UpdatedAt, u.SessionVersion = stored.Password, stored.UpdatedAt, stored.SessionVersion
	return nil
}

func (m *memoryRepository) ResetPassword(ctx context.Context, u *user.User, auth user.ResetAuthorization, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if u == nil || hash == "" || auth.AccountID != u.ID {
		return errors.New("invalid reset")
	}
	if err := m.checkToken(auth.AccountID, auth.TokenHash, user.ResetTokenPurpose, auth.ExpiresAt); err != nil {
		return err
	}
	stored, ok := m.accounts[u.ID]
	recipient := user.EmailKey(m.tokens[tokenKey{auth.AccountID, auth.TokenHash}].Email)
	if !ok || recipient == "" || recipient != user.EmailKey(u.Email) || recipient != user.EmailKey(stored.Email) ||
		stored.Password != u.Password || stored.RegistrationAuthType != u.RegistrationAuthType {
		return hs_errors.WithCause(user.ErrToken, errors.New("account changed"))
	}

	stored.Password, stored.UpdatedAt = hash, m.now()
	stored.SessionVersion++
	m.accounts[u.ID] = stored
	delete(m.tokens, tokenKey{auth.AccountID, auth.TokenHash})
	*u = stored
	return nil
}

func (m *memoryRepository) Verify(ctx context.Context, auth user.VerificationAuthorization) (*user.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.checkToken(auth.AccountID, auth.TokenHash, user.VerificationTokenPurpose, auth.ExpiresAt); err != nil {
		return nil, err
	}
	stored, ok := m.accounts[auth.AccountID]
	token := m.tokens[tokenKey{auth.AccountID, auth.TokenHash}]
	if !ok || token.Email == "" || user.EmailKey(token.Email) != user.EmailKey(auth.Email) || user.EmailKey(stored.Email) != user.EmailKey(auth.Email) {
		return nil, hs_errors.WithCause(user.ErrToken, errors.New("verification address changed"))
	}

	if !stored.Verified || stored.Invited {
		stored.SessionVersion++
	}
	if stored.RegistrationAuthType != "" {
		stored.Invited = false
	}
	stored.Verified, stored.UpdatedAt = true, m.now()
	m.accounts[stored.ID] = stored
	delete(m.tokens, tokenKey{auth.AccountID, auth.TokenHash})
	if !stored.Invited {
		for key, token := range m.tokens {
			if token.AccountID == stored.ID && token.Purpose == user.InvitationTokenPurpose {
				delete(m.tokens, key)
			}
		}
	}
	return &stored, nil
}

// Helpers below run with mu held. Failed checks never change either map.
func (m *memoryRepository) emailExists(email, exceptID string) bool {
	for id, u := range m.accounts {
		if id != exceptID && user.EmailKey(u.Email) == user.EmailKey(email) {
			return true
		}
	}
	return false
}

func (m *memoryRepository) checkToken(id, hash, purpose string, suppliedExpiry time.Time) error {
	token, ok := m.tokens[tokenKey{id, hash}]
	if !ok || token.Purpose != purpose {
		return user.ErrTokenNotFound
	}
	now := m.now()
	if !now.Before(token.ExpiresAt) || !now.Before(suppliedExpiry) {
		return user.ErrTokenExpired
	}
	return nil
}
