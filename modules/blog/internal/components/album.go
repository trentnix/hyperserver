package components

import (
	_ "embed"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// MaxAlbumPhotos limits the number of distinct uploads in one album.
const MaxAlbumPhotos = 50

// Albums remain part of the writing, so existing revisions, backups, image
// permissions, and cleanup use the same content and reference transaction.
var albumLine = regexp.MustCompile(`^!\[((?:\\.|[^\]\\])*)\]\(/images/([a-f0-9]{64}\.(?:png|jpeg|gif))\)$`)

// AlbumPhoto references an uploaded image by ID and carries its optional caption.
type AlbumPhoto struct {
	ID      string `json:"id"`
	Caption string `json:"caption,omitempty"`
}

// ParseAlbum reads one local Markdown image per nonblank line and rejects duplicates.
func ParseAlbum(source string) ([]AlbumPhoto, error) {
	var photos []AlbumPhoto
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		match := albumLine.FindStringSubmatch(line)
		if match == nil {
			return nil, writing.Error("Choose uploaded images for the album, one Markdown image per line.")
		}
		caption := unescapeAlbumCaption(match[1])
		if !utf8.ValidString(match[1]) || utf8.RuneCountInString(caption) > 500 {
			return nil, writing.Error("Keep each album caption under 500 characters.")
		}
		if seen[match[2]] {
			return nil, writing.Error("Each photo can appear only once in the album.")
		}
		seen[match[2]] = true
		photos = append(photos, AlbumPhoto{match[2], caption})
		if len(photos) > MaxAlbumPhotos {
			return nil, writing.Error("Choose at most 50 photos for the album.")
		}
	}
	return photos, nil
}

func unescapeAlbumCaption(value string) string {
	var result strings.Builder
	escaped := false
	for _, character := range value {
		if character == '\\' && !escaped {
			escaped = true
			continue
		}
		result.WriteRune(character)
		escaped = false
	}
	return result.String()
}

// finalAlbumBlock is the format boundary shared by editing and rendering.
// Earlier blocks, nested code, and blockquotes remain ordinary writing.
func finalAlbumBlock(document ast.Node, source []byte) *ast.FencedCodeBlock {
	block, ok := document.LastChild().(*ast.FencedCodeBlock)
	if !ok || string(block.Language(source)) != "photo-album" {
		return nil
	}
	return block
}

func splitPostAlbum(source string) (string, string) {
	data := []byte(source)
	document := goldmark.New().Parser().Parse(text.NewReader(data))
	block := finalAlbumBlock(document, data)
	if block == nil {
		return source, ""
	}
	start := strings.LastIndex(source[:block.Info.Segment.Start], "\n") + 1
	return strings.TrimRight(source[:start], "\r\n"), string(block.Lines().Value(data))
}

// JoinPostAlbum appends a standalone album block and checks that Markdown
// parsing can recover it. An empty album leaves body unchanged.
func JoinPostAlbum(body, source string) (string, error) {
	photos, err := ParseAlbum(source)
	if err != nil {
		return body, err
	}
	if len(photos) == 0 {
		return body, nil
	}
	combined := strings.TrimRight(body, "\r\n") + "\n\n```photo-album\n" + strings.TrimSpace(source) + "\n```\n"
	_, appended := splitPostAlbum(combined)
	if strings.TrimSpace(appended) != strings.TrimSpace(source) {
		return body, writing.At(writing.Error("Close any unfinished code or HTML blocks before adding a photo album."), "content")
	}
	return combined, nil
}

var albumKind = ast.NewNodeKind("PhotoAlbum")

type albumNode struct {
	ast.BaseBlock
	Photos []AlbumPhoto
	ID     string
}

func (*albumNode) Kind() ast.NodeKind { return albumKind }

