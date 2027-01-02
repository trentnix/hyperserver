package blog

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark/renderer"
)

func (m *module) canSelectRelatedLink(ctx context.Context, id string) (bool, error) {
	if pageID, ok := strings.CutPrefix(id, components.RelatedPagePrefix); ok {
		permission := m.authorizeAdminWrite(ctx)
		if permission != nil && !errors.Is(permission, errAccessDenied) {
			return false, permission
		}
		_, err := m.pageStore.GetPageByID(ctx, pageID, permission == nil)
		if errors.Is(err, errNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	_, err := m.posts.GetByID(ctx, id, false)
	if !errors.Is(err, errNotFound) {
		return err == nil, err
	}
	post, err := m.posts.GetByID(ctx, id, true)
	if errors.Is(err, errNotFound) {
		return false, nil
	}
	return err == nil && m.canEditPost(ctx, post), err
}

type postPickerChoices struct {
	Choices, Selected []relatedChoice
	More              bool
}

type relatedChoice struct {
	ID       string
	Title    string
	Slug     string
	ShowSlug bool
	State    string
	Kind     string
}

const pickerLimit = 30

type pickerSearch struct {
	match                          *contentMatcher
	ids                            []string
	alphabetical                   bool
	slug, exact, partial, selected []relatedChoice
}

func (s *pickerSearch) add(choice relatedChoice) {
	if slices.Contains(s.ids, choice.ID) {
		s.selected = append(s.selected, choice)
		return
	}
	if s.match.query == "" {
		return
	}
	title := s.match.normalize(choice.Title)
	query := []byte(s.match.query)
	exactTitle := bytes.Equal(title, query)
	// Keep one extra match to signal truncation. Only the alphabetical
	// picker needs every partial match before it can sort them.
	switch {
	case choice.Slug == s.match.query:
		choice.ShowSlug = !exactTitle
		s.slug = append(s.slug, choice)
	case exactTitle:
		if len(s.exact) <= pickerLimit {
			s.exact = append(s.exact, choice)
		}
	case (s.alphabetical || len(s.partial) <= pickerLimit) && bytes.Contains(title, query):
		s.partial = append(s.partial, choice)
	}
}

func (s *pickerSearch) results() postPickerChoices {
	remaining := max(0, pickerLimit+1-len(s.slug)-len(s.exact))
	if s.alphabetical && remaining > 0 {
		slices.SortStableFunc(s.partial, func(left, right relatedChoice) int {
			return strings.Compare(strings.ToLower(left.Title), strings.ToLower(right.Title))
		})
	}
	matches := slices.Concat(s.slug, s.exact, s.partial[:min(len(s.partial), remaining)])
	result := postPickerChoices{
		Choices:  matches[:min(pickerLimit, len(matches))],
		Selected: s.selected,
		More:     len(matches) > pickerLimit,
	}
	markDuplicateTitles(result.Choices, result.Selected)
	return result
}

// Include selected rows so adding one of two identical titles keeps them distinct.
func markDuplicateTitles(groups ...[]relatedChoice) {
	match := newContentMatcher("")
	first := make(map[string]*relatedChoice)
	for _, group := range groups {
		for i := range group {
			choice := &group[i]
			title := string(match.normalize(choice.Title))
			if other := first[title]; other != nil {
				other.ShowSlug = true
				choice.ShowSlug = true
			} else {
				first[title] = choice
			}
		}
	}
}

// Choices expose private content only to writers who can edit it.
func (m *module) relatedChoices(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	ids := strings.FieldsFunc(r.URL.Query().Get("ids"), func(r rune) bool { return r == ',' })
	exclude := r.URL.Query().Get("exclude")
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 240 || len(ids) > components.MaxRelatedLinks || exclude != "" && !components.ValidRelatedLink(exclude) {
		http.Error(w, "Invalid related content search.", http.StatusBadRequest)
		return
	}
	var postIDs, pageIDs []string
	for _, id := range ids {
		if !components.ValidRelatedLink(id) {
			http.Error(w, "Invalid related link.", http.StatusBadRequest)
			return
		}
		if pageID, ok := strings.CutPrefix(id, components.RelatedPagePrefix); ok {
			pageIDs = append(pageIDs, pageID)
		} else {
			postIDs = append(postIDs, id)
		}
	}
	var posts []Post
	var pages []relatedChoice
	var err error
	if query != "" {
		posts, err = m.posts.ListMetadata(r.Context())
	} else if len(postIDs) > 0 {
		posts, err = m.posts.PostMetadataByIDs(r.Context(), postIDs)
	}
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if query != "" {
		pages, err = m.relatedPageChoices(r.Context(), m.requestRole(r) == roleAdmin)
	} else if len(pageIDs) > 0 {
		pages, err = m.pageStore.PageChoicesByIDs(r.Context(), pageIDs, m.requestRole(r) == roleAdmin)
	}
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	search := pickerSearch{match: newContentMatcher(query), ids: ids, alphabetical: true}
	now := m.currentTime()
	for _, post := range posts {
		if post.ID == exclude {
			continue
		}
		state := ""
		if post.Draft || post.Scheduled(now) {
			if !m.canEditPost(r.Context(), post) {
				continue
			}
			state = "Draft"
			if !post.Draft {
				state = "Scheduled"
			}
		}
		search.add(relatedChoice{ID: post.ID, Title: post.Title, Slug: post.Slug, State: state, Kind: "Post"})
	}
	for _, page := range pages {
		if page.ID != exclude {
			search.add(page)
		}
	}
	m.writeEditorPartial(w, r, "postPickerChoices", http.StatusOK, search.results())
}

func (m *module) relatedPageChoices(ctx context.Context, admin bool) ([]relatedChoice, error) {
	public, err := m.pageStore.ListPages(ctx, false)
	if err != nil {
		return nil, err
	}
	pages := public
	visible := make(map[string]bool)
	if admin {
		for _, page := range public {
			visible[page.ID] = true
		}
		pages, err = m.pageStore.ListPages(ctx, true)
		if err != nil {
			return nil, err
		}
	}
	choices := make([]relatedChoice, 0, len(pages))
	for _, page := range pages {
		choices = append(choices, relatedPageChoice(page.ID, page.Title, page.Slug, page.Published, !admin || visible[page.ID]))
	}
	return choices, nil
}

func relatedPageChoice(id, title, slug string, published, visible bool) relatedChoice {
	choice := relatedChoice{ID: components.RelatedPagePrefix + id, Title: title, Slug: slug, Kind: "Page"}
	if !published {
		choice.State = "Draft"
	} else if !visible {
		choice.State = "Hidden"
	}
	return choice
}

// Only public targets enter the request-owned renderer. Media extraction uses
// the pure renderer, which omits unresolved links without reading the database.
func (m *module) resolveRelatedReader(ctx context.Context, exclude string, ids []string) (renderer.NodeRenderer, error) {
	reader := components.RelatedRenderer{Links: make(map[string]components.RelatedLink, len(ids))}
	var postIDs, pageIDs []string
	for _, id := range ids {
		if id == exclude {
			continue
		}
		if pageID, ok := strings.CutPrefix(id, components.RelatedPagePrefix); ok {
			pageIDs = append(pageIDs, pageID)
		} else {
			postIDs = append(postIDs, id)
		}
	}
	for batch := range slices.Chunk(postIDs, components.MaxRelatedLinks) {
		targets, err := m.posts.PublicPostLinks(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, target := range targets {
			reader.Links[target.ID] = components.RelatedLink{Title: target.Title, Path: "/post/s/" + target.Slug}
		}
	}
	for batch := range slices.Chunk(pageIDs, components.MaxRelatedLinks) {
		targets, err := m.pageStore.PublicPageLinks(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, target := range targets {
			reader.Links[components.RelatedPagePrefix+target.ID] = components.RelatedLink{Title: target.Title, Path: target.URL()}
		}
	}
	return reader, nil
}

// References in the current or selected revision survive unpublication and
// deletion. New references must point to public content or content the writer can edit.
func (m *module) validateRelatedReferences(ctx context.Context, source, kind, id string, revisionID int64) error {
	_, doc, err := components.Split(source)
	if err != nil {
		return writing.At(err, "content")
	}
	var savedIDs []string
	loaded := false
	for _, component := range doc.Components {
		references, ok := component.Content.(components.RelatedReferencesProvider)
		if !ok {
			continue
		}
		if !loaded {
			savedIDs, err = m.currentRelatedReferences(ctx, kind, id)
			if err != nil {
				return err
			}
			loaded = true
		}
		for _, targetID := range references.RelatedReferences() {
			if targetID == components.RelatedContentID(kind, id) {
				return writing.At(writing.Error("Related content cannot link back to the same post or page."), components.Default().Field(component))
			}
			if slices.Contains(savedIDs, targetID) {
				continue
			}
			available, err := m.canSelectRelatedLink(ctx, targetID)
			if err != nil {
				return err
			}
			if available {
				continue
			}
			if revisionID > 0 {
				previous, err := m.history.GetRevision(ctx, kind, id, revisionID)
				if err == nil {
					savedIDs = append(savedIDs, components.RelatedReferences(previous.Markdown)...)
				} else if !errors.Is(err, errNotFound) {
					return err
				}
				revisionID = 0
			}
			if !slices.Contains(savedIDs, targetID) {
				return writing.At(writing.Error("A selected link is unavailable. Remove it or choose another post or page."), components.Default().Field(component))
			}
		}
	}
	return nil
}

func (m *module) currentRelatedReferences(ctx context.Context, kind, id string) ([]string, error) {
	if id == "" {
		return nil, nil
	}
	if kind == "post" {
		current, err := m.posts.GetByID(ctx, id, true)
		return components.RelatedReferences(current.Markdown), err
	}
	current, err := m.pageStore.GetPageByID(ctx, id, true)
	return components.RelatedReferences(current.Markdown), err
}
