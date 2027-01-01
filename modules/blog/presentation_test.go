package blog

import (
	"context"
	"errors"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/pkg/components/content"
	"github.com/trentnix/hyperserver/pkg/components/messages"
	"github.com/trentnix/hyperserver/pkg/services/session"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

func TestComponentCatalogMetadata(t *testing.T) {
	kinds, fields := make(map[string]bool), make(map[string]bool)
	for _, definition := range components.Default().Definitions() {
		if definition.Kind == "" || kinds[definition.Kind] || definition.Field == "" || fields[definition.Field] || definition.Field == "componentOrder" {
			t.Fatal("component kinds and fields must be unique", definition)
		}
		kinds[definition.Kind], fields[definition.Field] = true, true
		if definition.Payload == "" || definition.Payload == "type" || definition.Template == "" || definition.Icon == "" || definition.Script == "" || definition.EmptyMessage == "" || definition.Parse == nil || definition.Renderer == nil {
			t.Fatal("incomplete component definition", definition)
		}
		if definition.AliasFor != "" {
			canonical, ok := components.Default().Find(definition.AliasFor)
			if !ok || canonical.Kind == definition.Kind || canonical.AliasFor != "" {
				t.Fatal("component aliases must name a canonical definition", definition)
			}
		}
		for _, path := range []string{definition.TemplateFile, "static/js/" + definition.Script} {
			if _, err := fs.Stat(blogModuleFS, path); err != nil {
				t.Fatal(definition.Kind, err)
			}
		}
	}
}

// TestHomeNavigation keeps Home first in each menu, including HTMX updates,
// without adding another Home link inside nested page lists.
func TestHomeNavigation(t *testing.T) {
	const home = `<li><a href="/">Home</a></li>`
	homeBeforePage := regexp.MustCompile(regexp.QuoteMeta(home) + `\s*<li>\s*<a href="/page/parent"`)
	templates, err := template.ParseFS(blogModuleFS, "templates/profile.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, pages := range [][]pageLink{
		nil,
		{{Page: Page{ID: "parent", Slug: "parent", Title: "Parent"}, Children: []pageLink{
			{Page: Page{ParentID: "parent", Slug: "child", Title: "Child"}},
		}}},
	} {
		for _, tc := range []struct {
			name  string
			count int
		}{
			{"blog.profile", 0},
			{"blog.siteLinks", 1},
			{"blog.pageLinkUpdates", 1},
		} {
			var body strings.Builder
			data := struct{ LayoutData navigation }{navigation{Pages: pages}}
			if err := templates.ExecuteTemplate(&body, tc.name, data); err != nil {
				t.Fatal(err)
			}
			html := body.String()
			if strings.Count(html, home) != tc.count {
				t.Fatalf("%s: expected %d Home links: %s", tc.name, tc.count, html)
			}
			if len(pages) != 0 && len(homeBeforePage.FindAllStringIndex(html, -1)) != tc.count {
				t.Fatalf("%s: Home must precede page links: %s", tc.name, html)
			}
		}
	}
}

// navigationReads counts shell-only queries without changing page storage behavior.
type navigationReads struct {
	pageRepository
	calls int
}

func (s *navigationReads) ListPages(ctx context.Context, drafts bool) ([]Page, error) {
	s.calls++
	return s.pageRepository.ListPages(ctx, drafts)
}

// TestNavigationOnlyForShell keeps fragment rendering independent of shell data.
func TestNavigationOnlyForShell(t *testing.T) {
	h := newHarness(t)
	store := &navigationReads{pageRepository: h.blog.pageStore}
	h.blog.pageStore = store
	for _, tc := range []struct {
		name        string
		hx, restore bool
		setup       bool
		reads       int
	}{
		{"ordinary", false, false, false, 1},
		{"fragment", true, false, false, 0},
		{"history restore", true, true, false, 1},
		{"setup", false, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store.calls = 0
			r := httptest.NewRequest(http.MethodGet, "https://blog.example/", nil)
			if tc.setup {
				r = r.WithContext(context.WithValue(r.Context(), setupPageKey{}, true))
			}
			if tc.hx {
				r.Header.Set("HX-Request", "true")
			}
			if tc.restore {
				r.Header.Set("HX-History-Restore-Request", "true")
			}
			w := httptest.NewRecorder()
			h.app.Handler.ServeHTTP(w, r)
			requireStatus(t, w, http.StatusOK)
			if store.calls != tc.reads {
				t.Fatalf("navigation queries = %d, want %d", store.calls, tc.reads)
			}
			wantTrees := 0
			if tc.reads != 0 {
				wantTrees = 1
			}
			if got := strings.Count(w.Body.String(), `aria-label="Site links"`); got != wantTrees {
				t.Fatalf("navigation trees = %d, want %d", got, wantTrees)
			}
			if tc.reads != 0 && !strings.Contains(w.Body.String(), `href="/about"`) {
				t.Fatal("full shell lost page navigation")
			}
		})
	}
}

