package blog

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	searchResultLimit       = 50
	searchTimeout           = 2 * time.Second
	searchRequestsPerMinute = 30
)

// publicSearchRepository searches current public content, never drafts or revisions.
// Title matches precede tag, summary, and Markdown matches. Within each rank,
// newer content comes first. Results retain at most searchResultLimit entries.
type publicSearchRepository interface {
	SearchPublic(context.Context, string) (searchResults, error)
}

// searchResult contains display metadata only, without the searched Markdown body.
type searchResult struct {
	Kind, Slug, Title, Summary string
}

// URL uses the same public routes as post and page views, including page aliases.
func (r searchResult) URL() string {
	if r.Kind == "post" {
		return "/post/s/" + r.Slug
	}
	return (Page{Slug: r.Slug}).URL()
}

// searchResults distinguishes the complete match count from the bounded result list.
type searchResults struct {
	Items []searchResult
	Total int
}

// searchPage keeps the query with the results for ordinary and HTMX navigation.
type searchPage struct {
	Query string
	searchResults
}

// search renders public results without caching user queries or account-specific HTML.
func (m *module) search(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, follow")
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 240 {
		http.Error(w, "Search must be at most 240 characters.", http.StatusBadRequest)
		return
	}
	data := searchPage{Query: query}
	if query != "" {
		ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
		results, err := m.searchStore.SearchPublic(ctx, query)
		if err == nil {
			err = ctx.Err()
		}
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Search is temporarily unavailable. Please try again.", http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			m.storageError(w, r, err)
			return
		}
		data.searchResults = results
	}
	page := m.views["search"].Content(r, data)
	page.Title = "Search"
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display search results.", err)
	}
}

// contentMatcher owns reusable normalization buffers. It must not be shared
// between searches. Normalized text is valid until the next normalize call.
type contentMatcher struct {
	query     string
	normalize func(string) []byte
}

func newContentMatcher(query string) *contentMatcher {
	fold := cases.Fold()
	var source, folded, normalized []byte
	return &contentMatcher{
		query: norm.NFC.String(fold.String(query)),
		normalize: func(text string) []byte {
			source = append(source[:0], text...)
			// Full case folding accepts arbitrary bytes. Append supplies EOF and
			// grows the destination as needed, so neither short-buffer error applies.
			folded, _, _ = transform.Append(&fold, folded[:0], source)
			normalized = norm.NFC.Append(normalized[:0], folded...)
			return normalized
		},
	}
}

// rank prefers the first matching field. A negative rank excludes the record.
func (m *contentMatcher) rank(texts ...string) int {
	for rank, text := range texts {
		if bytes.Contains(m.normalize(text), []byte(m.query)) {
			return rank
		}
	}
	return -1
}
