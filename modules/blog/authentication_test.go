package blog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	contentservice "github.com/trentnix/hyperserver/pkg/services/content"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

// admissionInterleave assigns the initial role after the admission check reads
// the account, reproducing a concurrent request rendering site navigation.
type admissionInterleave struct {
	user.AccountRepository
	initialize func() error
}

func (r admissionInterleave) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	account, err := r.AccountRepository.GetByEmail(ctx, email)
	if err == nil {
		err = r.initialize()
	}
	return account, err
}

func TestAccountAdmissionDuringInitialRoleAssignment(t *testing.T) {
	for _, multiUser := range []bool{false, true} {
		for _, hx := range []bool{false, true} {
			name := "single-user"
			if multiUser {
				name = "multi-user"
			}
			if hx {
				name += "/htmx"
			} else {
				name += "/full-page"
			}
			t.Run(name, func(t *testing.T) {
				h := newHarness(t)
				h.blog.access.multiUser = multiUser
				u := &user.User{Email: h.blog.access.setup.email, Verified: true, RegistrationAuthType: "google"}
				if err := h.app.Accounts.(user.ExternalIdentityRepository).CreateExternalAccount(t.Context(), u, user.ExternalIdentity{Issuer: "https://accounts.google.com", Subject: "owner"}); err != nil {
					t.Fatal(err)
				}
				signInAccount(t, h, u)
				interleaved := false
				h.blog.access.accounts = admissionInterleave{
					AccountRepository: h.app.Accounts,
					initialize: func() error {
						interleaved = true
						return h.blog.access.administration.InitializeRole(t.Context(), u.Email, string(roleAdmin))
					},
				}
				requireStatus(t, h.request("GET", "/auth/account", nil, hx), http.StatusOK)
				if !interleaved {
					t.Fatal("admission did not read the account before role assignment")
				}
			})
		}
	}
}

type admissionSnapshot struct {
	user.AdministrationRepository
	users []user.User
	err   error
}

func (s admissionSnapshot) ListUsers(context.Context) ([]user.User, error) {
	return s.users, s.err
}

func TestInitialAccountAdmissionSnapshot(t *testing.T) {
	storageErr := errors.New("storage unavailable")
	for _, tc := range []struct {
		name    string
		account *user.User
		err     error
		allowed bool
	}{
		{name: "empty site", allowed: true},
		{name: "assigned administrator", account: &user.User{Role: "admin", RegistrationAuthType: "google"}, allowed: true},
		{name: "disabled invitation", account: &user.User{Role: "admin", Invited: true}},
		{name: "unknown role", account: &user.User{Role: "unknown", RegistrationAuthType: "google"}},
		{name: "different administrator", account: &user.User{Email: "other@example.test", Role: "admin", RegistrationAuthType: "google"}},
		{name: "storage failure", err: storageErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.blog.access.multiUser = false
			snapshot := admissionSnapshot{err: tc.err}
			if tc.account != nil {
				account := *tc.account
				if account.Email == "" {
					account.Email = h.blog.access.setup.email
				}
				snapshot.users = []user.User{account}
			}
			h.blog.access.administration = snapshot
			allowed, err := h.blog.access.AllowAccount(t.Context(), h.blog.access.setup.email)
			if allowed != tc.allowed || !errors.Is(err, tc.err) {
				t.Fatalf("admission = %t, %v; want %t, %v", allowed, err, tc.allowed, tc.err)
			}
		})
	}
}

// TestReturningUserNavigation keeps account controls out of a new visitor's menu.
func TestReturningUserNavigation(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	h.login(t)
	requireStatus(t, h.request(http.MethodPost, "/post", url.Values{
		"slug": {"welcome"}, "title": {"Welcome"}, "content": {"Hello"},
	}, false), http.StatusSeeOther)
	h.publish(t, "welcome")

	const link = `href="/login">Sign in</a>`
	if body := h.request(http.MethodGet, "/post/s/welcome", nil, false).Body.String(); strings.Contains(body, link) || !strings.Contains(body, `class="header-sign-in" href="/auth/account"`) {
		t.Fatal("signed-in navigation must show Account instead of login")
	}
	requireStatus(t, h.request(http.MethodPost, "/auth/logout", nil, false), http.StatusSeeOther)
	if h.cookies[returningUserCookie] == nil {
		t.Fatal("logout removed the returning-user cookie")
	}

	for _, value := range []string{"1", "", "invalid"} {
		h.cookies = make(map[string]*http.Cookie)
		if value != "" {
			h.cookies[returningUserCookie] = &http.Cookie{Name: returningUserCookie, Value: value}
		}
		for _, path := range []string{"/", "/about", "/post/s/welcome", loginURL} {
			w := h.request(http.MethodGet, path, nil, false)
			requireStatus(t, w, http.StatusOK)
			if got := strings.Contains(w.Body.String(), link); got != (value == "1" && path != loginURL) {
				t.Errorf("cookie=%q path=%s: login link visible=%v", value, path, got)
			}
			if value == "1" && path != loginURL {
				body := w.Body.String()
				start := strings.Index(body, `<header class="site-header"`)
				if start < 0 {
					t.Fatal("missing site header")
				}
				end := strings.Index(body[start:], "</header>")
				if end < 0 || strings.Count(body, link) != 3 || strings.Count(body[start:start+end], link) != 2 {
					t.Fatal("responsive sign-in links must appear in the header and footer")
				}
			}
			if path == loginURL && !strings.Contains(w.Body.String(), `name="password"`) {
				t.Error("direct login form is unavailable")
			}
			for _, cookie := range w.Result().Cookies() {
				if cookie.Name == returningUserCookie {
					t.Error("anonymous reading must not issue a returning-user cookie")
				}
			}
		}
		// Even a forged presentation cookie cannot authorize publishing.
		requireStatus(t, h.request(http.MethodGet, "/post/create", nil, false), http.StatusForbidden)
	}
}