type accountPanelReads struct {
	user.AccountRepository
	user.AdministrationRepository
	calls int
}

func (a *accountPanelReads) GetByEmail(context.Context, string) (*user.User, error) {
	a.calls++
	return nil, user.ErrUserNotFound
}

func (a *accountPanelReads) ListUsers(context.Context) ([]user.User, error) {
	a.calls++
	return []user.User{{Role: "admin"}, {Role: "poster", Invited: true}}, nil
}

func TestAccountPanelReads(t *testing.T) {
	accounts := &accountPanelReads{}
	site := &Site{access: Access{administration: accounts}}
	cm := content.NewManager()
	if err := site.configureRendering(cm, accounts, true); err != nil {
		t.Fatal(err)
	}
	admin := &user.User{ID: "admin", Role: "admin", Verified: true, RegistrationAuthType: "email"}
	for _, account := range []*user.User{nil, admin} {
		r := user.AddUserToRequestContext(httptest.NewRequest("GET", "/", nil), account)
		r.Header.Set("HX-Request", "true")
		accounts.calls = 0
		data := cm.BuildLayoutData(r).(navigation)
		if accounts.calls != 0 || data.Admin != (account != nil) {
			t.Errorf("fragment lost the current role or queried the account panel: admin=%v calls=%d", data.Admin, accounts.calls)
		}
		r.Header.Set("HX-History-Restore-Request", "true")
		data = cm.BuildLayoutData(r).(navigation)
		if accounts.calls != 1 || data.UserManagement != (account != nil) || data.Registration != (account == nil) {
			t.Errorf("history restore: users=%v register=%v calls=%d", data.UserManagement, data.Registration, accounts.calls)
		}
	}
}

func TestValidationBuildsOneLayout(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	cm := h.app.ContentManager
	build := cm.BuildLayoutData
	var calls int
	cm.BuildLayoutData = func(r *http.Request) any {
		calls++
		return build(r)
	}
	for _, path := range []string{"/post", "/pages", "/profile"} {
		for _, hx := range []bool{false, true} {
			calls = 0
			w := h.request(http.MethodPost, path, url.Values{"version": {"1"}}, hx)
			requireStatus(t, w, http.StatusUnprocessableEntity)
			if calls != 1 {
				t.Errorf("%s HTMX=%v built layout data %d times", path, hx, calls)
			}
		}
	}
}

func TestAdministrationScripts(t *testing.T) {
	h := newHarness(t)
	w := h.request(http.MethodGet, "/", nil, false)
	for _, script := range []string{"admin.js", "writing.js", "editor.js", "media.js", "editor-drafts.js", "easymde.min.js"} {
		if strings.Contains(w.Body.String(), script) {
			t.Fatalf("public shell loads %s", script)
		}
	}
	h.register(t)
	h.verify(t)
	h.login(t)
	for _, tc := range []struct {
		path    string
		writing bool
	}{
		{"/", false}, {"/post/manage", false},
		{"/post/create", true}, {"/pages/create", true},
	} {
		w := h.request(http.MethodGet, tc.path, nil, false)
		requireStatus(t, w, http.StatusOK)
		if !strings.Contains(w.Body.String(), `type="module" src="/assets/`+h.blog.site.editorVersion+`/js/admin.js"`) {
			t.Errorf("%s missing versioned admin module", tc.path)
		}
		for _, script := range []string{"writing.js", "easymde.min.js"} {
			if strings.Contains(w.Body.String(), script) != tc.writing {
				t.Errorf("%s should load only on editor pages, checked %s", script, tc.path)
			}
		}
	}
}

