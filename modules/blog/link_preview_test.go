package blog

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/linkpreview"
	"github.com/trentnix/hyperserver/modules/blog/internal/media"
)

func linkTestClient(t *testing.T, handler http.Handler) *http.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return previewTestClient(t, server)
}

// Requests keep real public-looking URLs and the production transport's address
// checks. Only the final socket destination changes to this isolated test server.
func previewTestClient(t *testing.T, server *httptest.Server) *http.Client {
	t.Helper()
	client := linkpreview.NewClient()
	transport := client.Transport.(*http.Transport)
	port := "80"
	if server.TLS != nil {
		port = "443"
		transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig
		transport.TLSClientConfig.ServerName = "example.com"
	}
	dialer := linkpreview.PublicDialer{
		Lookup: func(_ context.Context, _, host string) ([]netip.Addr, error) {
			if host == "blocked.test" {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "93.184.216.34:"+port {
				t.Errorf("unexpected pinned destination %s", address)
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	transport.DialContext = dialer.DialContext
	return client
}

func TestLinkFetchTextEncoding(t *testing.T) {
	h := newHarness(t)
	h.register(t)
	h.verify(t)
	h.login(t)
	h.blog.linkClient = linkTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/legacy" {
			w.Header().Set("Content-Type", "text/html; charset=windows-1252")
			io.WriteString(w, "<title>Caf\xe9</title>")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<title>Café 日本語</title><meta name="description" content="Résumé &amp; notes">`)
	}))
	fields := url.Values{"url": {"http://example.test/legacy"}}
	response := h.request("POST", "/post/link-preview", fields, false)
	requireStatus(t, response, http.StatusUnprocessableEntity)
	var failure map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || !strings.Contains(failure["error"], "unsupported text encoding") {
		t.Fatal("legacy encodings must offer manual entry instead of corrupted metadata", response.Body.String(), err)
	}
	fields.Set("url", "http://example.test/utf8")
	response = h.request("POST", "/post/link-preview", fields, false)
	requireStatus(t, response, http.StatusOK)
	var result struct{ Link components.Link }
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Link.Title != "Café 日本語" || result.Link.Description != "Résumé & notes" {
		t.Fatal("UTF-8 metadata must preserve accented and non-Latin text", response.Body.String(), err)
	}
}

func sampleLinkImage(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 12, 8))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func installLinkFixture(t *testing.T, m *module) {
	t.Helper()
	image := sampleLinkImage(t)
	m.linkClient = linkTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/article":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<title>Fallback</title><meta property="og:title" content="An interesting article"><meta property="og:description" content="A useful article description."><meta property="og:site_name" content="Example publication"><meta property="og:image" content="/image.png">`)
		case "/image.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(image)
		case "/bad-image":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<title>Still usable</title><meta property="og:image" content="http://blocked.test/private.png">`)
		case "/escaped":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<title>&quot;&lt;article&gt; &amp; notes</title>`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestLinkFetchEndpoint(t *testing.T) {
	h := newHarness(t)
	installLinkFixture(t, h.blog)
	fields := url.Values{"url": {"http://example.test/article"}}
	requireStatus(t, h.request("POST", "/post/link-preview", fields, false), http.StatusUnauthorized)
	h.register(t)
	h.verify(t)
	h.login(t)
	r := httptest.NewRequest("POST", "https://blog.example/post/link-preview", strings.NewReader(fields.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://attacker.test")
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)
	w = h.request("POST", "/post/link-preview", fields, false)
	requireStatus(t, w, http.StatusOK)
	var result struct {
		Link    components.Link
		Warning string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Link.Title != "An interesting article" || !media.ValidImageID(result.Link.ImageID) || result.Warning != "" {
		t.Fatal("missing imported preview", w.Body.String())
	}
	metadata, err := h.blog.mediaMetadata.GetMediaMetadata(t.Context(), result.Link.ImageID)
	account, _ := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
	if err != nil || metadata.UploadedBy != account.ID {
		t.Fatal("thumbnail must belong to its importer", metadata, err)
	}
	fields.Set("url", "http://example.test/bad-image")
	w = h.request("POST", "/post/link-preview", fields, false)
	requireStatus(t, w, http.StatusOK)
	result = struct {
		Link    components.Link
		Warning string
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Warning == "" || result.Link.ImageID != "" {
		t.Fatal("blocked image must leave a usable card and warning", w.Body.String())
	}
	fields.Set("url", "http://example.test/missing")
	requireStatus(t, h.request("POST", "/post/link-preview", fields, false), http.StatusUnprocessableEntity)
	for range 7 {
		h.request("POST", "/post/link-preview", fields, false)
	}
	requireStatus(t, h.request("POST", "/post/link-preview", fields, false), http.StatusTooManyRequests)
}

func TestLinkPreviewFragment(t *testing.T) {
	h := newHarness(t)
	installLinkFixture(t, h.blog)
	fields := url.Values{"url": {"http://example.test/article"}}
	request := func(status int, want ...string) string {
		t.Helper()
		w := h.request(http.MethodPost, "/post/link-preview", fields, true)
		requireStatus(t, w, status)
		body := w.Body.String()
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "HX-Request") ||
			w.Header().Get("HX-Redirect") != "" || !strings.HasPrefix(body, "<div data-metadata-result") {
			t.Fatalf("expected an uncached editor fragment, got %v: %s", w.Header(), body)
		}
		for _, fragment := range want {
			if !strings.Contains(body, fragment) {
				t.Fatalf("missing %q in %s", fragment, body)
			}
		}
		return body
	}
	request(http.StatusUnauthorized, `role="alert"`, `href="/login" target="_blank"`)
	h.register(t)
	h.login(t)
	request(http.StatusForbidden, `role="alert"`, `href="/auth/request/verify" target="_blank"`)
	h.verify(t)
	fields.Set("image", "false")
	request(http.StatusOK, `data-title="An interesting article"`, `data-site-name="Example publication"`, `data-image-id=""`, `data-keep-image="true"`)
	files, err := h.blog.imageFiles(t.Context())
	if err != nil || len(files) != 0 {
		t.Fatal("metadata-only requests must not store a thumbnail", files, err)
	}
	fields.Del("image")
	body := request(http.StatusOK, `data-title="An interesting article"`, "Preview ready.")
	_, image, _ := strings.Cut(body, `data-image-id="`)
	id, _, _ := strings.Cut(image, `"`)
	if !media.ValidImageID(id) || strings.Contains(body, "data-keep-image") {
		t.Fatalf("expected a replacement thumbnail: %s", body)
	}
	fields.Set("url", "http://example.test/escaped")
	request(http.StatusOK, `data-title="&#34;&lt;article&gt; &amp; notes"`)
	fields.Set("url", "http://example.test/bad-image")
	request(http.StatusOK, `data-title="Still usable"`, `data-image-id=""`, `data-keep-image="true"`, "couldn&#39;t be imported")
	fields.Set("url", "http://example.test/missing")
	if body = request(http.StatusUnprocessableEntity, `role="alert"`, "enter the details yourself"); strings.Contains(body, "data-metadata-values") {
		t.Fatalf("an error must not supply replacement values: %s", body)
	}
}

func TestLinkThumbnailRespectsUploadQuota(t *testing.T) {
	h := usersHarness(t)
	h.blog.settings.FileStorageLimitMiB = 1
	image := sampleLinkImage(t)
	var imageRequests atomic.Int64
	h.blog.linkClient = linkTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image.png" {
			imageRequests.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Write(image)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>Article</title><meta property="og:image" content="/image.png">`)
	}))
	store := h.blog.downloads.(*fileDownloadStore)
	file, err := store.root.OpenFile(strings.Repeat("f", 64)+".pdf", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, tc := range []struct {
		name, warning string
		remaining     int64
		imageRequests int64
	}{
		{"full", "Upload storage is full", 0, 0},
		{"bundle does not fit", "The preview image exceeds the available storage", int64(len(image)), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := file.Truncate(h.blog.fileStorageLimit() - tc.remaining); err != nil {
				t.Fatal(err)
			}
			imageRequests.Store(0)
			fields := url.Values{"url": {"http://example.test/article"}}
			response := h.request(http.MethodPost, "/post/link-preview", fields, false)
			requireStatus(t, response, http.StatusOK)
			if (response.Header().Get("Upload-Storage-Full") == "true") != (tc.remaining == 0) {
				t.Fatal("the preview must identify full storage separately from a thumbnail that does not fit")
			}
			var result struct {
				Link    components.Link
				Warning string
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Link.Title != "Article" || result.Link.ImageID != "" || !strings.Contains(result.Warning, tc.warning) {
				t.Fatal("expected link metadata and quota feedback without an image", response.Body.String(), err)
			}
			if got := imageRequests.Load(); got != tc.imageRequests {
				t.Fatalf("expected %d image requests, got %d", tc.imageRequests, got)
			}
		})
	}
	files, err := h.blog.imageFiles(t.Context())
	if err != nil || len(files) != 0 {
		t.Fatal("quota rejection must not store a thumbnail", files, err)
	}
}

func TestLinkPosterImports(t *testing.T) {
	h := usersHarness(t)
	installLinkFixture(t, h.blog)
	fields := url.Values{"url": {"http://example.test/article"}}
	response := h.request("POST", "/post/link-preview", fields, false)
	requireStatus(t, response, http.StatusOK)
	var result struct {
		Link    components.Link
		Warning string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	privateImage := result.Link.ImageID
	registeredPoster(t, h)
	response = h.request("POST", "/post/link-preview", fields, false)
	requireStatus(t, response, http.StatusOK)
	result = struct {
		Link    components.Link
		Warning string
	}{}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Warning == "" || result.Link.ImageID != "" {
		t.Fatal("import exposed another author's private thumbnail", response.Body.String())
	}
	forged := components.Link{URL: "https://example.test/article", Title: "Foreign image", ImageID: privateImage, HideImage: true}
	rejected := h.request("POST", "/post", url.Values{"title": {"Foreign link"}, "link": {linkSource(t, forged)}}, false)
	requireStatus(t, rejected, http.StatusUnprocessableEntity)
	if !strings.Contains(rejected.Body.String(), "Choose media you uploaded") {
		t.Fatal("foreign thumbnail must fail the shared media ownership check")
	}
}

func TestLinkFetchTransport(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	client := linkTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credentials forwarded")
		}
		switch r.URL.Path {
		case "/blocked":
			http.Redirect(w, r, "http://blocked.test/private", http.StatusFound)
		case "/redirect":
			http.Redirect(w, r, "/redirect", http.StatusFound)
		case "/large":
			io.WriteString(w, strings.Repeat("x", linkpreview.MaxHTML+1))
		case "/compressed":
			w.Header().Set("Content-Encoding", "gzip")
			out := gzip.NewWriter(w)
			out.Write(bytes.Repeat([]byte("x"), linkpreview.MaxHTML+1))
			out.Close()
		case "/slow":
			<-r.Context().Done()
		default:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<title>Page</title>")
		}
	}))
	if transport := client.Transport.(*http.Transport); transport.Proxy != nil || client.Jar != nil {
		t.Fatal("fetcher must not use proxies or cookies")
	}
	if _, _, _, err := linkpreview.FetchBytes(t.Context(), client, "http://example.test/ok", "text/html", linkpreview.MaxHTML); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"blocked", "redirect", "large", "compressed"} {
		if _, _, _, err := linkpreview.FetchBytes(t.Context(), client, "http://example.test/"+path, "text/html", linkpreview.MaxHTML); err == nil {
			t.Fatal("accepted unsafe response", path)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, _, _, err := linkpreview.FetchBytes(ctx, client, "http://example.test/slow", "text/html", linkpreview.MaxHTML); err == nil {
		t.Fatal("ignored request timeout")
	}
	request, _ := http.NewRequest("GET", "http://example.test/", nil)
	previous, _ := http.NewRequest("GET", "https://example.test/", nil)
	if client.CheckRedirect(request, []*http.Request{previous}) == nil {
		t.Fatal("allowed HTTPS downgrade")
	}
	original, _ := http.NewRequest("GET", "http://example.test/", nil)
	if client.CheckRedirect(request, []*http.Request{original, previous}) == nil {
		t.Fatal("allowed a downgrade after upgrading to HTTPS")
	}
}

func TestLinkHeadLimits(t *testing.T) {
	client := linkTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/large-body":
			body := `<head><title>Small head</title></head><body>` + strings.Repeat("x", 2*linkpreview.MaxHTML)
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			io.WriteString(w, body)
		case "/large-head":
			io.WriteString(w, `<head><title>`+strings.Repeat("x", linkpreview.MaxHTML)+`</title></head>`)
		case "/compressed-head":
			w.Header().Set("Content-Encoding", "gzip")
			out := gzip.NewWriter(w)
			io.WriteString(out, `<head><title>`+strings.Repeat("x", linkpreview.MaxHTML)+`</title></head>`)
			out.Close()
		case "/wrong-type":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{}`)
		case "/slow":
			<-r.Context().Done()
		}
	}))
	data, destination, err := linkpreview.FetchHead(t.Context(), client, "http://example.test/large-body")
	if err != nil {
		t.Fatal("a large body must not prevent reading a bounded metadata head", err)
	}
	link, _ := linkpreview.ParseMetadata(data, destination)
	if link.Title != "Small head" || len(data) > 100 {
		t.Fatal("metadata fetching must stop at the end of the head", len(data), link)
	}
	for _, path := range []string{"large-head", "compressed-head", "wrong-type"} {
		if _, _, err := linkpreview.FetchHead(t.Context(), client, "http://example.test/"+path); err == nil {
			t.Fatal("metadata fetching accepted an invalid or oversized head", path)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := linkpreview.FetchHead(ctx, client, "http://example.test/slow"); err == nil {
		t.Fatal("metadata fetching ignored cancellation")
	}
}