// TestAuthFormNavigation keeps login below registration, including validation responses.
func TestAuthFormNavigation(t *testing.T) {
	h := newHarness(t)
	const link = `href="/login">Sign in</a>`
	for _, returning := range []bool{false, true} {
		if returning {
			h.cookies[returningUserCookie] = &http.Cookie{Name: returningUserCookie, Value: "1"}
		}
		for _, hx := range []bool{false, true} {
			login := h.request("GET", loginURL, nil, hx)
			requireStatus(t, login, http.StatusOK)
			if strings.Contains(login.Body.String(), link) {
				t.Fatal("login page links to itself")
			}
			for _, method := range []string{"GET", "POST"} {
				response := h.request(method, "/register", url.Values{"provider": {"email"}, "email": {"trentnix@gmail.com"}}, hx)
				requireStatus(t, response, http.StatusOK)
				body := response.Body.String()
				if method == "POST" && !strings.Contains(body, "This field is required.") {
					t.Fatal("expected registration validation errors")
				}
				start := strings.Index(body, `id="register-form"`)
				if start < 0 {
					t.Fatal("registration form missing")
				}
				end := strings.Index(body[start:], "</form>")
				if end < 0 {
					t.Fatal("registration form not closed")
				}
				footerEnd := strings.Index(body[start+end:], "</div>")
				linkAt := strings.Index(body, link)
				if strings.Count(body, link) != 1 || linkAt <= start+end || linkAt >= start+end+footerEnd {
					t.Fatal("login link must appear exactly once, below the form inside the registration wrapper")
				}
			}
		}
	}
}

// TestReturningUserCookie checks ordinary and HTMX logins over HTTP and HTTPS.
func TestReturningUserCookie(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	for _, scheme := range []string{"http", "https"} {
		for _, hx := range []bool{false, true} {
			for _, accepted := range []bool{false, true} {
				values := credentials("trentnix@gmail.com")
				if !accepted {
					values.Set("password", "Wrong-Password-123!")
				}
				r := httptest.NewRequest(http.MethodPost, scheme+"://blog.example/login", strings.NewReader(values.Encode()))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if hx {
					r.Header.Set("HX-Request", "true")
				}
				w := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(w, r)
				var remembered *http.Cookie
				for _, cookie := range w.Result().Cookies() {
					if cookie.Name == returningUserCookie {
						remembered = cookie
					}
				}
				if (remembered != nil) != accepted {
					t.Fatalf("scheme=%s HTMX=%v accepted=%v: cookie=%v", scheme, hx, accepted, remembered)
				}
				if remembered != nil && (remembered.Value != "1" || remembered.Path != "/" || remembered.MaxAge != 365*24*60*60 || !remembered.HttpOnly || remembered.Secure != (scheme == "https") || remembered.SameSite != http.SameSiteLaxMode) {
					t.Errorf("unexpected returning-user cookie: %v", remembered)
				}
			}
		}
	}
}

