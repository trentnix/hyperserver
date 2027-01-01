package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestAdditionalSocialPostURLs(t *testing.T) {
	for _, test := range []struct{ raw, want string }{
		{"http://old.reddit.com/r/golang/comments/abc123/a_post/def456/?tracking=1", "https://www.reddit.com/r/golang/comments/abc123/a_post/def456/"},
		{"https://www.reddit.com/r/reddit/comments/135shj5/こんにちは/", "https://www.reddit.com/r/reddit/comments/135shj5/%E3%81%93%E3%82%93%E3%81%AB%E3%81%A1%E3%81%AF/"},
		{"https://reddit.com/r/reddit/comments/135shj5/%E3%81%93%E3%82%93%E3%81%AB%E3%81%A1%E3%81%AF/abc123/?tracking=1", "https://www.reddit.com/r/reddit/comments/135shj5/%E3%81%93%E3%82%93%E3%81%AB%E3%81%A1%E3%81%AF/abc123/"},
		{"https://reddit.com/r/reddit/comments/135shj5/café_世界/", "https://www.reddit.com/r/reddit/comments/135shj5/cafe%CC%81_%E4%B8%96%E7%95%8C/"},
		{"https://instagram.com/reel/Ab_cd-123/?igsh=123", "https://www.instagram.com/reel/Ab_cd-123/"},
		{"https://linkedin.com/posts/a-person_a-post-activity-123456789-abCD/?tracking=1", "https://www.linkedin.com/feed/update/urn:li:activity:123456789"},
		{"https://www.linkedin.com/feed/update/urn:li:ugcPost:123456789/", "https://www.linkedin.com/feed/update/urn:li:ugcPost:123456789"},
		{"https://m.tiktok.com/@user.name/photo/123456789?lang=en", "https://www.tiktok.com/@user.name/photo/123456789"},
		{"https://MASTODON.SOCIAL/users/Mastodon/statuses/123456789?tracking=1", "https://mastodon.social/@Mastodon/123456789"},
	} {
		provider, err := socialPostProvider(test.raw)
		if err != nil {
			t.Fatal(test.raw, err)
		}
		got, err := provider.postURL(test.raw)
		if err != nil || got != test.want {
			t.Fatalf("%s: got %q, %v, want %q", test.raw, got, err, test.want)
		}
	}
	for _, raw := range []string{
		"https://reddit.com/r/golang", "https://reddit.com/r/golang/s/abc", "https://reddit.com/login",
		"https://reddit.com/r/golang/comments/abc123/title%2Fdef456", "https://reddit.com/r%2Fgolang/comments/abc123/title",
		"https://reddit.com/r/golang/comments/abc123/..", "https://reddit.com/r/golang/comments/abc123/%FF",
		"https://instagram.com/username", "https://instagram.com/stories/user/123", "https://instagram.com/p/abcdef/embed/",
		"https://linkedin.com/in/person", "https://linkedin.com/company/example", "https://linkedin.com/feed/update/urn:li:activity:bad",
		"https://tiktok.com/@user", "https://vm.tiktok.com/abc123", "https://tiktok.com/player/v1/123",
		"https://127.0.0.1/@user/123", "https://[::1]/@user/123", "https://localhost/@user/123", "https://example.local/@user/123",
		"https://127.1/@user/123", "https://0x7f.0.0.1/@user/123",
		"https://evil.test/@user/123", "https://instance.invalid/@user/123", "http://mastodon.social/@user/123",
		"https://mastodon.social/@user/123/embed", "https://mastodon.social/@user%2F123", "https://mastodon.social:8443/@user/123",
	} {
		if _, err := socialPostProvider(raw); err == nil {
			t.Fatal("unsupported or unsafe URL accepted", raw)
		}
	}
	for _, test := range additionalSocialPostCases() {
		for _, raw := range []string{"https://user@" + strings.TrimPrefix(test.url, "https://"), test.url + "%2Fscript"} {
			if _, err := socialPostProvider(raw); err == nil {
				t.Fatal("unsafe URL accepted", raw)
			}
		}
		value := SocialPost{URL: test.url, Description: "Context <script> & text", ImageID: strings.Repeat("b", 64) + ".png"}
		source, err := Join("Body", Input{"socialPost": writing.JSON(value), "componentOrder": `["social-post"]`})
		if err != nil {
			t.Fatal(err)
		}
		feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example"})
		if err != nil || !strings.Contains(string(feed), html.EscapeString(test.url)) || !strings.Contains(string(feed), "Context &lt;script&gt; &amp; text") || !strings.Contains(string(feed), "https://blog.example/images/") || strings.Contains(string(feed), "<iframe") || strings.Contains(string(feed), "<button") {
			t.Fatal("static output lost context or exposed reader controls", feed, err)
		}
	}
}