// TestReaderSearchSwaps covers navigation and history without touching search slots on editor swaps.
func TestReaderSearchSwaps(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	for _, path := range []string{"/", "/pages"} {
		for _, restore := range []bool{false, true} {
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("HX-Request", "true")
			r.Header.Set("HX-Target", "div#article-content")
			if restore {
				r.Header.Set("HX-History-Restore-Request", "true")
			}
			for _, cookie := range h.cookies {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			h.app.Handler.ServeHTTP(w, r)
			requireStatus(t, w, http.StatusOK)
			if !strings.Contains(w.Body.String(), `hx-swap-oob="innerHTML:[data-reader-search-slot]"`) {
				t.Fatal("article navigation must update the shell search slots", path, restore)
			}
			if path == "/pages" && strings.Contains(w.Body.String(), "reader-search-form") {
				t.Fatal("admin pages must clear reader search")
			}
		}
	}
	w := h.request("GET", "/media?pick=1", nil, true)
	if strings.Contains(w.Body.String(), `hx-swap-oob="innerHTML:[data-reader-search-slot]"`) {
		t.Fatal("media chooser must not change shell search")
	}
}

func TestAuthenticationPagesOmitReaderSearch(t *testing.T) {
	cfg := harnessConfig(t, 10)
	cfg.Auth.Services["google"] = map[string]string{"enabled": "true", "clientID": "test-client", "clientSecret": "test-secret"}
	h := startHarness(t, cfg)
	// Exercise the normal site shell, not the separate onboarding layout.
	if err := h.blog.access.setup.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/login", "/register", "/register?provider=email", "/auth/reset/request/email", "/"} {
		for _, mode := range []string{"page", "fragment", "history"} {
			t.Run(path+"/"+mode, func(t *testing.T) {
				r := httptest.NewRequest(http.MethodGet, path, nil)
				if mode != "page" {
					r.Header.Set("HX-Request", "true")
					r.Header.Set("HX-Target", "div#article-content")
				}
				if mode == "history" {
					r.Header.Set("HX-History-Restore-Request", "true")
				}
				w := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(w, r)
				requireStatus(t, w, http.StatusOK)
				body := w.Body.String()
				if strings.Contains(body, "reader-search-form") != (path == "/") {
					t.Fatal("incorrect reader search visibility", body)
				}
				if mode != "page" && !strings.Contains(body, `hx-swap-oob="innerHTML:[data-reader-search-slot]"`) {
					t.Fatal("navigation must update existing search slots")
				}
			})
		}
	}
}

// TestPageRenderingFailures checks that handlers report render errors without leaking their cause.
func TestPageRenderingFailures(t *testing.T) {
	h := newHarness(t)
	h.app.ContentManager.LoadNotifications = func(*http.Request) ([]messages.Notification, func(http.ResponseWriter) error, error) {
		return nil, nil, errors.New("private notification failure")
	}
	for _, path := range []string{"/", "/about", "/projects", "/posts"} {
		for _, hx := range []bool{false, true} {
			w := h.request(http.MethodGet, path, nil, hx)
			requireStatus(t, w, http.StatusInternalServerError)
			body := w.Body.String()
			if !strings.Contains(body, "Unable to display this page.") || strings.Contains(body, "private notification failure") {
				t.Errorf("path=%s HTMX=%v: unexpected rendering error response: %s", path, hx, body)
			}
		}
	}
}

// TestNotFoundResponses preserves the blog's message and layout in both response modes.
func TestNotFoundResponses(t *testing.T) {
	h := newHarness(t)
	for _, hx := range []bool{false, true} {
		for _, path := range []string{"/missing", "/post/s/missing"} {
			w := h.request(http.MethodGet, path, nil, hx)
			requireStatus(t, w, http.StatusNotFound)
			body := w.Body.String()
			if !strings.Contains(body, `<div class="page-message" role="status">That page could not be found.</div>`) {
				t.Errorf("path=%s HTMX=%v: missing not-found message in %s", path, hx, body)
			}
			if strings.Contains(body, "<html") == hx {
				t.Errorf("path=%s HTMX=%v: unexpected page layout", path, hx)
			}
		}
	}
}

