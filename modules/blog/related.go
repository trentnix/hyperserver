package blog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/yuin/goldmark/renderer"
)

type postPickerChoices struct {
	Choices, Selected []relatedChoice
}

func (s *sqliteRepository) PublicPostLinks(ctx context.Context, ids []string) ([]Post, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > components.MaxRelatedLinks {
		return nil, fmt.Errorf("too many related post IDs")
	}
	selection, args := sqlIDList(ids)
	return s.listPosts(ctx, "SELECT "+postMetadataColumns+" FROM blog_post_current WHERE id IN "+selection+" AND draft=0 AND published<=?", append(args, s.now().Unix())...)
}

func (s *sqliteRepository) PublicPageLinks(ctx context.Context, ids []string) ([]Page, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > components.MaxRelatedLinks {
		return nil, fmt.Errorf("too many related page IDs")
	}
	selection, args := sqlIDList(ids)
	rows, err := s.db.QueryContext(ctx, publishedPages+`SELECT id, slug, title FROM blog_page_current
WHERE id IN (SELECT id FROM visible) AND id IN `+selection, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pages []Page
	for rows.Next() {
		var page Page
		if err := rows.Scan(&page.ID, &page.Slug, &page.Title); err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return pages, rows.Err()
}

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

type relatedChoice struct {
	ID    string
	Title string
	State string
	Kind  string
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
	var result postPickerChoices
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
	match := newContentMatcher(query)
	needle := []byte(match.query)
	var exact []relatedChoice
	add := func(choice relatedChoice) {
		if choice.ID == exclude {
			return
		}
		if slices.Contains(ids, choice.ID) {
			result.Selected = append(result.Selected, choice)
		} else if query != "" {
			title := match.normalize(choice.Title)
			if bytes.Equal(title, needle) {
				exact = append(exact, choice)
			} else if bytes.Contains(title, needle) {
				result.Choices = append(result.Choices, choice)
			}
		}
	}
	now := m.currentTime()
	for _, post := range posts {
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
		add(relatedChoice{ID: post.ID, Title: post.Title, State: state, Kind: "Post"})
	}
	for _, page := range pages {
		add(page)
	}
	slices.SortStableFunc(result.Choices, func(left, right relatedChoice) int {
		return strings.Compare(strings.ToLower(left.Title), strings.ToLower(right.Title))
	})
	if len(exact) > 0 {
		result.Choices = append(exact, result.Choices...)
	}
	result.Choices = result.Choices[:min(len(result.Choices), 30)]
	m.writeEditorPartial(w, r, "postPickerChoices", http.StatusOK, result)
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
		choices = append(choices, relatedPageChoice(page.ID, page.Title, page.Published, !admin || visible[page.ID]))
	}
	return choices, nil
}

func relatedPageChoice(id, title string, published, visible bool) relatedChoice {
	choice := relatedChoice{ID: components.RelatedPagePrefix + id, Title: title, Kind: "Page"}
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
