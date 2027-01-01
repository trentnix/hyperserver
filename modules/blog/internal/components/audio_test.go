package components

import (
	"html"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestAudioComponent(t *testing.T) {
	audio := Audio{ID: strings.Repeat("a", 64) + ".mp3", Size: 1024, Title: `<script>A title</script>`, Description: "Description <markup> & quotes.", Transcript: "**Spoken words.**\n\n<script>alert(1)</script>\n\n[Unsafe](javascript:alert(1))"}
	for _, hidden := range []bool{false, true} {
		audio.HideDownload = hidden
		source, err := Join("Body", Input{"audio": writing.JSON(audio), "video": writing.JSON(Video{URL: "https://youtu.be/M7lc1UVf-VE"}), "componentOrder": `["audio","video"]`})
		if err != nil {
			t.Fatal(err)
		}
		body, doc, err := Split(source)
		if err != nil || body != "Body" || !slices.Equal(doc.Order(), []string{"audio", "video"}) {
			t.Fatal("audio did not round trip", doc, err)
		}
		requireContent(t, doc, "audio", &audio)
		if got := NewEditorForm(source, nil).Fields["audio"]; got != writing.JSON(audio) {
			t.Fatal("editor lost audio details", got)
		}
		rendered, err := Render(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`<audio controls preload="none"`, `?preview=1`, html.EscapeString(audio.Title), html.EscapeString(audio.Description), `<details class="audio-transcript">`, `<strong>Spoken words.</strong>`} {
			if !strings.Contains(string(rendered), want) {
				t.Fatal("audio rendering missing", want, rendered)
			}
		}
		for _, unsafe := range []string{"<script>", `href="javascript:`, " autoplay"} {
			if strings.Contains(string(rendered), unsafe) {
				t.Fatal("unsafe or automatic playback", rendered)
			}
		}
		if strings.Contains(string(rendered), ` download>`) == hidden {
			t.Fatal("incorrect download setting", rendered)
		}
		refs, err := MediaReferences(source, "/post/s/audio", "")
		if err != nil || !slices.Equal(refs, []string{"/files/" + audio.ID}) {
			t.Fatal("playback must retain audio with the download link hidden", refs, err)
		}
		feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/audio"})
		if err != nil || strings.Contains(string(feed), "<audio") || !strings.Contains(string(feed), `href="https://blog.example/files/`+audio.ID+`?preview=1"`) {
			t.Fatal("feed needs an absolute listening link", feed, err)
		}
		search := SearchText(source)
		if !strings.Contains(search, audio.Title) || !strings.Contains(search, audio.Description) || !strings.Contains(search, "Spoken words.") || strings.Contains(search, audio.ID) {
			t.Fatal("incorrect audio search text", search)
		}
		missing, err := MarkMissingMedia(rendered, map[string]bool{"/files/" + audio.ID: true})
		if err != nil || !strings.Contains(string(missing), "Audio file deleted") || strings.Contains(string(missing), `<audio controls`) {
			t.Fatal("missing audio needs a useful history placeholder", missing, err)
		}
	}
	for _, invalid := range []string{"{}", "null", `{"id":"https://example.test/remote.mp3","size":1}`, `{"id":"` + audio.ID + `","size":1,"title":false}`, strings.Replace(writing.JSON(audio), ".mp3", ".pdf", 1), writing.JSON(Audio{ID: audio.ID, Size: media.MaxDownloadBytes + 1}), writing.JSON(Audio{ID: audio.ID, Size: 1, Transcript: strings.Repeat("x", 20001)})} {
		if _, err := Join("Body", Input{"audio": invalid}); err == nil {
			t.Fatal("invalid audio accepted", invalid)
		}
	}
	// Audio cannot be smuggled into another component's payload.
	envelope := `{"version":2,"components":[{"type":"video","video":{"url":"https://youtu.be/M7lc1UVf-VE"},"audio":` + writing.JSON(audio) + `}]}`
	if _, err := defaultCatalog.parse(envelope); err == nil {
		t.Fatal("mixed payload accepted")
	}
}
