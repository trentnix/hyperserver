package blog

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestMastodonEmbedBoundary(t *testing.T) {
	h := registeredBrowserHarness(t)
	callback := strings.Repeat("a", 32)
	path := "/social/mastodon?" + url.Values{"url": {"https://MASTODON.SOCIAL/@Mastodon/123?tracking=1"}, "id": {callback}}.Encode()
	response := h.request("GET", path, nil, false)
	requireStatus(t, response, http.StatusOK)
	if response.Header().Get("X-Frame-Options") != "SAMEORIGIN" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the wrapper must be frameable only by the same site and must not be cached", response.Header())
	}
	policy := response.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "frame-src https://mastodon.social;", "frame-ancestors 'self'"} {
		if !strings.Contains(policy, want) {
			t.Fatal("missing wrapper restriction", policy)
		}
	}
	for _, want := range []string{`src="https://mastodon.social/@Mastodon/123/embed"`, `data-origin="https://mastodon.social"`, `data-callback="` + callback + `"`, `allow="autoplay 'none'; fullscreen; picture-in-picture"`, "mastodon-embed.js"} {
		if !strings.Contains(response.Body.String(), want) {
			t.Fatal("missing escaped wrapper output", want, response.Body.String())
		}
	}
	for _, raw := range []string{"https://localhost/@user/123", "https://192.168.1.1/@user/123", "https://evil.test/@user/123", "https://mastodon.social/@user/123%22%3E%3Cscript%3E", "https://mastodon.social/@user/123/embed"} {
		bad := "/social/mastodon?" + url.Values{"url": {raw}, "id": {callback}}.Encode()
		requireStatus(t, h.request("GET", bad, nil, false), http.StatusBadRequest)
	}
	for _, suffix := range []string{"&id=" + callback, "&url=https://other.social/@user/123", "&id=invalid"} {
		requireStatus(t, h.request("GET", path+suffix, nil, false), http.StatusBadRequest)
	}
	requireStatus(t, h.request("GET", "/social/mastodon?url=https://mastodon.social/@user/123", nil, false), http.StatusBadRequest)
	requireStatus(t, h.request("POST", path, nil, false), http.StatusNotFound)
	if strings.Contains(ContentSecurityPolicy, "frame-src https:") || strings.Contains(ContentSecurityPolicy, "frame-src *") {
		t.Fatal("Mastodon must not broaden the blog document's frame policy")
	}
}

type socialPostCase struct {
	name, kind, field, url string
}

func socialPostCases() []socialPostCase {
	return []socialPostCase{
		{"Bluesky", "bluesky-post", "blueskyPost", "https://bsky.app/profile/example.bsky.social/post/3kabc12345678"},
		{"Threads", "threads-post", "threadsPost", "https://www.threads.com/@example/post/C1234567890"},
		{"Facebook", "facebook-post", "facebookPost", "https://www.facebook.com/example/posts/123456789"},
	}
}

func legacySocialPostCases() []socialPostCase {
	return append(socialPostCases(), socialPostCase{"X", "x-post", "xPost", "https://x.com/user/status/123"})
}

func additionalSocialPostCases() []socialPostCase {
	return []socialPostCase{
		{"Reddit", "reddit-post", "", "https://www.reddit.com/r/reddit/comments/135shj5/making_it_easier_to_share/"},
		{"Mastodon", "mastodon-post", "", "https://mastodon.social/@Mastodon/117625790631441803"},
		{"Instagram", "instagram-post", "", "https://www.instagram.com/p/fA9uwTtkSN/"},
		{"LinkedIn", "linkedin-post", "", "https://www.linkedin.com/feed/update/urn:li:activity:7062468048728842240"},
		{"TikTok", "tiktok-post", "", "https://www.tiktok.com/@scout2015/video/6718335390845095173"},
	}
}