func (n *albumNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type albumTransformer struct{}

func (albumTransformer) Transform(document *ast.Document, reader text.Reader, _ parser.Context) {
	block := finalAlbumBlock(document, reader.Source())
	if block == nil {
		return
	}
	photos, err := ParseAlbum(string(block.Lines().Value(reader.Source())))
	if err != nil || len(photos) == 0 {
		return
	}
	document.ReplaceChild(document, block, &albumNode{Photos: photos})
}

// AlbumRenderer links photos to the viewer at URL. For unsaved content,
// set Preview and leave URL empty to use the preview route.
type AlbumRenderer struct {
	URL     string
	Preview bool
}

type albumGridPhoto struct {
	AlbumPhoto
	Label, ViewerURL string
}

type albumGrid struct {
	ID            string
	Photos        []albumGridPhoto
	Preview       bool
	PreviewSource string
}

//go:embed album-grid.html
var albumGridHTML string

// Reuse the immutable template across Markdown renders, including editor previews.
var albumGridTemplate = sync.OnceValues(func() (*template.Template, error) {
	return template.New("album-grid.html").Parse(albumGridHTML)
})

func (r AlbumRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(albumKind, func(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		tmpl, err := albumGridTemplate()
		if err != nil {
			return ast.WalkStop, err
		}
		album := node.(*albumNode)
		grid := albumGrid{ID: album.ID, Photos: make([]albumGridPhoto, 0, len(album.Photos)), Preview: r.Preview}
		if r.Preview {
			grid.PreviewSource = AlbumSource(album.Photos)
		}
		if grid.ID == "" {
			grid.ID = "photo-album"
		}
		for index, photo := range album.Photos {
			item := albumGridPhoto{AlbumPhoto: photo, Label: photo.Caption}
			if item.Label == "" {
				item.Label = fmt.Sprintf("Photo %d", index+1)
			}
			if r.URL != "" {
				item.ViewerURL = r.URL + "?" + url.Values{"album": {grid.ID}, "photo": {photo.ID}}.Encode()
			} else if r.Preview {
				item.ViewerURL = "/post/album-preview?" + url.Values{"photo": {photo.ID}}.Encode()
			}
			grid.Photos = append(grid.Photos, item)
		}
		return ast.WalkSkipChildren, tmpl.Execute(writer, grid)
	})
}

// Album stores photos in display order.
type Album []AlbumPhoto

func albumDefinition() Definition {
	return Definition{
		Kind: "photo-album", Field: "album", Payload: "photos", Name: "Photo album", Summary: "A grid of photos with captions",
		EmptyMessage: "Add at least one photo or remove the photo album.",
		TemplateFile: "templates/components/album.html", Template: "blog.albumEditor", Icon: "blog.albumIcon", Script: "album-editor.js",
		Parse: func(source string) (Content, error) {
			photos, err := ParseAlbum(source)
			return Album(photos), err
		},
		Decode: func(source string) (Content, error) {
			var photos Album
			if err := writing.DecodeJSON(source, &photos); err != nil {
				return nil, err
			}
			return photos, validateComponentAlbum(photos)
		},
		Renderer: AlbumRenderer{},
	}
}

func (photos Album) Empty() bool { return len(photos) == 0 }

func (photos Album) EditorSource() string {
	if photos.Empty() {
		return ""
	}
	return AlbumSource(photos) + "\n"
}

func (photos Album) SearchText() string {
	var text strings.Builder
	for _, photo := range photos {
		text.WriteString("\n" + photo.Caption)
	}
	return text.String()
}

func (photos Album) Media() []Media {
	result := make([]Media, 0, len(photos))
	for _, photo := range photos {
		result = append(result, Media{ID: photo.ID})
	}
	return result
}

func (photos Album) Node() ast.Node { return &albumNode{Photos: photos} }

func validateComponentAlbum(photos []AlbumPhoto) error {
	if len(photos) > MaxAlbumPhotos {
		return writing.Error("Choose at most 50 photos for the album.")
	}
	seen := make(map[string]bool)
	for _, photo := range photos {
		if !media.ValidImageID(photo.ID) || seen[photo.ID] || strings.ContainsAny(photo.Caption, "\r\n") || !utf8.ValidString(photo.Caption) || utf8.RuneCountInString(photo.Caption) > 500 {
			return writing.Error("Choose uploaded photos with captions of at most 500 characters on one line.")
		}
		seen[photo.ID] = true
	}
	return nil
}

// AlbumSource converts photos to the Markdown lines accepted by [ParseAlbum].
func AlbumSource(photos []AlbumPhoto) string {
	var lines []string
	for _, photo := range photos {
		caption := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(photo.Caption)
		lines = append(lines, "!["+caption+"](/images/"+photo.ID+")")
	}
	return strings.Join(lines, "\n")
}

// PrepareTemplates checks the embedded grid before the application starts.
func PrepareTemplates() error {
	_, err := albumGridTemplate()
	return err
}
