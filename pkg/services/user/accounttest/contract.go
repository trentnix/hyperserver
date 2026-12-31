// Package accounttest checks account storage through its consumer contract.
// Import it from provider tests, not application code.
package accounttest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/pkg/services/user"
)

// Run checks core accounts and optional account capabilities.
// Unsupported capability checks are skipped. Each factory call must provide isolated
// storage and register cleanup with t. Backend-specific I/O failures, locking,
// schema mappings, clock boundaries, timestamp precision, and durability tests
// remain with the provider. Returned timestamps must match committed values.
func Run(t *testing.T, open func(*testing.T) user.AccountRepository) {
	t.Helper()
	t.Run("create and field preservation", func(t *testing.T) {
		repo := open(t)
		for _, lookup := range []func(context.Context, string) (*user.User, error){repo.GetByID, repo.GetByEmail} {
			got, err := lookup(t.Context(), "missing@example.invalid")
			if got != nil || !errors.Is(err, user.ErrUserNotFound) {
				t.Fatalf("missing account = %v, %v", got, err)
			}
		}

		original := newAccount("O'Neil.Σ@example.invalid")
		original.Role, original.Invited = "poster", true
		want := original
		must(t, repo.Create(t.Context(), &original))
		if original.ID == "" || original.SessionVersion != 1 || original.CreatedAt.IsZero() || original.UpdatedAt.IsZero() {
			t.Fatal("create did not supply identity, timestamps, and initial security version")
		}
		want.ID, want.CreatedAt, want.UpdatedAt, want.SessionVersion = original.ID, original.CreatedAt, original.UpdatedAt, 1
		assertAccount(t, original, want)
		byEmail, err := repo.GetByEmail(t.Context(), "o'neil.ς@EXAMPLE.INVALID")
		must(t, err)
		if byEmail == nil {
			t.Fatal("successful lookup returned nil")
		}
		assertAccount(t, *byEmail, original)
		original.Email = "not saved"
		assertAccount(t, load(t, repo, want.ID), want)

		// Exercise both boolean values and a different provider at creation.
		verified := newAccount("verified@example.invalid")
		verified.Verified, verified.VerificationRequired = true, false
		verified.RegistrationAuthType = "another provider"
		must(t, repo.Create(t.Context(), &verified))
		assertAccount(t, load(t, repo, verified.ID), verified)
		if !verified.Verified || verified.VerificationRequired || verified.RegistrationAuthType != "another provider" {
			t.Fatal("create changed supplied account fields")
		}
	})

	t.Run("initial role requires verified email even when login does not", func(t *testing.T) {
		repo := open(t)
		admins := capability[user.AdministrationRepository](t, repo)
		account := newAccount("owner@example.invalid")
		account.VerificationRequired = false
		must(t, repo.Create(t.Context(), &account))
		must(t, admins.InitializeRole(t.Context(), account.Email, "admin"))
		assertAccount(t, load(t, repo, account.ID), account)

		account.Verified = true
		must(t, repo.Update(t.Context(), &account))
		must(t, admins.InitializeRole(t.Context(), account.Email, "admin"))
		if got := load(t, repo, account.ID).Role; got != "admin" {
			t.Fatalf("verified account role = %q, want admin", got)
		}
	})

	t.Run("only verified administrators can act or count toward the minimum", func(t *testing.T) {
		repo := open(t)
		admins := capability[user.AdministrationRepository](t, repo)
		admin := newAccount("admin@example.invalid")
		admin.Role, admin.Verified = "admin", true
		must(t, repo.Create(t.Context(), &admin))
		other := newAccount("other@example.invalid")
		other.Role, other.VerificationRequired = "admin", false
		must(t, repo.Create(t.Context(), &other))

		demoted := admin
		demoted.Role = "poster"
		if err := admins.ChangeUserRole(t.Context(), other.ID, "admin", &demoted); !errors.Is(err, user.ErrAccessDenied) {
			t.Fatalf("unverified actor: %v", err)
		}
		if err := admins.ChangeUserRole(t.Context(), admin.ID, "admin", &demoted); !errors.Is(err, user.ErrLastAdministrator) {
			t.Fatalf("demoting the only verified administrator: %v", err)
		}
		assertAccount(t, load(t, repo, admin.ID), admin)
	})

	for _, by := range []string{"ID", "email"} {
		t.Run("independent reads/"+by, func(t *testing.T) {
			repo := open(t)
			original := create(t, repo, "independent@example.invalid")
			lookup, key := repo.GetByID, original.ID
			if by == "email" {
				lookup, key = repo.GetByEmail, original.Email
			}
			first, err := lookup(t.Context(), key)
			must(t, err)
			second, err := lookup(t.Context(), key)
			must(t, err)
			if first == nil || second == nil || first == second {
				t.Fatal("reads must return independent, non-nil account pointers")
			}
			assertAccount(t, *first, original)
			assertAccount(t, *second, original)

			first.Email, first.Password = "not-saved@example.invalid", "not saved"
			assertAccount(t, *second, original)
			third, err := lookup(t.Context(), key)
			must(t, err)
			if third == nil {
				t.Fatal("successful lookup returned nil")
			}
			assertAccount(t, *third, original)
			assertAccount(t, load(t, repo, original.ID), original)
		})
	}

	t.Run("duplicate creation is insert only", func(t *testing.T) {
		repo := open(t)
		original := create(t, repo, "MixedΣ@example.invalid")
		duplicate := newAccount("MIXEDς@EXAMPLE.INVALID")
		before := duplicate
		if err := repo.Create(t.Context(), &duplicate); !errors.Is(err, user.ErrEmailAlreadyExists) {
			t.Fatalf("duplicate error = %v", err)
		}
		assertAccount(t, duplicate, before)
		assertAccount(t, load(t, repo, original.ID), original)
	})

	for _, field := range []string{"no change", "email case", "email key", "password", "provider", "verified", "verification required", "role", "invited", "creation time"} {
		t.Run("update/"+field, func(t *testing.T) {
			repo := open(t)
			original := newAccount("Mixed@example.invalid")
			original.Role, original.Invited = "admin", true
			must(t, repo.Create(t.Context(), &original))
			other := create(t, repo, "other@example.invalid")
			changed := original
			increment := true
			switch field {
			case "no change":
				increment = false
			case "email case":
				changed.Email = strings.ToUpper(changed.Email)
				increment = false
			case "email key":
				changed.Email = "different@example.invalid"
			case "password":
				changed.Password = "new hash"
			case "provider":
				changed.RegistrationAuthType = "another provider"
			case "verified":
				changed.Verified = true
			case "verification required":
				changed.VerificationRequired = false
			case "role":
				changed.Role = "poster"
			case "invited":
				changed.Invited = false
			case "creation time":
				changed.CreatedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
				increment = false
			}
			want := changed
			want.CreatedAt = original.CreatedAt
			if increment {
				want.SessionVersion++
			}
			must(t, repo.Update(t.Context(), &changed))
			assertTimestamp(t, changed.UpdatedAt)
			want.UpdatedAt = changed.UpdatedAt
			if changed.SessionVersion != want.SessionVersion {
				t.Fatalf("caller version = %d, want %d", changed.SessionVersion, want.SessionVersion)
			}
			assertAccount(t, load(t, repo, original.ID), want)
			if field == "email key" {
				got, err := repo.GetByEmail(t.Context(), original.Email)
				if got != nil || !errors.Is(err, user.ErrUserNotFound) {
					t.Fatalf("old email still resolves: %v, %v", got, err)
				}
			}
			got, err := repo.GetByEmail(t.Context(), strings.ToUpper(want.Email))
			must(t, err)
			if got == nil {
				t.Fatal("updated email lookup returned nil")
			}
			assertAccount(t, *got, want)
			assertAccount(t, load(t, repo, other.ID), other)
		})
	}

	for _, failure := range []string{"duplicate email", "stale version", "missing account"} {
		t.Run("update rollback/"+failure, func(t *testing.T) {
			repo := open(t)
			original := create(t, repo, "original@example.invalid")
			other := create(t, repo, "other@example.invalid")
			changed := original
			changed.Email = "different@example.invalid"
			switch failure {
			case "duplicate email":
				changed.Email = strings.ToUpper(other.Email)
			case "stale version":
				changed.SessionVersion--
			case "missing account":
				changed.ID = "missing"
			}
			before := changed
			err := repo.Update(t.Context(), &changed)
			if (failure == "duplicate email" && !errors.Is(err, user.ErrEmailAlreadyExists)) ||
				(failure == "stale version" && !errors.Is(err, user.ErrUserChanged)) ||
				(failure == "missing account" && !errors.Is(err, user.ErrUserNotFound)) {
				t.Fatalf("update error = %v", err)
			}
			assertAccount(t, changed, before)
			assertAccount(t, load(t, repo, original.ID), original)
			assertAccount(t, load(t, repo, other.ID), other)
		})
	}

	for _, operation := range []string{"create", "update", "change password"} {
		t.Run("concurrent writes/"+operation, func(t *testing.T) {
			repo := open(t)
			if operation == "change password" {
				capability[user.PasswordRepository](t, repo)
			}
			first := newAccount("Mixed@example.invalid")
			if operation != "create" {
				must(t, repo.Create(t.Context(), &first))
			}
			second := first
			if operation == "create" {
				second.Email = strings.ToUpper(second.Email)
			}
			inputs := [2]user.User{first, second}
			errs := concurrent(func(i int) error {
				switch operation {
				case "create":
					return repo.Create(t.Context(), &inputs[i])
				case "update":
					inputs[i].Password = "new hash"
					return repo.Update(t.Context(), &inputs[i])
				default:
					return capability[user.PasswordRepository](t, repo).ChangePassword(t.Context(), &inputs[i], "new hash")
				}
			})
			winner := oneSuccess(t, errs)
			assertAccount(t, load(t, repo, inputs[winner].ID), inputs[winner])
			loser := 1 - winner
			wantLoser := [2]user.User{first, second}[loser]
			if operation == "update" {
				wantLoser.Password = "new hash"
				if !errors.Is(errs[loser], user.ErrUserChanged) {
					t.Fatalf("concurrent update error = %v", errs[loser])
				}
			}
			if operation == "create" && !errors.Is(errs[loser], user.ErrEmailAlreadyExists) {
				t.Fatalf("concurrent create error = %v", errs[loser])
			}
			assertAccount(t, inputs[loser], wantLoser)
		})
	}

	t.Run("concurrent independent accounts", func(t *testing.T) {
		repo := open(t)
		inputs := [2]user.User{newAccount("first@example.invalid"), newAccount("second@example.invalid")}
		errs := concurrent(func(i int) error { return repo.Create(t.Context(), &inputs[i]) })
		for i, err := range errs {
			must(t, err)
			assertAccount(t, load(t, repo, inputs[i].ID), inputs[i])
		}
		if inputs[0].ID == inputs[1].ID {
			t.Fatal("independent accounts received the same ID")
		}
	})

	passwordContract(t, open)
	emailIdentityContract(t, open)
	tokenContract(t, open)
	RunTokens(t, open, tokenPurposes(open(t))...)
	cancellationContract(t, open)
}