func TestSocialPostFormsAndHistory(t *testing.T) {
	for _, test := range append(socialPostCases(), additionalSocialPostCases()...) {
		for _, hx := range []bool{false, true} {
			t.Run(test.name+map[bool]string{false: "/ordinary", true: "/htmx"}[hx], func(t *testing.T) {
				h := registeredBrowserHarness(t)
				h.login(t)
				image := mediaUpload(t, h.blog, "Social screenshot").ID
				input := writing.JSON(components.SocialPost{URL: test.url, Description: "Keep this context.", ImageID: image})
				fields := url.Values{"title": {""}, "slug": {"social-review"}, "socialPost": {input}, "componentOrder": {writing.JSON([]string{"social-post"})}}
				response := h.request("POST", "/post", fields, hx)
				requireStatus(t, response, http.StatusUnprocessableEntity)
				if !hx && !strings.Contains(html.UnescapeString(response.Body.String()), input) {
					t.Fatal("rejected Save lost the component")
				}
				fields.Set("title", "Social review")
				status := http.StatusSeeOther
				if hx {
					status = http.StatusOK
				}
				requireStatus(t, h.request("POST", "/post", fields, hx), status)
				post, err := h.blog.posts.GetBySlug(t.Context(), "social-review", true)
				if err != nil {
					t.Fatal(err)
				}
				publicImage := func() int {
					w := httptest.NewRecorder()
					h.app.Handler.ServeHTTP(w, httptest.NewRequest("GET", "https://blog.example/images/"+image, nil))
					return w.Code
				}
				if publicImage() != http.StatusNotFound {
					t.Fatal("draft screenshot became public")
				}
				versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
				if err != nil || len(versions) != 1 {
					t.Fatal("missing revision", versions, err)
				}
				original, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, versions[0].ID)
				if err != nil {
					t.Fatal(err)
				}
				post, err = setPostPublication(h.blog.posts, t.Context(), post.ID, true)
				if err != nil || publicImage() != http.StatusOK {
					t.Fatal("published screenshot unavailable", err)
				}
				post.Markdown, post.Draft = "Component removed", true
				post, err = savePostFixture(h.blog.posts, t.Context(), post)
				if err != nil {
					t.Fatal(err)
				}
				usage, err := h.blog.mediaReferences.ReferencedMedia(t.Context(), image)
				if err != nil || publicImage() != http.StatusNotFound || usage[image].Current || len(usage[image].History) == 0 {
					t.Fatal("removed screenshot must remain private in history", usage, err)
				}
				if err := h.blog.restoreRevisionContent(adminWritingContext(t.Context()), "post", post.ID, post.Version, original); err != nil {
					t.Fatal(err)
				}
				restored, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
				if err != nil || restored.Markdown != original.Markdown {
					t.Fatal("restoration lost component data", restored, err)
				}
			})
		}
	}
}

func TestSocialPostPermissions(t *testing.T) {
	for _, test := range append(socialPostCases(), additionalSocialPostCases()...) {
		t.Run(test.name, func(t *testing.T) {
			h := usersHarness(t)
			admin, err := h.app.Accounts.GetByEmail(t.Context(), "trentnix@gmail.com")
			if err != nil {
				t.Fatal(err)
			}
			poster := registeredPoster(t, h)
			image := mediaUpload(t, h.blog, "Private social screenshot").ID
			if err := h.blog.mediaMetadata.RememberMedia(t.Context(), image, mediaMetadata{Filename: "private.png", UploadedBy: admin.ID}); err != nil {
				t.Fatal(err)
			}
			fields := url.Values{"title": {"Poster social post"}, "socialPost": {writing.JSON(components.SocialPost{URL: test.url, ImageID: image})}, "componentOrder": {writing.JSON([]string{"social-post"})}}
			for _, hx := range []bool{false, true} {
				requireStatus(t, h.request("POST", "/post", fields, hx), http.StatusUnprocessableEntity)
			}
			ownImage := mediaUpload(t, h.blog, "Poster social screenshot").ID
			if err := h.blog.mediaMetadata.RememberMedia(t.Context(), ownImage, mediaMetadata{Filename: "own.png", UploadedBy: poster.ID}); err != nil {
				t.Fatal(err)
			}
			fields.Set("socialPost", writing.JSON(components.SocialPost{URL: test.url, ImageID: ownImage}))
			requireStatus(t, h.request("POST", "/post", fields, false), http.StatusSeeOther)
			post, err := h.blog.posts.GetBySlug(t.Context(), "poster-social-post", true)
			if err != nil || post.AuthorID != poster.ID {
				t.Fatal("poster could not save their own component", post, err)
			}
		})
	}
}

