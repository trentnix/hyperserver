package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/config"
)

func TestConfigTemplate(t *testing.T) {
	data, err := os.ReadFile("config-template.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("config.yaml", data, 0600); err != nil {
		t.Fatal(err)
	}

	// Check the template without local environment overrides.
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "HYPERSERVER_") {
			t.Setenv(key, value)
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.ListenHost != "127.0.0.1" || cfg.HTTP.Port != 8080 {
		t.Errorf("listen address = %s:%d, want 127.0.0.1:8080", cfg.HTTP.ListenHost, cfg.HTTP.Port)
	}
}

func TestGreeting(t *testing.T) {
	app, err := newApplication(t.Context(), config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})

	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, header := range headers {
			req.Header.Set(header, "true")
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s %v: %d %s", path, headers, w.Code, w.Body)
		}
		return w
	}

	const path = "/?name=Reader"
	const greeting = `<p id="greeting">Hello, Reader.</p>`
	page := get(path).Body.String()
	for _, want := range []string{
		"<!doctype html>", `action="/"`, `method="get"`, `name="name"`, `value="Reader"`,
		`hx-get="/"`, `hx-target="#greeting"`, `hx-swap="outerHTML"`, greeting,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	for _, script := range []string{"/static/htmx.min.js", "/static/htmx-errors.js"} {
		if !strings.Contains(page, `src="`+script+`"`) {
			t.Errorf("page missing script %s", script)
		}
		w := get(script)
		if w.Body.Len() == 0 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
			t.Errorf("expected JavaScript at %s", script)
		}
	}
	if fragment := get(path, "HX-Request").Body.String(); strings.TrimSpace(fragment) != greeting {
		t.Errorf("expected only the greeting, got %q", fragment)
	}
	if restored := get(path, "HX-Request", "HX-History-Restore-Request").Body.String(); restored != page {
		t.Error("history restore did not return the original page")
	}
}
