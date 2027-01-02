package blog

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/yuin/goldmark/renderer"
)

func (m *module) renderWriting(ctx context.Context, source, exclude string, readers ...renderer.NodeRenderer) (template.HTML, error) {
	return m.renderWritingWithCatalog(ctx, source, exclude, components.Default(), readers...)
}

// Components can resolve public content references for this render. Pure Markdown
// rendering stays independent of storage for media extraction and other callers.
func (m *module) renderWritingWithCatalog(ctx context.Context, source, exclude string, catalog components.Catalog, readers ...renderer.NodeRenderer) (template.HTML, error) {
	_, doc, err := catalog.Split(source)
	if err != nil {
		return components.RenderWithCatalog(source, catalog, readers...)
	}
	if len(m.embedOrigins) > 0 {
		readers = append(readers, components.EmbedRenderer{Origins: m.embedOrigins})
	}
	if ids := components.DocumentReferences(doc); len(ids) > 0 {
		reader, err := m.resolveRelatedReader(ctx, exclude, ids)
		if err != nil {
			return "", err
		}
		readers = append(readers, reader)
	}
	return components.RenderWithCatalog(source, catalog, readers...)
}

func (m *module) renderArticle(r *http.Request, source, exclude, permalink, albumURL string) (template.HTML, error) {
	rendered, err := m.renderWriting(r.Context(), source, exclude, components.AlbumRenderer{URL: albumURL})
	if err != nil || r.URL.Path == permalink {
		return rendered, err
	}
	return components.ResolveReaderURLs(rendered, permalink)
}

func (m *module) renderRevisionWriting(ctx context.Context, source, exclude string, base *url.URL) (template.HTML, error) {
	rendered, err := m.renderWriting(ctx, source, exclude, components.AlbumRenderer{Preview: true})
	if err != nil {
		return "", err
	}
	return components.ResolveURLs(rendered, base, true)
}

func (m *module) prepareMarkdownImport(w http.ResponseWriter, r *http.Request) {
	source, err := io.ReadAll(r.Body)
	var limit *http.MaxBytesError
	switch {
	case errors.As(err, &limit):
		writeJSON(w, r, http.StatusRequestEntityTooLarge, map[string]string{"error": "Choose a Markdown file of at most 256 KiB."})
		return
	case err != nil:
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Unable to read the Markdown file."})
		return
	case !utf8.Valid(source) || bytes.IndexByte(source, 0) >= 0:
		writeJSON(w, r, http.StatusUnprocessableEntity, map[string]string{"error": "Choose a Markdown file encoded as UTF-8."})
		return
	case len(bytes.TrimSpace(source)) == 0:
		writeJSON(w, r, http.StatusUnprocessableEntity, map[string]string{"error": "The Markdown file is empty."})
		return
	}
	images, err := components.ImportImages(source)
	if err != nil {
		writeJSON(w, r, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, r, http.StatusOK, images)
}
