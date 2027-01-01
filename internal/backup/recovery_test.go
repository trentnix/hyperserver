package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	_ "github.com/trentnix/hyperserver/auth/modules/email"
	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/internal/maintenance"
	"github.com/trentnix/hyperserver/modules/blog"
	"github.com/trentnix/hyperserver/pkg/application"
	dbsqlite "github.com/trentnix/hyperserver/pkg/database/sqlite"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/services/configured"
	"github.com/trentnix/hyperserver/pkg/services/messaging"
)

type discardMail struct{}

func (discardMail) Send(context.Context, messaging.MailMessage) error { return nil }

// recoveryApp uses the blog's public module contracts, matching its application harness.
func recoveryApp(t *testing.T, cfg config.Config) (*application.Application, func()) {
	t.Helper()
	lock, err := maintenance.Lock(cfg.App.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	mail, err := messaging.NewMailClientWithSender("blog@example.test", discardMail{})
	if err != nil {
		t.Fatal(err)
	}
	site := &blog.Site{}
	cfg.Auth.RegisterRequiresVerification = true
	app, err := application.New(t.Context(), cfg, application.Options{
		AccountProviders:      configured.AccountProviders(cfg),
		SessionProviders:      configured.SessionProviders(cfg),
		Services:              application.Services{Mail: mail},
		ContentSecurityPolicy: blog.ContentSecurityPolicy,
		Modules: func(_ context.Context, app *application.Application) ([]handlers.Descriptor, error) {
			module, err := site.Configure(app)
			if err != nil {
				return nil, err
			}
			return []handlers.Descriptor{module, application.AuthModule()}, nil
		},
		AuthPolicy: site.AuthenticationPolicy(),
	})
	if err != nil {
		lock.Close()
		t.Fatal(err)
	}
	stop := func() {
		if err := app.ShutdownContext(context.Background()); err != nil {
			t.Error(err)
		}
		lock.Close()
	}
	t.Cleanup(stop)
	return app, stop
}

// TestApplicationRecovery exercises accounts, sessions, published and draft writing,
// revision history, profile content, media tags, and image visibility after restoration.
func TestApplicationRecovery(t *testing.T) {
	audioBytes, err := os.ReadFile("../../modules/blog/testdata/audio.mp3")
	if err != nil {
		t.Fatal(err)
	}
	cfg, configPath := fixtureWithDataDir(t, "data")
	t.Chdir(cfg.App.WorkingDirectory)
	// The archive unit fixture uses arbitrary bytes. The running application
	// needs real image bundles, which this test creates through its upload route.
	if err := os.Remove(filepath.Join(cfg.App.WorkingDirectory, "uploads", "test.png")); err != nil {
		t.Fatal(err)
	}
	cfg.HTTP.PublicOrigin = "https://blog.example"
	app, stop := recoveryApp(t, cfg)
	cookies := make(map[string]*http.Cookie)
	request := func(method, path string, body io.Reader, contentType string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://blog.example"+path, body)
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		for _, cookie := range w.Result().Cookies() {
			if cookie.MaxAge < 0 {
				delete(cookies, cookie.Name)
			} else {
				cookies[cookie.Name] = cookie
			}
		}
		return w
	}
	form := func(path string, values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		return request("POST", path, strings.NewReader(values.Encode()), "application/x-www-form-urlencoded", http.StatusSeeOther)
	}
	get := func(path string) string {
		t.Helper()
		return request("GET", path, nil, "", http.StatusOK).Body.String()
	}
	credentials := url.Values{"provider": {"email"}, "email": {"admin@example.com"}, "password": {"Recovery-Test-123!"}, "passwordMatch": {"Recovery-Test-123!"}}
	form("/register", credentials)
	account, err := app.Accounts.GetByEmail(t.Context(), "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	account.Verified = true
	if err := app.Accounts.Update(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	form("/login", credentials)
	request("GET", "/", nil, "", http.StatusSeeOther) // Follow the first login into Site Profile.
	get("/profile")
	upload := func(red uint8) string {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("image", "test.png")
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 3, 3))
		img.Set(0, 0, color.RGBA{R: red, A: 255})
		if err := png.Encode(part, img); err != nil {
			t.Fatal(err)
		}
		writer.Close()
		w := request("POST", "/post/images/upload", &body, writer.FormDataContentType(), http.StatusOK)
		var result struct{ Data struct{ FilePath string } }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data.FilePath
	}
	var attachmentBody bytes.Buffer
	attachmentForm := multipart.NewWriter(&attachmentBody)
	attachmentPart, err := attachmentForm.CreateFormFile("file", "recovery.txt")
	if err != nil {
		t.Fatal(err)
	}
	attachmentPart.Write([]byte("Recovered downloadable file"))
	attachmentForm.Close()
	attachmentResponse := request("POST", "/post/files/upload", &attachmentBody, attachmentForm.FormDataContentType(), http.StatusOK)
	var attachment struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Size  int64  `json:"size"`
	}
	if err := json.Unmarshal(attachmentResponse.Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}
	attachmentJSON, err := json.Marshal([]any{attachment})
	if err != nil {
		t.Fatal(err)
	}

	var audioBody bytes.Buffer
	audioForm := multipart.NewWriter(&audioBody)
	audioPart, err := audioForm.CreateFormFile("file", "recovery.mp3")
	if err != nil {
		t.Fatal(err)
	}
	audioPart.Write(audioBytes)
	audioForm.Close()
	audioResponse := request("POST", "/post/files/upload", &audioBody, audioForm.FormDataContentType(), http.StatusOK)
	var audio struct {
		ID   string `json:"id"`
		Size int64  `json:"size"`
	}
	if err := json.Unmarshal(audioResponse.Body.Bytes(), &audio); err != nil {
		t.Fatal(err)
	}
	audioJSON, err := json.Marshal(map[string]any{"id": audio.ID, "size": audio.Size, "transcript": "Recovered transcript", "hideDownload": true})
	if err != nil {
		t.Fatal(err)
	}
	publicImage, privateImage := upload(100), upload(200)
	public := url.Values{"title": {"Original title"}, "slug": {"recovered"}, "content": {"Public body ![Image](" + publicImage + ")"}, "tags": {"Original tag"}, "published": {"on"}}
	public.Set("downloads", string(attachmentJSON))
	public.Set("audio", string(audioJSON))
	form("/post", public)
	page := get("/post/s/recovered")
	match := regexp.MustCompile(`/post/update/([a-zA-Z0-9]+)`).FindStringSubmatch(page)
	if len(match) != 2 {
		t.Fatal("post edit link missing")
	}
	postID := match[1]
	editor := get("/post/update/" + postID)
	version := regexp.MustCompile(`name="version" value="([0-9]+)"`).FindStringSubmatch(editor)
	if len(version) != 2 {
		t.Fatal("post version missing")
	}
	public.Set("version", version[1])
	public.Set("title", "Recovered title")
	public.Set("tags", "recovery, public")
	form("/post/"+postID, public)
	form("/post", url.Values{"title": {"Private draft"}, "slug": {"private"}, "content": {"![Private](" + privateImage + ")"}, "tags": {"private-tag"}})
	form("/pages", url.Values{"title": {"Recovered page"}, "slug": {"recovered-page"}, "content": {"Page body"}, "tags": {"page-tag"}, "childrenDisplay": {"hidden"}, "published": {"on"}})
	form("/profile", url.Values{"version": {"0"}, "name": {"Recovered site"}, "bio": {"Recovered biography"}})
	mediaID := strings.TrimPrefix(privateImage, "/images/")
	form("/media/"+mediaID, url.Values{"version": {"1"}, "label": {"Private image"}, "tags": {"media-tag"}})
	archive := filepath.Join(t.TempDir(), "recovery.zip")
	if err := Create(t.Context(), cfg, configPath, archive); err == nil {
		t.Fatal("backup accepted a running application")
	}
	stop()
	if err := Create(t.Context(), cfg, configPath, archive); err != nil {
		t.Fatal(err)
	}
	directory := recoverFixture(t, archive, configPath)
	// The source installation remains present and unchanged.
	if _, err := os.Stat(filepath.Join(cfg.App.WorkingDirectory, "blog.db")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(directory)
	restored, err := config.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if restored.App.WorkingDirectory != filepath.Join(directory, "data") || restored.HTTP.Session.Types["auth-user-session"] != "sqliteStore" {
		t.Fatal("backup did not preserve the active configuration and shared session store")
	}
	app, _ = recoveryApp(t, restored)
	mediaDB, err := dbsqlite.Open(filepath.Join(restored.App.WorkingDirectory, "blog.db"))
	if err != nil {
		t.Fatal(err)
	}
	var contentType, checksum string
	var size, uploadedAt int64
	err = mediaDB.QueryRowContext(t.Context(), "SELECT content_type,size_bytes,uploaded_at,checksum FROM blog_media WHERE id=?", mediaID).Scan(&contentType, &size, &uploadedAt, &checksum)
	closeErr := mediaDB.Close()
	if err != nil || closeErr != nil || contentType != "image/png" || checksum != strings.TrimSuffix(mediaID, ".png") || size <= 0 || uploadedAt <= 0 {
		t.Fatal("restored upload facts missing", contentType, size, uploadedAt, checksum, err, closeErr)
	}
	// Existing session cookies still identify the same verified administrator.
	if !strings.Contains(get("/post/update/"+postID), "Recovered title") {
		t.Fatal("restored session or writing lost")
	}
	for _, tc := range []struct{ path, text string }{
		{"/post/s/recovered", "Recovered title"},
		{"/history/post/" + postID, "Original title"},
		{"/page/recovered-page", "Page body"},
		{"/profile", "Recovered biography"},
		{"/post/manage?q=private-tag", "Private draft"},
		{"/media?q=media-tag", "Private image"},
	} {
		if !strings.Contains(get(tc.path), tc.text) {
			t.Fatalf("restored %s missing %q", tc.path, tc.text)
		}
	}
	get(privateImage)
	cookies = make(map[string]*http.Cookie)
	get(publicImage)
	if !bytes.Equal([]byte(get("/files/"+audio.ID+"?preview=1")), audioBytes) || !strings.Contains(get("/post/s/recovered"), "Recovered transcript") {
		t.Fatal("backup lost audio bytes or transcript")
	}
	if get("/files/"+attachment.ID) != "Recovered downloadable file" {
		t.Fatal("backup lost attachment bytes")
	}
	if !strings.Contains(get("/post/s/recovered"), "recovery.txt") {
		t.Fatal("backup lost download component")
	}
	request("GET", privateImage, nil, "", http.StatusNotFound)
	request("GET", "/post/s/private", nil, "", http.StatusNotFound)
	form("/login", credentials)
	get("/media")
}