// TestManagementResponses preserves direct navigation while serving article fragments
// for management links and complete pages for uncached browser-history restores.
func TestManagementResponses(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	for _, page := range []struct{ path, title string }{
		{"/post/manage", "Posts"},
		{"/pages", "Pages"},
		{"/profile", "Site Profile"},
		{"/media", "Media"},
	} {
		for _, mode := range []string{"direct", "fragment", "history"} {
			t.Run(page.path+"/"+mode, func(t *testing.T) {
				r := httptest.NewRequest(http.MethodGet, "https://blog.example"+page.path, nil)
				for _, cookie := range h.cookies {
					r.AddCookie(cookie)
				}
				if mode != "direct" {
					r.Header.Set("HX-Request", "true")
					r.Header.Set("HX-Target", "div#article-content")
				}
				if mode == "history" {
					r.Header.Set("HX-History-Restore-Request", "true")
				}
				w := httptest.NewRecorder()
				h.app.Handler.ServeHTTP(w, r)
				requireStatus(t, w, http.StatusOK)

				body := w.Body.String()
				if strings.Contains(body, "<html") != (mode != "fragment") || !strings.Contains(body, "<title>Trent Nix | "+page.title+"</title>") {
					t.Fatal("unexpected management layout or document title", body)
				}
				if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("HX-Redirect") != "" {
					t.Fatal("management response must remain private without forcing a reload", w.Header())
				}
			})
		}
	}
}

// TestReadingResponses preserves full-page navigation and limits fragment titles
// to requests that replace the article, not the sidebar or editor.
func TestReadingResponses(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	requireStatus(t, h.request(http.MethodPost, "/post", url.Values{
		"slug": {"reading"}, "title": {"Reading <post>"}, "content": {"Post body"},
	}, false), http.StatusSeeOther)
	h.publish(t, "reading")

	for _, tt := range []struct {
		name, path, target, title string
		hx, restore, full         bool
	}{
		{name: "ordinary post", path: "/post/s/reading", full: true, title: "Reading <post>"},
		{name: "article fragment", path: "/post/s/reading", target: "article-content", hx: true, title: "Reading <post>"},
		{name: "sidebar fragment", path: "/posts/recent", target: "post-archive", hx: true},
		{name: "other fragment", path: "/post/s/reading", hx: true},
		{name: "history restore", path: "/post/s/reading", target: "article-content", hx: true, restore: true, full: true, title: "Reading <post>"},
		{name: "about page", path: "/about", full: true, title: "About Me"},
		{name: "about fragment", path: "/about", target: "article-content", hx: true, title: "About Me"},
		{name: "projects page", path: "/projects", full: true, title: "Projects"},
		{name: "projects fragment", path: "/projects", target: "article-content", hx: true, title: "Projects"},
		{name: "archive page", path: "/posts", full: true, title: "All Posts"},
		{name: "archive fragment", path: "/posts", target: "article-content", hx: true, title: "All Posts"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "https://blog.example"+tt.path, nil)
			r.Header.Set("HX-Target", "div#"+tt.target)
			if tt.hx {
				r.Header.Set("HX-Request", "true")
			}
			if tt.restore {
				r.Header.Set("HX-History-Restore-Request", "true")
			}
			w := httptest.NewRecorder()
			h.app.Handler.ServeHTTP(w, r)
			requireStatus(t, w, http.StatusOK)

			body := w.Body.String()
			if strings.Contains(body, "<html") != tt.full || strings.Contains(body, "hx-history-elt") != tt.full {
				t.Errorf("full page = %v: unexpected page shell in %s", tt.full, body)
			}
			if strings.Contains(body, "<title>") != (tt.title != "") {
				t.Errorf("title = %q: unexpected title in %s", tt.title, body)
			}
			if tt.title != "" && !strings.Contains(body, "<title>Trent Nix | "+html.EscapeString(tt.title)+"</title>") {
				t.Errorf("missing escaped title %q in %s", tt.title, body)
			}
		})
	}
}