func emailIdentityContract(t *testing.T, open func(*testing.T) user.AccountRepository) {
	for _, pair := range [][2]string{
		{"É@bücher.invalid", "é@xn--bcher-kva.invalid"},
		{"用户@例え.invalid", "用户@xn--r8jz45g.invalid"},
		{"Person@bu\u0308cher.invalid", "person@bücher.invalid"},
	} {
		t.Run("internationalized email/"+pair[0], func(t *testing.T) {
			repo := open(t)
			original := create(t, repo, pair[0])
			found, err := repo.GetByEmail(t.Context(), pair[1])
			must(t, err)
			if found == nil {
				t.Fatal("equivalent email lookup returned nil")
			}
			assertAccount(t, *found, original)
			duplicate := newAccount(pair[1])
			before := duplicate
			if err := repo.Create(t.Context(), &duplicate); !errors.Is(err, user.ErrEmailAlreadyExists) {
				t.Fatalf("equivalent email accepted: %v", err)
			}
			assertAccount(t, duplicate, before)

			other := create(t, repo, "other@example.invalid")
			other.Email = pair[1]
			before = other
			if err := repo.Update(t.Context(), &other); !errors.Is(err, user.ErrEmailAlreadyExists) {
				t.Fatalf("update to equivalent email accepted: %v", err)
			}
			assertAccount(t, other, before)
			if stored := load(t, repo, other.ID); stored.Email != "other@example.invalid" {
				t.Fatal("failed update changed stored email")
			}

			changed := original
			changed.Email = pair[1]
			must(t, repo.Update(t.Context(), &changed))
			if changed.SessionVersion != original.SessionVersion {
				t.Fatal("equivalent spelling revoked account sessions")
			}
		})
	}

	t.Run("distinct internationalized domains", func(t *testing.T) {
		repo := open(t)
		for _, email := range []string{"person@faß.invalid", "person@fass.invalid", "person@σ.invalid", "person@ς.invalid"} {
			original := create(t, repo, email)
			found, err := repo.GetByEmail(t.Context(), email)
			must(t, err)
			if found == nil || found.ID != original.ID {
				t.Fatal("lookup confused distinct domains")
			}
		}
	})

	t.Run("concurrent equivalent domain registrations", func(t *testing.T) {
		repo := open(t)
		inputs := [2]user.User{newAccount("É@bücher.invalid"), newAccount("é@xn--bcher-kva.invalid")}
		errs := concurrent(func(i int) error { return repo.Create(t.Context(), &inputs[i]) })
		winner := oneSuccess(t, errs)
		if !errors.Is(errs[1-winner], user.ErrEmailAlreadyExists) {
			t.Fatalf("duplicate creation error = %v", errs[1-winner])
		}
		assertAccount(t, load(t, repo, inputs[winner].ID), inputs[winner])
	})
}

