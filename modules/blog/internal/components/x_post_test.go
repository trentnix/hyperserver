package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestXPostURLs(t *testing.T) {
	for _, raw := range []string{
		"https://x.com/TwitterDev/status/560070183650213889",
		"https://www.twitter.com/user/status/560070183650213889?s=20&t=tracking",
		"http://mobile.twitter.com/user/status/560070183650213889/",
		"https://x.com/i/web/status/560070183650213889",
		"https://x.com/i/status/560070183650213889",
		"https://x.com/user/status/560070183650213889/photo/1",
		"https://x.com/user/status/560070183650213889/video/1",
	} {
		if id, err := xPostURL(raw); err != nil || id != "560070183650213889" {
			t.Errorf("share URL %q: id=%q err=%v", raw, id, err)
		}
	}
	for _, raw := range []string{
		"javascript:alert(1)", "https://x.com.evil.test/user/status/123", "https://evil.test/x.com/user/status/123",
		"https://user@x.com/user/status/123", "https://x.com:8443/user/status/123", "https://x.com/user",
		"https://x.com/user/status/0", "https://x.com/user/status/01", "https://x.com/user/status/-1",
		"https://x.com/user/status/123456789012345678901", "https://x.com/user/status/1e9",
		"https://x.com/user/status/%31", "https://x.com/user/status/123/extra", "https://x.com/user/status/123/photo/0",
		"https://x.com/user/status/123/video/99", "https://x.com//user/status/123", "https://x.com/user/status/123//",
		"https://x.com/username_is_too_long/status/123", "https://x.com/user/status/123/<script>",
		"https://x.com/user/status/123\\@evil.test", "https://x.com/intent/post?text=hello",
	} {
		if _, err := xPostURL(raw); err == nil {
			t.Errorf("accepted invalid post URL %q", raw)
		}
	}
}

func TestXPostComponent(t *testing.T) {
	post := SocialPost{URL: "https://twitter.com/user/status/560070183650213889?s=20", Description: "A <script>description</script> & context.\nMore context.", ImageID: strings.Repeat("b", 64) + ".png"}
	source, err := Join("Body", Input{"xPost": writing.JSON(post), "video": `{"url":"https://youtu.be/M7lc1UVf-VE"}`, "audio": writing.JSON(Audio{ID: strings.Repeat("a", 64) + ".mp3", Size: 1, Title: "A saved recording"}), "componentOrder": `["x-post","video","audio"]`})
	if err != nil {
		t.Fatal(err)
	}
	body, components, err := Split(source)
	if err != nil || body != "Body" || len(components.Components) != 3 || components.Components[0].Type != "x-post" || components.Components[0].Content.EditorSource() != writing.JSON(post) {
		t.Fatal("X post did not round trip in its chosen order", components, err)
	}
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{html.EscapeString(post.Description), `data-x-post="560070183650213889"`, `href="https://x.com/i/web/status/560070183650213889"`, `hx-boost="false"`, `data-x-post-fallback`, `src="/images/` + post.ImageID + `?variant=display"`} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("missing %q in %s", want, rendered)
		}
	}
	if strings.Contains(string(rendered), "<script>") || strings.Contains(string(rendered), "platform.twitter.com") || strings.Index(string(rendered), "x-post-component") > strings.Index(string(rendered), "video-component") {
		t.Fatal("unsafe rendering or incorrect order", rendered)
	}
	feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example"})
	if err != nil || !strings.Contains(string(feed), "Open on X") || !strings.Contains(string(feed), html.EscapeString(post.Description)) || !strings.Contains(string(feed), "Open on YouTube") || !strings.Contains(string(feed), "https://blog.example/images/"+post.ImageID) {
		t.Fatal("feed lost fallback content or the following component", feed, err)
	}
	for _, interactive := range []string{"Load X post", "Loading connects", "data-reader-only", "<button", "<iframe", "<audio", "</audio>"} {
		if strings.Contains(string(feed), interactive) {
			t.Fatal("reader controls leaked into the feed", interactive, feed)
		}
	}
	search := SearchText(source)
	if !strings.Contains(search, post.Description) || strings.Contains(search, "560070183650213889") || strings.Contains(search, "xPost") {
		t.Fatal("search must use authored text", search)
	}
	refs, err := MediaReferences(source, "/post/s/x-post", "")
	if err != nil || len(refs) != 2 || !slices.Contains(refs, "/files/"+strings.Repeat("a", 64)+".mp3") || !slices.Contains(refs, "/images/"+post.ImageID) {
		t.Fatal("mixed components must retain local audio and fallback image references", refs, err)
	}
	for _, raw := range []string{`null`, `{}`, `{"url":""}`, `{"url":"https://x.com/user/status/123","html":"bad"}`, `{"url":"https://x.com/user/status/123"} {}`, writing.JSON(SocialPost{URL: post.URL, Description: strings.Repeat("a", 1001)}), writing.JSON(SocialPost{URL: post.URL, ImageID: "https://example.test/screenshot.png"}), writing.JSON(SocialPost{ImageID: post.ImageID})} {
		if _, err := Join("Body", Input{"xPost": raw}); err == nil {
			t.Fatal("invalid component accepted", raw)
		}
	}
	withoutImage, err := parseSocialPost(`{"url":"https://x.com/user/status/123"}`)
	if err != nil || len(withoutImage.Media()) != 0 {
		t.Fatal("existing X posts must work without a fallback image", withoutImage, err)
	}
}