func TestSocialPostURLs(t *testing.T) {
	for _, test := range []struct {
		provider  socialProvider
		raw, want string
	}{
		{blueskyProvider(), "https://bsky.app/profile/example.bsky.social/post/3kabc12345678?tracking=1#text", "https://bsky.app/profile/example.bsky.social/post/3kabc12345678"},
		{blueskyProvider(), "https://bsky.app/profile/did:plc:z72i7hdynmk6r22z27h6tvur/post/3kabc12345678/", "https://bsky.app/profile/did:plc:z72i7hdynmk6r22z27h6tvur/post/3kabc12345678"},
		{threadsProvider(), "http://threads.net/@user.name/post/Ab_cd-123/?x=1", "https://www.threads.com/@user.name/post/Ab_cd-123"},
		{threadsProvider(), "https://threads.com/t/Ab_cd-123?x=1", "https://www.threads.com/t/Ab_cd-123"},
		{facebookProvider(), "https://m.facebook.com/example/posts/pfbid0Abc123?mibextid=tracking", "https://www.facebook.com/example/posts/pfbid0Abc123"},
		{facebookProvider(), "https://www.facebook.com/story.php?story_fbid=123&id=456&tracking=1", "https://www.facebook.com/permalink.php?id=456&story_fbid=123"},
	} {
		got, err := test.provider.postURL(test.raw)
		if err != nil || got != test.want {
			t.Fatalf("%s: got %q, %v, want %q", test.raw, got, err, test.want)
		}
	}
	for _, test := range socialPostCases() {
		t.Run(test.provider.Name, func(t *testing.T) {
			for _, raw := range []string{"", "javascript:alert(1)", "https://example.test/post/123", strings.Replace(test.url, "https://", "https://user@", 1), strings.Replace(test.url, "/post", ":8443/post", 1), test.url + "/embed/", test.url + "%2Fscript", strings.Repeat("a", 2049)} {
				if _, err := test.provider.postURL(raw); err == nil {
					t.Fatal("invalid post URL accepted", raw)
				}
			}
		})
	}
	for _, raw := range []string{"https://www.facebook.com/plugins/post.php?href=https://evil.test", "https://facebook.com/share/p/123", "https://facebook.com/permalink.php?story_fbid=123&id=456&id=789", "https://facebook.com/example/posts/javascript:alert(1)", "https://facebook.com/profile.php?id=123"} {
		if _, err := facebookProvider().postURL(raw); err == nil {
			t.Fatal("unsupported Facebook URL accepted", raw)
		}
	}
}

func TestSocialPostComponents(t *testing.T) {
	input := Input{"xPost": `{"url":"https://x.com/user/status/123"}`}
	order := []string{"x-post"}
	for _, test := range socialPostCases() {
		value := SocialPost{URL: test.url + "?tracking=1", Description: "A <script>post</script> & context.\nMore context.", ImageID: strings.Repeat("b", 64) + ".png"}
		input[test.provider.Field] = writing.JSON(value)
		order = append(order, test.provider.Kind)
		for _, raw := range []string{"null", "{}", `{"url":""}`, `{"url":false}`, writing.JSON(SocialPost{URL: test.url, Description: strings.Repeat("界", 1001)}), writing.JSON(SocialPost{URL: test.url, ImageID: "https://evil.test/image.png"}), writing.JSON(value) + " {}", strings.TrimSuffix(writing.JSON(value), "}") + `,"html"
 "errors":"<script>"}`} {
			if _, err := parseSocialPost(raw); err == nil {
				t.Fatal("invalid component accepted", test.provider.Name, raw)
			}
		}
	}
	input["componentOrder"] = writing.JSON(order)
	source, err := Join("Body", input)
	if err != nil {
		t.Fatal(err)
	}
	body, components, err := Split(source)
	if err != nil || body != "Body" || !slices.Equal(components.Order(), order) {
		t.Fatal("component order did not round trip", body, components, err)
	}
	reader, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	for i, test := range socialPostCases() {
		if components.Components[i+1].Content.EditorSource() != input[test.provider.Field] {
			t.Fatal("saved source changed", test.provider.Name)
		}
		for _, want := range []string{`data-social-provider="` + test.provider.Kind + `"`, `data-social-post="` + html.EscapeString(test.url) + `"`, "Open on " + test.provider.Name, "A &lt;script&gt;post&lt;/script&gt; &amp; context."} {
			if !strings.Contains(string(reader), want) {
				t.Fatal("missing safe reader output", want, reader)
			}
		}
	}
	feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example"})
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"<iframe", "<button", "data-social-post=", "<script"} {
		if strings.Contains(string(feed), forbidden) {
			t.Fatal("interactive content leaked into a static view", forbidden, feed)
		}
	}
	if !strings.Contains(string(feed), `https://blog.example/images/`) || !strings.Contains(SearchText(source), "More context.") || strings.Contains(SearchText(source), "blueskyPost") {
		t.Fatal("static media or authored search text missing", feed, SearchText(source))
	}
	refs, err := MediaReferences(source, "/post/s/social", "")
	if err != nil || !slices.Contains(refs, "/images/"+strings.Repeat("b", 64)+".png") {
		t.Fatal("fallback image reference missing", refs, err)
	}
}

