package blog

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/linkpreview"
)

func videoJSON(t *testing.T, video components.Video) string {
	t.Helper()
	data, err := json.Marshal(video)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestVideoFormsAndHistory(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := newHarness(t)
			h.register(t)
			h.verify(t)
			h.login(t)
			video := components.Video{URL: "https://youtu.be/M7lc1UVf-VE", Caption: "A saved caption"}
			fields := url.Values{"title": {""}, "slug": {"video-review"}, "video": {videoJSON(t, video)}, "componentOrder": {`["video"]`}}
			response := h.request("POST", "/post", fields, hx)
			requireStatus(t, response, http.StatusUnprocessableEntity)
			if !hx && !strings.Contains(html.UnescapeString(response.Body.String()), videoJSON(t, video)) {
				t.Fatal("validation discarded submitted video details")
			}
			fields.Set("title", "Video review")
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, h.request("POST", "/post", fields, hx), status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "video-review", true)
			if err != nil {
				t.Fatal(err)
			}
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil || len(versions) != 1 {
				t.Fatal("video revision was not saved", versions, err)
			}
			original, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, versions[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			post.Markdown = "Video removed"
			post, err = savePostFixture(h.blog.posts, t.Context(), post)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.blog.restoreRevisionContent(adminWritingContext(t.Context()), "post", post.ID, post.Version, original); err != nil {
				t.Fatal(err)
			}
			restored, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil || restored.Markdown != original.Markdown {
				t.Fatal("history restoration lost the video", restored, err)
			}
		})
	}
}

func TestVideoPermissions(t *testing.T) {
	h := usersHarness(t)
	admin, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.blog.persistPost(t.Context(), Post{Title: "Admin draft", Slug: "admin-draft", Markdown: "Private", Draft: true, AuthorID: admin.ID})
	if err != nil {
		t.Fatal(err)
	}
	poster := registeredPoster(t, h)
	fields := url.Values{"title": {"Poster video"}, "video": {videoJSON(t, components.Video{URL: "https://vimeo.com/76979871", Title: "Video"})}}
	requireStatus(t, h.request("POST", "/post", fields, false), http.StatusSeeOther)
	post, err := h.blog.posts.GetBySlug(t.Context(), "poster-video", true)
	if err != nil || post.AuthorID != poster.ID {
		t.Fatal("poster could not create their video post", post, err)
	}
	// Video components use the same post authorization boundary as other content.
	fields.Set("version", "1")
	requireStatus(t, h.request("POST", "/post/"+other.ID, fields, false), http.StatusForbidden)
}

func installVideoFixture(t *testing.T, m *module) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("video requests must not forward credentials")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/watch":
			switch r.URL.Query().Get("v") {
			case "ccccccccccc":
				http.NotFound(w, r)
			case "bbbbbbbbbbb":
				http.Redirect(w, r, "https://blocked.test/private", http.StatusFound)
			case "ddddddddddd":
				io.WriteString(w, `<head><title>Title only</title></head>`)
			case "eeeeeeeeeee":
				io.WriteString(w, `<head></head><body>No metadata</body>`)
			case "fffffffffff":
				io.WriteString(w, `<head><meta property="og:title" content="`+strings.Repeat("x", linkpreview.MaxHTML)+`"></head>`)
			case "ggggggggggg":
				http.Redirect(w, r, "https://www.youtube.com/watch?v=M7lc1UVf-VE", http.StatusFound)
			case "hhhhhhhhhhh":
				io.WriteString(w, `<head><meta property="og:title" content="&quot;&lt;script&gt; &amp; title"><meta property="og:description" content="&lt;b&gt;Caption &amp; text&lt;/b&gt;"></head>`)
			default:
				io.WriteString(w, `<head><meta property="og:title" content="Source video title"><meta property="og:description" content="Source video description."><meta property="og:image" content="https://blocked.test/unused.png"></head><body>`)
				io.WriteString(w, strings.Repeat("x", 2*linkpreview.MaxHTML))
			}
		case "/123456789/5e2d1c1e6d":
			io.WriteString(w, `<head><meta property="og:title" content="Source Vimeo title"><meta name="description" content="Source Vimeo description."></head>`)
		default:
			t.Errorf("unexpected video metadata request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	m.linkClient = previewTestClient(t, server)
}