func TestLegacySocialPostEditor(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	cases := legacySocialPostCases()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			source, err := components.Join("Keep this writing.", components.Input{
				test.field:       writing.JSON(components.SocialPost{URL: test.url, Description: "Keep this context."}),
				"componentOrder": writing.JSON([]string{test.kind}),
			})
			if err != nil {
				t.Fatal(err)
			}
			post, err := h.blog.persistPost(t.Context(), Post{Title: "Legacy " + test.name, Markdown: source, Draft: true})
			if err != nil {
				t.Fatal(err)
			}
			response := h.request("GET", "/post/update/"+post.ID, nil, false)
			requireStatus(t, response, http.StatusOK)
			body := response.Body.String()
			if strings.Count(body, `data-component-add="social-post"`) != 1 {
				t.Fatal("the picker must offer one Social post option")
			}
			for _, legacy := range cases {
				if strings.Contains(body, `data-component-add="`+legacy.kind+`"`) {
					t.Fatal("the picker must not offer a provider-specific component")
				}
			}
			// A saved provider-specific component can now change platforms without
			// changing its envelope key or losing context and revision history.
			changedURL, platform := "https://www.threads.com/@example/post/C1234567890", "Threads"
			if test.kind == "threads-post" {
				changedURL, platform = "https://x.com/user/status/123", "X"
			}
			fields := url.Values{
				"title": {post.Title}, "slug": {post.Slug}, "content": {"Keep this writing."}, "version": {strconv.FormatInt(post.Version, 10)},
				test.field:       {writing.JSON(components.SocialPost{URL: changedURL, Description: "Keep this context."})},
				"componentOrder": {writing.JSON([]string{test.kind})},
			}
			requireStatus(t, h.request("POST", "/post/"+post.ID, fields, true), http.StatusOK)
			saved, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			_, doc, err := components.Split(saved.Markdown)
			if err != nil || !slices.Equal(doc.Order(), []string{test.kind}) {
				t.Fatal("the existing stored kind must remain supported", doc, err)
			}
			value := doc.Components[0].Content.(*components.SocialPost)
			if value.URL != changedURL || value.Description != "Keep this context." || saved.Version <= post.Version {
				t.Fatal("changing platforms lost content or history", saved, value)
			}
			reader, err := components.Render(saved.Markdown)
			if err != nil || !strings.Contains(string(reader), "Open on "+platform) {
				t.Fatal("legacy storage must render the newly detected platform", reader, err)
			}
		})
	}
}

func TestSocialPostChoicesCoexist(t *testing.T) {
	cases := legacySocialPostCases()
	for _, hx := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "htmx"}[hx], func(t *testing.T) {
			h := registeredBrowserHarness(t)
			h.login(t)
			for _, test := range cases {
				t.Run(test.name, func(t *testing.T) {
					canonical := writing.JSON(components.SocialPost{URL: "https://www.threads.com/@example/post/C1234567890", Description: "Replacement context."})
					legacy := writing.JSON(components.SocialPost{URL: test.url, Description: "Original context."})
					slug := "social-choices-" + test.kind
					fields := url.Values{"title": {"Keep both inputs"}, "slug": {slug}, "content": {"Keep this writing."}, "socialPost": {canonical}, test.field: {legacy}, "componentOrder": {writing.JSON([]string{test.kind, "social-post"})}}
					status := http.StatusSeeOther
					if hx {
						status = http.StatusOK
					}
					requireStatus(t, h.request("POST", "/post", fields, hx), status)
					saved, err := h.blog.posts.GetBySlug(t.Context(), slug, true)
					if err != nil {
						t.Fatal(err)
					}
					_, doc, err := components.Split(saved.Markdown)
					if err != nil || !slices.Equal(doc.Order(), []string{test.kind, "social-post"}) ||
						doc.Components[0].Content.EditorSource() != legacy || doc.Components[1].Content.EditorSource() != canonical {
						t.Fatal("both original and unified instances must save intact", saved, err)
					}
				})
			}
		})
	}
}

