package auth

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/server"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

// VerificationConfigValidator checks a provider's verification mechanism without I/O.
// Providers must implement it when registration requires verification. Validation
// runs after Init and must not send instructions or contact the delivery service.
type VerificationConfigValidator interface {
	ValidateVerification() error
}

// VerificationEmailSender is an optional capability of an authentication provider.
// SendVerificationEmail sends instructions to the account's stored email address.
// origin supplies the scheme and host from application settings and connection
// metadata, not request headers. Callers resolve the application's public origin.
type VerificationEmailSender interface {
	SendVerificationEmail(context.Context, *user.User, url.URL) error
}

// AuthService identifies and configures an authentication provider. Providers
// implement the HTTP capabilities they support separately. Providers do not own
// service resources. The auth module does not call Close or Shutdown on them.
// Configuration selects providers. Any Init failure stops application startup.
type AuthService interface {
	// Init validates settings and prepares templates using supplied services.
	// It must not open connections, query storage, send mail, start background work,
	// or initialize or close supplied services. Initialize resource-owning
	// dependencies in application setup.
	// Template preparation is synchronous. Init has no cancellation context.
	// On failure, discard the provider instance. Supplied services remain usable.
	Init(*server.ApplicationServer) error
	// AuthType returns the provider's route and configuration identifier.
	AuthType() string
}

// ProviderRoutes optionally binds provider-specific routes after initialization.
// Use mutations for state-changing routes to apply the authentication rate limit.
// Registration errors stop startup before accepting traffic.
type ProviderRoutes interface {
	Routes(routes, mutations *routing.Routes) error
}

// AccountAction links to a provider-owned account management page.
// URL must be a local absolute path. Labels are escaped by the account template.
type AccountAction struct {
	Label string
	URL   string
	// Inline loads a form inside Account with HTMX. The handler must return
	// its form fragment for targets prefixed with "account-action-", and
	// an ordinary page without JavaScript.
	Inline bool
}

// AccountMethod describes one enabled sign-in method without exposing credentials.
type AccountMethod struct {
	Name        string
	Description string
	Connected   bool
	Actions     []AccountAction
}

// AccountProvider reports connection status and usable account controls.
// Reads must honor context cancellation and must not change the account.
// Action handlers must enforce their own authorization.
type AccountProvider interface {
	AccountMethod(context.Context, *user.User) (AccountMethod, error)
}

// ExternalIdentityProvider identifies the local link shared account controls can
// remove. The provider must also implement AccountProvider.
type ExternalIdentityProvider interface {
	IdentityIssuer() string
}

// PasswordLoginProvider confirms that the current account password is accepted by
// an enabled login provider. The manager uses it before disconnecting another method.
// Confirmation must not change the account or establish a session.
type PasswordLoginProvider interface {
	LoginHandler
	LoginAvailability
	CheckPassword(*user.User, string) bool
}

// LoginHandler supplies a provider control and handles authentication.
// Providers do not own login pages. The manager composes them at /login.
type LoginHandler interface {
	AuthType() string
	// GetLoginButton returns reviewed provider markup, never unescaped input.
	GetLoginButton() template.HTML
	// Login returns an account or a validated form for the shared page. A zero
	// result means the provider wrote a response, such as an OAuth redirect.
	Login(http.ResponseWriter, *http.Request) LoginResult
}

// LoginResult contains either an authenticated account or escaped form markup.
// Providers must not include passwords in Form or write a response with either result.
type LoginResult struct {
	Account *user.User
	Form    template.HTML
}

// LoginFormHandler offers an inline credential form instead of a button.
// LoginForm renders only provider controls, without a page layout or HTTP response.
// Its alternative control must link to /login?provider=<AuthType>.
type LoginFormHandler interface {
	LoginForm(*http.Request) (template.HTML, error)
}

// LoginAvailability reports whether an account has credentials for this provider.
// It controls presentation only. Providers without this capability stay visible.
type LoginAvailability interface {
	LoginAvailable(context.Context, *user.User) (bool, error)
}

// LoginCallbackHandler completes an external login. A successful callback returns
// an account without writing a response. A rejected callback writes its response.
// The provider must validate browser-bound state before accepting credentials.
type LoginCallbackHandler interface {
	Callback(http.ResponseWriter, *http.Request) *user.User
}

// RegistrationHandler supplies account registration. Providers without this
// capability are omitted from registration choices, even when registration is enabled.
type RegistrationHandler interface {
	AuthType() string
	// GetRegisterButton returns trusted HTML linking to registration.
	GetRegisterButton() template.HTML
	// Register returns a form for validation failures. A zero result means the
	// provider wrote a response, including redirects and post-creation failures.
	Register(http.ResponseWriter, *http.Request) RegistrationResult
}

// RegistrationResult contains escaped controls with errors and non-secret input.
// Return Form only before account creation, without writing an HTTP response.
type RegistrationResult struct {
	Form template.HTML
}

// RegistrationFormHandler offers an inline form on the shared registration page.
// Its alternative control must link to /register?provider=<AuthType>.
type RegistrationFormHandler interface {
	RegistrationForm(*http.Request) (template.HTML, error)
}

// ResetHandler supplies the request and redemption steps for credential recovery.
// The manager validates its reset token before delegating redemption.
type ResetHandler interface {
	// GetResetRequest renders the recovery-request form.
	GetResetRequest(http.ResponseWriter, *http.Request)
	// ResetRequest must give valid submissions the same HTTP acknowledgment for
	// known, unknown, and ineligible accounts, including storage or delivery failures.
	ResetRequest(w http.ResponseWriter, r *http.Request, tokenExpiration time.Duration)
	// GetReset renders the reset form after AuthManager validates token.
	GetReset(w http.ResponseWriter, r *http.Request, token string)
	// Reset must revalidate and consume the exact token atomically with the credential
	// change. AuthManager's earlier validation does not prevent concurrent reuse.
	// After commit, clear the request's cached identity before writing the success response.
	Reset(w http.ResponseWriter, r *http.Request, u *user.User, token string, requireNewCredentials bool)
}

// ChangeHandler supplies credential changes for an authenticated account.
type ChangeHandler interface {
	// GetChange renders the credential-change form for the authenticated account.
	GetChange(w http.ResponseWriter, r *http.Request)
	// Change checks existing credentials, applies their replacement, and writes the response.
	Change(w http.ResponseWriter, r *http.Request, u *user.User)
}