func TestVideoDetailsFragment(t *testing.T) {
	h := newHarness(t)
	installVideoFixture(t, h.blog)
	const path = "/post/video-details"
	fields := url.Values{"url": {"https://youtu.be/hhhhhhhhhhh"}}
	check := func(status int, want ...string) {
		t.Helper()
		w := h.request(http.MethodPost, path, fields, true)
		requireStatus(t, w, status)
		body := w.Body.String()
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "HX-Request") ||
			w.Header().Get("HX-Redirect") != "" || !strings.HasPrefix(body, "<div data-video-details-result data-metadata-result") {
			t.Fatalf("expected an uncached editor fragment, got %v: %s", w.Header(), body)
		}
		for _, fragment := range want {
			if !strings.Contains(body, fragment) {
				t.Fatalf("missing %q in %s", fragment, body)
			}
		}
		if strings.Contains(body, "<script>") || status != http.StatusOK &&
			(!strings.Contains(body, `class="form-error" role="alert"`) || strings.Contains(body, "data-metadata-values")) {
			t.Fatalf("unexpected video details in response: %s", body)
		}
	}
	check(http.StatusUnauthorized, `href="/login" target="_blank"`, "Sign in again")
	h.register(t)
	h.login(t)
	check(http.StatusForbidden, `href="/auth/request/verify" target="_blank"`)
	h.verify(t)
	check(http.StatusOK, `data-title="&#34;&lt;script&gt; &amp; title"`, `data-description="&lt;b&gt;Caption &amp; text&lt;/b&gt;"`,
		`data-video-details-values data-caption="&lt;b&gt;Caption &amp; text&lt;/b&gt;"`, "Video details fetched.")
	fields.Set("url", "https://youtu.be/ddddddddddd")
	check(http.StatusOK, `data-title="Title only"`, `data-description=""`, "No description was available.")
	fields.Set("url", "https://example.test/video")
	check(http.StatusUnprocessableEntity, "Enter a YouTube or Vimeo video URL.")
}

func TestVideoFetchDetails(t *testing.T) {
	h := newHarness(t)
	installVideoFixture(t, h.blog)
	fields := url.Values{"url": {"https://youtu.be/M7lc1UVf-VE?t=90"}}
	requireStatus(t, h.request("POST", "/post/video-details", fields, false), http.StatusUnauthorized)
	h.register(t)
	h.verify(t)
	h.login(t)
	r := httptest.NewRequest("POST", "https://blog.example/post/video-details", strings.NewReader(fields.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://attacker.test")
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.app.Handler.ServeHTTP(w, r)
	requireStatus(t, w, http.StatusForbidden)
	for _, tc := range []struct{ url, title, caption string }{
		{"https://youtu.be/M7lc1UVf-VE?t=90", "Source video title", "Source video description."},
		{"https://www.youtube-nocookie.com/embed/M7lc1UVf-VE", "Source video title", "Source video description."},
		{"https://player.vimeo.com/video/123456789?h=5e2d1c1e6d#t=45s", "Source Vimeo title", "Source Vimeo description."},
		{"https://youtu.be/ddddddddddd", "Title only", ""},
	} {
		fields.Set("url", tc.url)
		response := h.request("POST", "/post/video-details", fields, false)
		requireStatus(t, response, http.StatusOK)
		var result struct {
			Video   components.Video
			Warning string
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Video != (components.Video{URL: tc.url, Title: tc.title, Caption: tc.caption}) || (result.Warning != "") != (tc.caption == "") {
			t.Fatal("video details must preserve the URL, copy available text, and report a missing description", response.Body.String(), err)
		}
	}
	for _, raw := range []string{"https://attacker.test/video", "https://youtu.be/ccccccccccc", "https://youtu.be/bbbbbbbbbbb", "https://youtu.be/eeeeeeeeeee", "https://youtu.be/fffffffffff", "https://youtu.be/ggggggggggg"} {
		fields.Set("url", raw)
		requireStatus(t, h.request("POST", "/post/video-details", fields, false), http.StatusUnprocessableEntity)
	}
	// Video and link fetches share the same per-author budget.
	requireStatus(t, h.request("POST", "/post/link-preview", fields, false), http.StatusTooManyRequests)
}