func TestSocialPostPreview(t *testing.T) {
	for _, hx := range []bool{false, true} {
		h := registeredBrowserHarness(t)
		input := components.SocialPost{URL: "https://x.com/user/status/123", Description: "Context <script> & text", ImageID: strings.Repeat("b", 64) + ".png"}
		fields := url.Values{"socialPost": {writing.JSON(input)}}
		signedOut := h.request("POST", "/post/social-preview", fields, hx)
		if hx {
			requireStatus(t, signedOut, http.StatusUnauthorized)
			if !strings.Contains(signedOut.Body.String(), `data-social-post-preview-feedback`) ||
				!strings.Contains(signedOut.Body.String(), `data-editor-feedback-sign-in href="/login" target="_blank"`) ||
				signedOut.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("signed-out preview must offer sign-in without replacing the draft", signedOut.Body.String())
			}
		} else {
			requireStatus(t, signedOut, http.StatusForbidden)
		}
		h.login(t)
		cases := append(socialPostCases(), additionalSocialPostCases()...)
		cases = append(cases, socialPostCase{url: input.URL})
		for _, sample := range cases {
			input.URL = sample.url
			fields.Set("socialPost", writing.JSON(input))
			response := h.request("POST", "/post/social-preview", fields, hx)
			requireStatus(t, response, http.StatusOK)
			source, err := components.Join("", components.Input{"socialPost": writing.JSON(input), "componentOrder": `["social-post"]`})
			if err != nil {
				t.Fatal(err)
			}
			published, err := components.Render(source)
			if err != nil || response.Body.String() != string(published) {
				t.Fatal("the editor must use the published renderer", response.Body.String(), err)
			}
			if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "text/html; charset=utf-8" || strings.Contains(response.Body.String(), "<script>") {
				t.Fatal("preview output must remain safe and private", response.Header(), response.Body.String())
			}
		}
		posts, err := h.blog.posts.ListMetadata(t.Context())
		if err != nil || len(posts) != 0 {
			t.Fatal("previewing must not create a post", posts, err)
		}
		for _, invalid := range []string{"", "null", "{}", `{"url":"javascript:alert(1)"}`, `{"url":"https://example.test/post/123"}`, `{"url":"https://localhost/@user/123"}`, `{"url":"https://x.com/user/status/123","imageID":"../../private"}`} {
			fields.Set("socialPost", invalid)
			requireStatus(t, h.request("POST", "/post/social-preview", fields, hx), http.StatusUnprocessableEntity)
		}
		fields.Set("socialPost", strings.Repeat("x", 8*1024+1))
		requireStatus(t, h.request("POST", "/post/social-preview", fields, hx), http.StatusRequestEntityTooLarge)
		fields.Set("socialPost", strings.Repeat("x", 32*1024))
		requireStatus(t, h.request("POST", "/post/social-preview", fields, hx), http.StatusRequestEntityTooLarge)
		fields.Set("socialPost", writing.JSON(input))
		request := httptest.NewRequest("POST", "https://blog.example/post/social-preview", strings.NewReader(fields.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "https://attacker.test")
		for _, cookie := range h.cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		h.app.Handler.ServeHTTP(response, request)
		requireStatus(t, response, http.StatusForbidden)
	}
}

func TestPosterSocialPostPreview(t *testing.T) {
	h := posterUploadBrowserHarness(t)
	h.login(t)
	fields := url.Values{"socialPost": {`{"url":"https://x.com/user/status/123"}`}}
	requireStatus(t, h.request("POST", "/post/social-preview", fields, false), http.StatusOK)
}
