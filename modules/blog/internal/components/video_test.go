package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestVideoURLs(t *testing.T) {
	for _, tc := range []struct {
		url, provider, id, hash string
		start                   int
	}{
		{"https://www.youtube.com/watch?v=M7lc1UVf-VE", "YouTube", "M7lc1UVf-VE", "", 0},
		{"https://youtu.be/M7lc1UVf-VE?si=tracking&t=1m30s", "YouTube", "M7lc1UVf-VE", "", 90},
		{"HTTP://m.youtube.com/shorts/M7lc1UVf-VE", "YouTube", "M7lc1UVf-VE", "", 0},
		{"https://youtube.com/live/M7lc1UVf-VE", "YouTube", "M7lc1UVf-VE", "", 0},
		{"https://www.youtube-nocookie.com/embed/M7lc1UVf-VE?start=90&autoplay=0", "YouTube", "M7lc1UVf-VE", "", 90},
		{"https://vimeo.com/76979871", "Vimeo", "76979871", "", 0},
		{"https://www.vimeo.com/123456789/5e2d1c1e6d#t=1m30s", "Vimeo", "123456789", "5e2d1c1e6d", 90},
		{"https://player.vimeo.com/video/123456789?h=5e2d1c1e6d#t=90s", "Vimeo", "123456789", "5e2d1c1e6d", 90},
	} {
		t.Run(tc.url, func(t *testing.T) {
			source, err := ParseVideoURL(tc.url)
			if err != nil || source.Provider != tc.provider || source.ID != tc.id || source.Hash != tc.hash || source.Start != tc.start {
				t.Fatal("incorrect provider or video details", source, err)
			}
			for _, normalized := range []string{source.ViewingURL(), source.embedURL()} {
				roundTrip, err := ParseVideoURL(normalized)
				if err != nil || roundTrip != source {
					t.Fatal("canonical URLs must preserve the video and unlisted hash", normalized, roundTrip, err)
				}
			}
			if strings.Contains(source.embedURL(), "tracking") || strings.Contains(source.ViewingURL(), "tracking") {
				t.Fatal("tracking parameters reached the player")
			}
		})
	}
	for _, raw := range []string{
		"javascript:alert(1)", "https://youtube.com.attacker.test/watch?v=M7lc1UVf-VE", "https://attacker.test/youtube.com/M7lc1UVf-VE",
		"https://user@youtube.com/watch?v=M7lc1UVf-VE", "https://youtube.com:8443/watch?v=M7lc1UVf-VE", "https://youtube.com/playlist?list=bad",
		"https://youtube.com/watch?v=short", "https://youtube.com/watch?v=M7lc1UVf-VE&v=differentID", "https://youtu.be/M7lc1UVf-VE/extra",
		"https://youtube.com/embed/%4D7lc1UVf-VE", "https://youtu.be/M7lc1UVf-VE?t=-1", "https://youtu.be/M7lc1UVf-VE?t=0.5s",
		"https://youtu.be/M7lc1UVf-VE?t=9999999999999999999999", "https://youtu.be/M7lc1UVf-VE?t=1000h", "https://vimeo.com/not-a-video",
		"https://vimeo.com/0", "https://vimeo.com/123/invalid-hash", "https://player.vimeo.com/video/123?h=one&h=two",
		"https://vimeo.com/123/one?h=two", "https://player.vimeo.com/123", "https://vimeo.com/123/one/extra",
		"https://x.com/user/status/123", "https://www.youtube.com\\@attacker.test/watch?v=M7lc1UVf-VE",
	} {
		if _, err := ParseVideoURL(raw); err == nil {
			t.Errorf("accepted unsupported video URL %q", raw)
		}
	}
}

