package blog

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/trentnix/hyperserver/auth/modules/email"
	_ "github.com/trentnix/hyperserver/auth/modules/google"
	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/pkg/application"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/services/configured"
	"github.com/trentnix/hyperserver/pkg/services/messaging"
)

type mailbox struct {
	mu       sync.Mutex
	messages []messaging.MailMessage
	err      error
}

func (m *mailbox) Send(ctx context.Context, message messaging.MailMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.messages = append(m.messages, message)
	return nil
}

type harness struct {
	app        *application.Application
	blog       *module
	mail       *mailbox
	cookies    map[string]*http.Cookie
	projectsID string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithRecentPostCount(t, 10)
}

func registeredHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	return h
}

func newHarnessWithRecentPostCount(t *testing.T, count int) *harness {
	t.Helper()
	h := startHarness(t, harnessConfig(t, count))
	// Most tests exercise an established site. Setup tests start with harnessConfig directly.
	if err := h.blog.access.setup.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.blog.persistProfile(t.Context(), Profile{Name: "Trent Nix", Bio: "Trent is a technologist interested in building and delivering better software."}); err != nil {
		t.Fatal(err)
	}
	if _, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "about", Title: "About Me", DisplayOrder: new(0), Published: true}); err != nil {
		t.Fatal(err)
	}
	projects, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Slug: "projects", Title: "Projects", Published: true, ChildrenDisplay: "blocks", DisplayOrder: new(1)})
	if err != nil {
		t.Fatal(err)
	}
	h.projectsID = projects.ID
	return h
}

// harnessConfig creates isolated configuration without registering an administrator.
func harnessConfig(t testing.TB, count int) config.Config {
	t.Helper()
	directory := t.TempDir()
	moduleDirectory := filepath.Join(directory, "modules", "blog")
	if err := os.MkdirAll(moduleDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	settings := fmt.Sprintf("adminEmail: trentnix@gmail.com\nmultiUser: true\nrecentPostCount: %d\nuploadsDirectory: uploads\nstorage:\n  provider: sqlite\n  connection: posts.db?_journal=WAL\n", count)
	if err := os.WriteFile(filepath.Join(moduleDirectory, "config.yaml"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{}
	cfg.App.Name, cfg.App.WorkingDirectory, cfg.App.RenderNotifications = "Trent Nix", directory, true
	cfg.HTTP.ListenHost, cfg.HTTP.Port, cfg.HTTP.PublicOrigin = "127.0.0.1", 8086, "https://blog.example"
	cfg.HTTP.Session.JwtKey = strings.Repeat("s", 40)
	cfg.HTTP.Session.TokenAge, cfg.HTTP.Session.CookieAge = time.Hour, time.Hour
	cfg.HTTP.Session.Stores = map[string]map[string]string{"sqliteStore": {"enabled": "true", "connection": "accounts.db?_journal=WAL", "sessionTable": "sessions"}}
	cfg.HTTP.Session.Types = map[string]string{"default": "sqliteStore"}
	cfg.Auth.Enabled, cfg.Auth.RegistrationEnabled, cfg.Auth.RegisterRequiresVerification = true, true, true
	cfg.Auth.VerificationTokenExpiration, cfg.Auth.ResetTokenExpiration = time.Hour, time.Hour
	cfg.Auth.AccountStorage = config.AccountStorageConfig{Provider: "sqlite", Options: map[string]string{"connection": "accounts.db?_journal=WAL"}}
	cfg.Auth.Services = map[string]map[string]string{"email": {"enabled": "true"}}
	return cfg
}

func startHarness(t testing.TB, cfg config.Config, extraModules ...handlers.Descriptor) *harness {
	t.Helper()
	h := &harness{mail: &mailbox{}, cookies: make(map[string]*http.Cookie)}
	mail, err := messaging.NewMailClientWithSender("blog@example.test", h.mail)
	if err != nil {
		t.Fatal(err)
	}
	site := &Site{}
	h.app, err = application.New(t.Context(), cfg, application.Options{
		AccountProviders:      configured.AccountProviders(cfg),
		SessionProviders:      configured.SessionProviders(cfg),
		Services:              application.Services{Mail: mail},
		ContentSecurityPolicy: ContentSecurityPolicy,
		Modules: func(_ context.Context, app *application.Application) ([]handlers.Descriptor, error) {
			blog, err := site.Configure(app)
			if err != nil {
				return nil, err
			}
			newBlog := blog.New
			blog.New = func() handlers.Handler {
				h.blog = newBlog().(*module)
				return h.blog
			}
			return append([]handlers.Descriptor{blog, application.AuthModule()}, extraModules...), nil
		},
		AuthPolicy: site.AuthenticationPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.app.ShutdownContext(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return h
}

// submitEditor submits a newly opened editor's version. Tests for stale or missing
// versions use request directly so they cannot silently acquire a fresh token.
func (h *harness) submitEditor(t *testing.T, path string, values url.Values, hx bool) *httptest.ResponseRecorder {
	t.Helper()
	if prefix, id, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/"); ok {
		values.Set("version", h.formVersion(t, "/"+prefix+"/update/"+id, false))
	}
	return h.request("POST", path, values, hx)
}

func (h *harness) formVersion(t *testing.T, path string, hx bool) string {
	t.Helper()
	response := h.request("GET", path, nil, hx)
	requireStatus(t, response, http.StatusOK)
	match := regexp.MustCompile(`name="version" value="([0-9]+)"`).FindStringSubmatch(response.Body.String())
	if len(match) != 2 {
		t.Fatalf("%s has no version token", path)
	}
	return match[1]
}

func (h *harness) request(method, path string, values url.Values, hx bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://blog.example"+path, strings.NewReader(values.Encode()))
	if values != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if hx {
		r.Header.Set("HX-Request", "true")
		r.Header.Set(editorVersionHeader, h.blog.site.editorVersion)
	}
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(h.cookies, cookie.Name)
		} else {
			h.cookies[cookie.Name] = cookie
		}
	}
	return w
}

func credentials(email string) url.Values {
	return url.Values{"provider": {"email"}, "email": {email}, "password": {"Sample-Password-123!"}, "passwordMatch": {"Sample-Password-123!"}}
}

func requireStatus(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body.String())
	}
}

func (h *harness) register(t *testing.T) {
	t.Helper()
	requireStatus(t, h.request("POST", "/register", credentials("TrentNix@gmail.com"), false), http.StatusSeeOther)
	if len(h.mail.messages) != 1 || h.mail.messages[0].To != "TrentNix@gmail.com" {
		t.Fatal("registration must send one message to the configured account")
	}
}

func (h *harness) verify(t *testing.T) {
	t.Helper()
	link := regexp.MustCompile(`https://blog.example/auth/verify\?[^"< ]+`).FindString(h.mail.messages[0].Body)
	u, err := url.Parse(html.UnescapeString(link))
	if err != nil || u.Query().Get("token") == "" {
		t.Fatalf("missing verification link: %v", err)
	}
	requireStatus(t, h.request("POST", "/auth/verify", url.Values{"token": {u.Query().Get("token")}}, false), http.StatusSeeOther)
}

func (h *harness) login(t *testing.T) {
	t.Helper()
	requireStatus(t, h.request("POST", "/login", credentials("trentnix@gmail.com"), false), http.StatusSeeOther)
}