func TestUnifiedSocialPost(t *testing.T) {
	cases := append(append(socialPostCases(), additionalSocialPostCases()...), struct {
		provider socialProvider
		url      string
	}{xProvider(), "https://twitter.com/user/status/123?s=20"})
	for _, test := range cases {
		t.Run(test.provider.Name, func(t *testing.T) {
			value := SocialPost{URL: test.url, Description: "Keep this context.", ImageID: strings.Repeat("b", 64) + ".png"}
			input := Input{"socialPost": writing.JSON(value), "componentOrder": `["social-post"]`}
			source, err := Join("Body", input)
			if err != nil {
				t.Fatal(err)
			}
			_, components, err := Split(source)
			if err != nil || !slices.Equal(components.Order(), []string{"social-post"}) {
				t.Fatal("all platforms must use the same component", components, err)
			}
			post := components.Components[0].Content.(*SocialPost)
			if post.provider.Kind != test.provider.Kind || post.EditorSource() != input["socialPost"] {
				t.Fatal("the URL must determine the provider without changing authored input", post)
			}
			reader, err := Render(source)
			if err != nil || !strings.Contains(string(reader), "Open on "+test.provider.Name) {
				t.Fatal("the URL must choose the correct reader", reader, err)
			}
			page := NewEditorForm(source, nil)
			if page.Fields["socialPost"] != input["socialPost"] {
				t.Fatal("reopening lost the unified source")
			}
		})
	}
	for _, source := range []string{
		`{"url":"https://example.test/post/123"}`,
		`{"url":"https://x.com/user/status/123","provider":"facebook-post"}`,
		`{"url":"https://bsky.app/profile/user.bsky.social"}`,
		`{"url":"https://www.threads.com/@example/post/C1234567890","html"
 "errors":"<script>"}`,
	} {
		if _, err := parseSocialPost(source); err == nil {
			t.Fatal("invalid unified social post accepted", source)
		}
	}
}

func socialPostCases() []struct {
	provider socialProvider
	url      string
} {
	return []struct {
		provider socialProvider
		url      string
	}{
		{blueskyProvider(), "https://bsky.app/profile/example.bsky.social/post/3kabc12345678"},
		{threadsProvider(), "https://www.threads.com/@example/post/C1234567890"},
		{facebookProvider(), "https://www.facebook.com/example/posts/123456789"},
	}
}

func additionalSocialPostCases() []struct {
	provider socialProvider
	url      string
} {
	return []struct {
		provider socialProvider
		url      string
	}{
		{socialProvider{Kind: "reddit-post", Name: "Reddit"}, "https://www.reddit.com/r/reddit/comments/135shj5/making_it_easier_to_share/"},
		{socialProvider{Kind: "mastodon-post", Name: "Mastodon"}, "https://mastodon.social/@Mastodon/117625790631441803"},
		{socialProvider{Kind: "instagram-post", Name: "Instagram"}, "https://www.instagram.com/p/fA9uwTtkSN/"},
		{socialProvider{Kind: "linkedin-post", Name: "LinkedIn"}, "https://www.linkedin.com/feed/update/urn:li:activity:7062468048728842240"},
		{socialProvider{Kind: "tiktok-post", Name: "TikTok"}, "https://www.tiktok.com/@scout2015/video/6718335390845095173"},
	}
}

func TestRedditUnicodeRoundTrip(t *testing.T) {
	value := SocialPost{URL: "https://www.reddit.com/r/reddit/comments/135shj5/こんにちは/", Description: "Unicode title"}
	source, err := Join("Body", Input{"socialPost": writing.JSON(value), "componentOrder": `["social-post"]`})
	if err != nil {
		t.Fatal(err)
	}
	_, components, err := Split(source)
	if err != nil || components.Components[0].Content.EditorSource() != writing.JSON(value) {
		t.Fatal("the authored URL must remain unchanged", components, err)
	}
	want := "https://www.reddit.com/r/reddit/comments/135shj5/%E3%81%93%E3%82%93%E3%81%AB%E3%81%A1%E3%81%AF/"
	reader, err := Render(source)
	if err != nil || !strings.Contains(string(reader), `data-social-post="`+want+`"`) || !strings.Contains(string(reader), `href="`+want+`"`) {
		t.Fatal("the reader must use an escaped post URL", reader, err)
	}
	feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example"})
	if err != nil || !strings.Contains(string(feed), `href="`+want+`"`) || strings.Contains(string(feed), "data-social-post=") {
		t.Fatal("the feed must retain an ordinary escaped viewing link", feed, err)
	}
}