func TestVideoComponent(t *testing.T) {
	video := Video{URL: "https://vimeo.com/76979871#t=1m30s", Title: `A <script>title</script>`, Caption: "A caption with <markup> & quotes.\nAnother line."}
	link := Link{URL: "https://example.test/article", Title: "Related link"}
	source, err := Join("Body", Input{"video": writing.JSON(video), "link": writing.JSON(link), "componentOrder": `["video","link-preview"]`})
	if err != nil {
		t.Fatal(err)
	}
	body, doc, err := Split(source)
	if err != nil || body != "Body" || !slices.Equal(doc.Order(), []string{"video", "link-preview"}) {
		t.Fatal("video did not round trip", doc, err)
	}
	requireContent(t, doc, "video", &video)
	requireContent(t, doc, "link-preview", &link)
	if got := NewEditorForm(source, nil).Fields["video"]; got != writing.JSON(video) {
		t.Fatal("editor lost saved video details", got)
	}
	rendered, err := Render(source)
	if err != nil || strings.Contains(string(rendered), "<script>") || !strings.Contains(string(rendered), "<iframe") || !strings.Contains(string(rendered), html.EscapeString(video.Title)) || !strings.Contains(string(rendered), html.EscapeString(video.Caption)) || strings.Index(string(rendered), `class="video-component"`) > strings.Index(string(rendered), `class="link-preview"`) {
		t.Fatal("unsafe or incorrect video rendering", rendered, err)
	}
	if !strings.Contains(string(rendered), `src="https://player.vimeo.com/video/76979871?autoplay=0&amp;dnt=1#t=90s"`) || strings.Contains(string(rendered), `href="https://vimeo.com/`) {
		t.Fatal("the player must use a normalized URL without a redundant viewing link", rendered)
	}
	for _, want := range []string{`loading="lazy"`, `referrerpolicy="strict-origin"`, `allow="encrypted-media; fullscreen; picture-in-picture"`} {
		if !strings.Contains(string(rendered), want) {
			t.Fatal("player preview is missing its loading, referrer, or fullscreen settings", want)
		}
	}
	if strings.Contains(string(rendered), "allowfullscreen") {
		t.Fatal("fullscreen permission must not be declared twice", rendered)
	}
	if strings.Contains(string(rendered), "autoplay=1") || strings.Contains(string(rendered), "<button") {
		t.Fatal("the provider preview must appear without an extra play button or autoplay", rendered)
	}
	refs, err := MediaReferences(source, "/post/s/video", "")
	if err != nil || len(refs) != 0 {
		t.Fatal("remote videos must not invent local file references", refs, err)
	}
	feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/video"})
	if err != nil || !strings.Contains(string(feed), "Open on Vimeo") || !strings.Contains(string(feed), "Another line.") || strings.Contains(string(feed), "<iframe") {
		t.Fatal("feeds need a useful title, link, and caption without a player", feed, err)
	}
	search := SearchText(source)
	if !strings.Contains(search, video.Title) || !strings.Contains(search, video.Caption) || strings.Contains(search, "76979871") || strings.Contains(search, `"video"`) {
		t.Fatal("search must index video text instead of serialized data", search)
	}
	for _, raw := range []string{`null`, `{"url":"","title":"Video"}`, `{"url":"https://youtu.be/M7lc1UVf-VE","title":"Video","iframe":"bad"}`, `{"url":"https://youtu.be/M7lc1UVf-VE","title":"Video"} {}`} {
		if _, err := Join("Body", Input{"video": raw}); err == nil {
			t.Fatal("invalid video accepted", raw)
		}
	}
	for _, raw := range []string{
		`{"version":2,"components":[{"type":"video"}]}`,
		`{"version":2,"components":[{"type":"link-preview","link":{"url":"https://example.test/","title":"Link"},"video":{"url":"https://youtu.be/M7lc1UVf-VE","title":"Video"}}]}`,
		`{"version":2,"components":[{"type":"video","video":{"url":"https://youtu.be/M7lc1UVf-VE","title":"Video"}},{"type":"video","video":{"url":"https://youtu.be/M7lc1UVf-VE","title":"Video"}}]}`,
	} {
		if _, err := defaultCatalog.parse(raw); err == nil {
			t.Fatal("mixed or repeated components accepted", raw)
		}
	}
}

func TestVideoOptionalTitle(t *testing.T) {
	for _, video := range []Video{
		{URL: "https://youtu.be/M7lc1UVf-VE"},
		{URL: "https://vimeo.com/76979871", Title: " \t\n"},
	} {
		source, err := Join("", Input{"video": writing.JSON(video)})
		if err != nil {
			t.Fatal("a video URL must be sufficient without a title or caption", err)
		}
		_, doc, err := Split(source)
		if err != nil {
			t.Fatal("an untitled video must round trip without adding a stored title", doc, err)
		}
		requireContent(t, doc, "video", &video)
		provider, _ := ParseVideoURL(video.URL)
		rendered, err := Render(source)
		if err != nil || strings.Contains(string(rendered), "<h3") || !strings.Contains(string(rendered), `title="`+provider.Provider+` video"`) || strings.Contains(string(rendered), "<a ") {
			t.Fatal("an untitled player needs an accessibility label without an empty heading", rendered, err)
		}
		feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example"})
		if err != nil || !strings.Contains(string(feed), "Open on "+provider.Provider) || strings.Contains(string(feed), "<iframe") {
			t.Fatal("an untitled video needs a usable feed link", feed, err)
		}
	}
	for _, title := range []string{strings.Repeat("a", 241), string([]byte{0xff})} {
		if err := validateVideo(&Video{URL: "https://youtu.be/M7lc1UVf-VE", Title: title}); err == nil {
			t.Fatal("optional titles must still satisfy length and encoding limits")
		}
	}
}