// TestNotificationRendering keeps page and HTMX notifications consistent and escaped.
func TestNotificationRendering(t *testing.T) {
	h := newHarness(t)
	h.app.ContentManager.LoadNotifications = func(*http.Request) ([]messages.Notification, func(http.ResponseWriter) error, error) {
		return []messages.Notification{
			messages.NewNotification("Saved <script>alert(1)</script>", messages.NotificationTypeSuccess),
			messages.NewNotification("Delivery failed", messages.NotificationTypeError),
		}, nil, nil
	}
	for _, hx := range []bool{false, true} {
		response := h.request(http.MethodGet, "/about", nil, hx)
		requireStatus(t, response, http.StatusOK)
		body := response.Body.String()
		for _, want := range []string{
			`class="notification notification--success"`,
			`role="status">Saved &lt;script&gt;alert(1)&lt;/script&gt;`,
			`class="notification notification--error">`,
			`role="alert">Delivery failed`,
			`aria-label="Dismiss notification"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("HTMX=%v: missing %q in %s", hx, want, body)
			}
		}
		if strings.Count(body, `class="notification notification--success"`) != 1 {
			t.Errorf("HTMX=%v: only success notifications should expire", hx)
		}
		if hx && !strings.Contains(body, `hx-swap-oob="beforeend"`) {
			t.Error("HTMX notifications must append to the existing notification region")
		}
	}
}

type navigationRepository struct {
	repository
	latest  Post
	entries []ArchiveEntry
	err     error
}

func (s navigationRepository) Latest(context.Context) (Post, error) { return s.latest, s.err }
func (s navigationRepository) NextPublication(context.Context) (time.Time, error) {
	return time.Time{}, s.err
}
func (s navigationRepository) ListArchive(context.Context) ([]ArchiveEntry, error) {
	return s.entries, s.err
}
func (s navigationRepository) ListArchivePage(_ context.Context, limit, offset int) ([]ArchiveEntry, error) {
	start := min(offset, len(s.entries))
	return s.entries[start:min(start+limit, len(s.entries))], s.err
}
func (s navigationRepository) ListRecent(_ context.Context, limit int) ([]ArchiveEntry, error) {
	return s.entries[:min(len(s.entries), limit)], s.err
}

func TestNavigationHandlers(t *testing.T) {
	h := newHarness(t)
	m := &module{
		app: h.app.ApplicationServer, views: h.blog.views, settings: &Settings{RecentPostCount: 3},
	}
	date := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		store   navigationRepository
		status  int
		text    string
	}{
		{"empty home", m.index, navigationRepository{err: errNotFound}, http.StatusOK, "No posts yet."},
		{"latest post", m.index, navigationRepository{latest: Post{Title: "Newest post", Markdown: "Latest body", Published: date}}, http.StatusOK, "Latest body"},
		{"empty archive", m.archive, navigationRepository{}, http.StatusOK, "No posts yet."},
		{"empty recent posts", m.recent, navigationRepository{}, http.StatusOK, "No posts yet."},
		{"recent entries", m.recent, navigationRepository{entries: []ArchiveEntry{{Slug: "newest", Title: "Newest post", Published: date}}}, http.StatusOK, `/post/s/newest`},
		{"archive entries", m.archive, navigationRepository{entries: []ArchiveEntry{{Slug: "older", Title: "Older post", Published: date}}}, http.StatusOK, `/post/s/older`},
		{"home storage failure", m.index, navigationRepository{err: errors.New("private storage failure")}, http.StatusInternalServerError, "Unable to access blog storage"},
		{"archive storage failure", m.archive, navigationRepository{err: errors.New("private storage failure")}, http.StatusInternalServerError, "Unable to access blog storage"},
		{"recent posts storage failure", m.recent, navigationRepository{err: errors.New("private storage failure")}, http.StatusInternalServerError, "Unable to access blog storage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// List is deliberately unavailable: neither navigation handler needs full post collections.
			m.posts = tc.store
			m.recentPosts.invalidate()
			m.archivePosts.invalidate()
			r := session.AddSessionManagerToRequestContext(httptest.NewRequest("GET", "/", nil), h.app.Sessions)
			w := httptest.NewRecorder()
			tc.handler(w, r)
			requireStatus(t, w, tc.status)
			if !strings.Contains(w.Body.String(), tc.text) {
				t.Fatalf("missing %q in response", tc.text)
			}
			if strings.Contains(w.Body.String(), "private storage") {
				t.Fatal("storage error exposed")
			}
		})
	}
}
