package components

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// Audio references an uploaded MP3 and its optional transcript and playback labels.
type Audio struct {
	ID           string `json:"id"`
	Size         int64  `json:"size"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
	Transcript   string `json:"transcript,omitempty"`
	HideDownload bool   `json:"hideDownload,omitempty"`
}

// ParseAudio validates the audio fields without loading the referenced file.
// Blank input returns nil, nil.
func ParseAudio(source string) (*Audio, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	var audio Audio
	if err := writing.DecodeJSON(source, &audio); err != nil || !utf8.ValidString(source) {
		return nil, writing.Error("Unable to read the audio. Check the component source before saving.")
	}
	return &audio, validateAudio(&audio)
}

func validateAudio(audio *Audio) error {
	if !media.ValidDownloadID(audio.ID) || media.DownloadType(audio.ID) != "audio/mpeg" || audio.Size <= 0 || audio.Size > media.MaxDownloadBytes {
		return writing.Error("Choose one uploaded MP3 of at most 32 MiB.")
	}
	for _, field := range []struct {
		value string
		limit int
		error string
	}{
		{audio.Title, 240, "Keep the audio title under 240 characters."},
		{audio.Description, 1000, "Keep the audio description under 1,000 characters."},
		{audio.Transcript, 20000, "Keep the audio transcript under 20,000 characters."},
	} {
		if !utf8.ValidString(field.value) || utf8.RuneCountInString(field.value) > field.limit {
			return writing.Error(field.error)
		}
	}
	return nil
}

type audioNode struct {
	ast.BaseBlock
	Audio Audio
}

var audioKind = ast.NewNodeKind("Audio")

func (*audioNode) Kind() ast.NodeKind { return audioKind }

func (n *audioNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type audioRenderer struct{}

func (audioRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(audioKind, func(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		audio := node.(*audioNode).Audio
		label := strings.TrimSpace(audio.Title)
		if label == "" {
			label = "Audio recording"
		}
		writer.WriteString(`<section class="audio-component" aria-label="Audio"><h2>Audio</h2>`)
		if strings.TrimSpace(audio.Title) != "" {
			fmt.Fprintf(writer, `<h3 class="audio-title">%s</h3>`, html.EscapeString(audio.Title))
		}
		if strings.TrimSpace(audio.Description) != "" {
			fmt.Fprintf(writer, `<p class="audio-description">%s</p>`, html.EscapeString(audio.Description))
		}
		// Keep a fallback link inside the player for feed readers and browsers
		// without audio support, even when the separate download action is hidden.
		fmt.Fprintf(writer, `<audio controls preload="none" src="/files/%s?preview=1" aria-label="%s"><a href="/files/%s?preview=1" hx-boost="false">Listen to %s</a></audio>`, audio.ID, html.EscapeString(label), audio.ID, html.EscapeString(label))
		if !audio.HideDownload {
			fmt.Fprintf(writer, `<a class="audio-download" href="/files/%s" hx-boost="false" download>Download MP3 <span>(%s)</span></a>`, audio.ID, media.SizeLabel(audio.Size))
		}
		if strings.TrimSpace(audio.Transcript) != "" {
			writer.WriteString(`<details class="audio-transcript"><summary>Transcript</summary><div>`)
			// Use plain Goldmark, without component transformers. A transcript
			// cannot recursively embed components or introduce raw HTML.
			if err := writeComponentMarkdown([]byte(audio.Transcript), writer); err != nil {
				return ast.WalkStop, err
			}
			writer.WriteString(`</div></details>`)
		}
		writer.WriteString(`</section>`)
		return ast.WalkSkipChildren, nil
	})
}

func audioDefinition() Definition {
	return Definition{
		Kind: "audio", Field: "audio", Payload: "audio",
		Name: "Audio", Summary: "An MP3 player with an optional transcript", EmptyMessage: "Choose an MP3 or remove the audio component.",
		TemplateFile: "templates/components/audio.html", Template: "blog.audioEditor", Icon: "blog.audioIcon", Script: "audio-editor.js",
		Parse:    func(source string) (Content, error) { return ParseAudio(source) },
		Renderer: audioRenderer{},
	}
}

func (value *Audio) Empty() bool { return value == nil }

func (value *Audio) EditorSource() string {
	if value.Empty() {
		return ""
	}
	return writing.JSON(value)
}

func (value *Audio) SearchText() string {
	return "\n" + value.Title + "\n" + value.Description + "\n" + value.Transcript
}

func (value *Audio) Media() []Media {
	return []Media{{ID: value.ID, Bytes: &value.Size}}
}

func (value *Audio) Node() ast.Node { return &audioNode{Audio: *value} }
