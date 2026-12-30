package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog"
	"github.com/trentnix/hyperserver/pkg/database/sqlite"
	"github.com/trentnix/hyperserver/pkg/services/messaging"
)

type healthMail struct{}

func (healthMail) Send(context.Context, messaging.MailMessage) error { return nil }
func (healthMail) CheckHealth(context.Context) error                 { return errors.New("private SMTP failure") }

func TestCommandHealthDuringSetupAndShutdown(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		registration, email, google bool
		wantReady                   int
	}{
		{"registration closed", false, true, false, http.StatusNoContent},
		{"email", true, true, false, http.StatusServiceUnavailable},
		{"Google only", true, false, true, http.StatusNoContent},
		{"email and Google", true, true, true, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := blogConfig(t)
			cfg.Auth.RegistrationEnabled = tc.registration
			if !tc.email {
				cfg.Auth.Services["email"]["enabled"] = "false"
			}
			if tc.google {
				cfg.Auth.Services["google"] = map[string]string{"enabled": "true", "clientID": "test-client", "clientSecret": "test-secret"}
			}
			site := &blog.Site{}
			app, err := newApplication(t.Context(), cfg, site)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { app.Shutdown() })
			app.Mail, err = messaging.NewMailClientWithSender("test@example.invalid", healthMail{})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s, err := newHTTPServer(ctx, app, site)
			if err != nil {
				t.Fatal(err)
			}
			check := func(path string, status int) {
				t.Helper()
				r := httptest.NewRequest(http.MethodGet, path, nil)
				w := httptest.NewRecorder()
				s.Handler.ServeHTTP(w, r)
				if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("%s: %d %v", path, w.Code, w.Header())
				}
				if strings.Contains(w.Body.String(), "private SMTP failure") {
					t.Fatal("probe exposed private error")
				}
			}
			check("/health/live", http.StatusNoContent)
			check("/health/ready", tc.wantReady)
			cancel()
			check("/health/ready", http.StatusServiceUnavailable)
			check("/health/live", http.StatusNoContent)
		})
	}
}

func TestCommandReadinessWhenOnlyBlogContentFails(t *testing.T) {
	cfg := blogConfig(t)
	cfg.Auth.RegistrationEnabled = false
	// WAL permits readers during an exclusive transaction. Use rollback
	// journaling to also exercise the failure path when reads are blocked.
	path := "modules/blog/config.yaml"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(data), "_journal=WAL", "_journal=DELETE")), 0600); err != nil {
		t.Fatal(err)
	}
	site := &blog.Site{}
	app, err := newApplication(t.Context(), cfg, site)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Shutdown() })
	s, err := newHTTPServer(t.Context(), app, site)
	if err != nil {
		t.Fatal(err)
	}
	status := func(path string) int {
		w := httptest.NewRecorder()
		s.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}
	if got := status("/health/ready"); got != http.StatusNoContent {
		t.Fatalf("readiness before content failure = %d", got)
	}
	db, err := sqlite.OpenExisting(filepath.Join(cfg.App.WorkingDirectory, "blog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if _, err := conn.ExecContext(t.Context(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if got, elapsed := status("/health/ready"), time.Since(started); got != http.StatusServiceUnavailable || elapsed >= 2*time.Second {
		t.Fatalf("readiness under a content lock = %d after %s", got, elapsed)
	}
	if _, err := conn.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if got := status("/health/ready"); got != http.StatusNoContent {
		t.Fatalf("readiness after releasing the content lock = %d", got)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "DROP VIEW blog_post_current"); err != nil {
		t.Fatal(err)
	}
	if got := status("/health/ready"); got != http.StatusServiceUnavailable {
		t.Fatalf("readiness with inaccessible posts = %d", got)
	}
	if got := status("/health/live"); got != http.StatusNoContent {
		t.Fatalf("liveness with inaccessible posts = %d", got)
	}
}