func passwordContract(t *testing.T, open func(*testing.T) user.AccountRepository) {
	for _, mismatch := range []string{"none", "password", "provider", "version", "missing account"} {
		t.Run("password change/"+mismatch, func(t *testing.T) {
			repo := open(t)
			capability[user.PasswordRepository](t, repo)
			original := create(t, repo, "password@example.invalid")
			token := optionalToken(t, repo, original.ID, user.ResetTokenPurpose)
			changed := original
			switch mismatch {
			case "password":
				changed.Password = "stale hash"
			case "provider":
				changed.RegistrationAuthType = "different provider"
			case "version":
				changed.SessionVersion--
			case "missing account":
				changed.ID = "missing"
			}
			before, want := changed, original
			err := capability[user.PasswordRepository](t, repo).ChangePassword(t.Context(), &changed, "new hash")
			if mismatch == "none" {
				must(t, err)
				assertTimestamp(t, changed.UpdatedAt)
				want.Password, want.UpdatedAt = "new hash", changed.UpdatedAt
				want.SessionVersion++
				assertAccount(t, changed, want)
			} else {
				if err == nil {
					t.Fatal("password change accepted a mismatched account")
				}
				assertAccount(t, changed, before)
			}
			assertAccount(t, load(t, repo, original.ID), want)
			assertToken(t, repo, token)
		})
	}
}