func TestAuthenticationPagesAndAdmission(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/", "/about", "/projects", "/posts", "/login", "/register", "/auth/reset/request/email"} {
		w := h.request("GET", path, nil, false)
		requireStatus(t, w, http.StatusOK)
		if !strings.Contains(w.Body.String(), "/assets/css/blog.css") || !strings.Contains(w.Body.String(), "profile-name") {
			t.Errorf("%s lacks blog layout", path)
		}
	}
	requireStatus(t, h.request("GET", "/missing", nil, false), http.StatusNotFound)
	requireStatus(t, h.request("GET", "/setup", nil, false), http.StatusNotFound)
	if !strings.Contains(h.request("GET", "/", nil, false).Body.String(), `href="/register">Register</a>`) {
		t.Fatal("registration link is missing")
	}
	requireStatus(t, h.request("GET", "/post/create", nil, false), http.StatusForbidden)
	for _, hx := range []bool{false, true} {
		for _, path := range []string{"/register", "/login"} {
			w := h.request("POST", path+"?email=trentnix@gmail.com", credentials("stranger@example.test"), hx)
			requireStatus(t, w, http.StatusForbidden)
			if strings.Contains(w.Body.String(), "<html") == hx {
				t.Fatal("incorrect full-page/fragment response")
			}
		}
	}
	if _, err := h.app.Accounts.GetByEmail(t.Context(), "stranger@example.test"); !errors.Is(err, user.ErrUserNotFound) {
		t.Fatalf("disallowed account exists: %v", err)
	}
	if len(h.mail.messages) != 0 {
		t.Fatal("rejected registration sent mail")
	}
	h.register(t)
	h.login(t)
	requireStatus(t, h.request("GET", "/post/create", nil, false), http.StatusForbidden)
	w := h.request("GET", "/auth/request/verify", nil, false)
	requireStatus(t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), "verification-panel") {
		t.Fatal("verification page lacks themed panel")
	}
	h.verify(t)
	requireStatus(t, h.request("GET", "/post/create", nil, false), http.StatusOK)
}

func TestRegistrationCanBeDisabledWithoutAdministrator(t *testing.T) {
	h := newHarness(t)
	cfg := *h.app.Config
	cfg.Auth.RegistrationEnabled = false
	if err := h.app.ShutdownContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	h = startHarness(t, cfg)
	w := h.request("GET", "/", nil, false)
	requireStatus(t, w, http.StatusOK)
	if strings.Contains(w.Body.String(), `href="/register"`) {
		t.Fatal("disabled registration is still linked")
	}
	requireStatus(t, h.request("GET", "/setup", nil, false), http.StatusNotFound)
	if _, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com"); !errors.Is(err, user.ErrUserNotFound) {
		t.Fatalf("unexpected administrator account: %v", err)
	}
}

// TestRegistrationLinkDisappears checks persisted account state before verification
// and after an application restart, without changing registration configuration.
func TestRegistrationLinkDisappears(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	check := func() {
		t.Helper()
		for _, path := range []string{"/", "/login"} {
			w := h.request(http.MethodGet, path, nil, false)
			requireStatus(t, w, http.StatusOK)
			if strings.Contains(w.Body.String(), `href="/register"`) {
				t.Errorf("%s still links registration after the administrator registered", path)
			}
		}
	}
	check()
	cfg := *h.app.Config
	if err := h.app.ShutdownContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	h = startHarness(t, cfg)
	check()
}

// unavailableAccounts simulates a lookup failure without changing account storage.
type unavailableAccounts struct{ user.AccountRepository }

// GetByEmail reports an unavailable store, not an absent administrator.
func (unavailableAccounts) GetByEmail(context.Context, string) (*user.User, error) {
	return nil, errors.New("account storage unavailable")
}

// TestRegistrationLinkHiddenOnLookupFailure keeps storage errors from advertising signup.
func TestRegistrationLinkHiddenOnLookupFailure(t *testing.T) {
	cm := contentservice.NewContentManager()
	site := &Site{access: Access{emailKey: user.EmailKey("trentnix@gmail.com")}}
	if err := site.configureRendering(cm, unavailableAccounts{}, true); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if cm.BuildLayoutData(r).(navigation).Registration {
		t.Fatal("registration link shown when account lookup failed")
	}
}

func TestMailFailurePreservesVerificationRequirement(t *testing.T) {
	h := newHarness(t)
	h.mail.err = errors.New("mail unavailable")
	w := h.request("POST", "/register", credentials("trentnix@gmail.com"), false)
	if !strings.Contains(w.Body.String(), "verification-panel") || !strings.Contains(w.Body.String(), "could not send") {
		t.Fatal("missing styled delivery failure")
	}
	u, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
	if err != nil || u.Verified {
		t.Fatalf("registration failure bypassed verification: %v", err)
	}
	h.login(t)
	requireStatus(t, h.request("GET", "/post/create", nil, false), http.StatusForbidden)
	h.mail.err = nil
	requireStatus(t, h.request("POST", "/auth/request/verify", nil, false), http.StatusOK)
	if len(h.mail.messages) != 1 {
		t.Fatal("verification resend did not deliver instructions")
	}
	h.verify(t)
	requireStatus(t, h.request("GET", "/", nil, false), http.StatusOK)
}