func newAccount(email string) user.User {
	return user.User{Email: email, Password: "stored password hash", RegistrationAuthType: "email", VerificationRequired: true}
}

func create(t *testing.T, repo user.AccountRepository, email string) user.User {
	t.Helper()
	u := newAccount(email)
	must(t, repo.Create(t.Context(), &u))
	return u
}

func load(t *testing.T, repo user.AccountRepository, id string) user.User {
	t.Helper()
	u, err := repo.GetByID(t.Context(), id)
	must(t, err)
	if u == nil {
		t.Fatal("successful lookup returned nil")
	}
	return *u
}

func assertAccount(t *testing.T, got, want user.User) {
	t.Helper()
	// Storage need not preserve a time's location or monotonic clock reading.
	got.CreatedAt, want.CreatedAt = got.CreatedAt.Round(0).UTC(), want.CreatedAt.Round(0).UTC()
	got.UpdatedAt, want.UpdatedAt = got.UpdatedAt.Round(0).UTC(), want.UpdatedAt.Round(0).UTC()
	if got != want {
		t.Fatalf("account = %+v, want %+v", got, want)
	}
}

func assertTimestamp(t *testing.T, got time.Time) {
	t.Helper()
	if got.IsZero() {
		t.Fatal("operation did not supply a timestamp")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Collect both results before asserting, so cleanup cannot race a losing writer.
func concurrent(operation func(int) error) [2]error {
	start := make(chan struct{})
	results := [2]chan error{make(chan error, 1), make(chan error, 1)}
	for i := range results {
		go func() {
			<-start
			results[i] <- operation(i)
		}()
	}
	close(start)
	return [2]error{<-results[0], <-results[1]}
}

func oneSuccess(t *testing.T, errs [2]error) int {
	t.Helper()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("want one committed operation, got %v", errs)
	}
	if errs[0] == nil {
		return 0
	}
	return 1
}

// capability skips only the current capability-specific check.
func capability[T any](t *testing.T, repo user.AccountRepository) T {
	t.Helper()
	value, ok := repo.(T)
	if !ok {
		t.Skipf("account storage does not implement %T", (*T)(nil))
	}
	return value
}
