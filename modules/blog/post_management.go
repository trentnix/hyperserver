package blog

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"github.com/trentnix/hyperserver/pkg/util"
)

type managedPost struct {
	Post
	HasHistory bool
}

// postManagement separates drafts, scheduled posts, and published posts.
type postManagement struct {
	Drafts, Scheduled, Published []postPage
	Query                        string
	Total                        int
}

// managePosts lists all publication states for the current writer.
func (m *module) managePosts(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 240 {
		http.Error(w, "Search must be at most 240 characters.", http.StatusBadRequest)
		return
	}
	data, err := m.postManagement(r.Context(), query)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	page := m.views["posts"].Content(r, data)
	page.Title = "Posts"
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display posts.", err)
	}
}

// postManagement loads the same grouped results for navigation and deletion updates.
func (m *module) postManagement(ctx context.Context, query string) (postManagement, error) {
	account := user.GetUserFromContext(ctx)
	permission, err := m.access.Role(ctx, account)
	if err != nil {
		return postManagement{}, err
	}
	if !permission.valid() {
		return postManagement{}, errAccessDenied
	}
	authorID := ""
	if permission == rolePoster {
		authorID = account.ID
	}
	posts, err := m.posts.SearchPosts(ctx, query, authorID)
	if err != nil {
		return postManagement{}, err
	}
	data := postManagement{Query: query}
	now := m.currentTime()
	for _, row := range posts {
		post := row.Post
		if permission != roleAdmin && post.AuthorID != account.ID {
			continue
		}
		data.Total++
		entry := postPage{Post: post, HasHistory: row.HasHistory, Scheduled: post.Scheduled(now), CanEdit: true}
		entry.Published = post.Published.In(m.siteTimeZone())
		if post.Draft {
			data.Drafts = append(data.Drafts, entry)
		} else if entry.Scheduled {
			data.Scheduled = append(data.Scheduled, entry)
		} else {
			data.Published = append(data.Published, entry)
		}
	}
	return data, nil
}

// publishPost publishes the viewed draft without accepting replacement content.
func (m *module) publishPost(w http.ResponseWriter, r *http.Request) {
	if parseError := form.Parse(r); parseError != nil {
		m.app.ContentManager.HandleError(w, r, parseError.Message, nil, parseError.StatusCode)
		return
	}
	version, valid := editorVersion(r)
	if !valid {
		m.app.ContentManager.HandleError(w, r, "Reload the draft before publishing. Its version is missing or invalid.", nil, http.StatusBadRequest)
		return
	}
	p, err := m.posts.GetByID(r.Context(), r.PathValue("id"), true)
	if err != nil {
		m.storageError(w, r, err)
		return
	}
	if p.Version != version || !p.Draft {
		m.app.ContentManager.HandleError(w, r, "This post changed since you opened it. Reload and review it before publishing.", nil, http.StatusConflict)
		return
	}
	p.Draft = false
	saved, err := m.writePost(r.Context(), p)
	var invalid writing.Error
	switch {
	case errors.Is(err, errEditConflict):
		m.app.ContentManager.HandleError(w, r, "This post changed since you opened it. Reload and review it before publishing.", nil, http.StatusConflict)
	case errors.Is(err, errAccessDenied):
		m.app.ContentManager.HandleError(w, r, err.Error(), nil, http.StatusForbidden)
	case errors.As(err, &invalid), errors.Is(err, errMissingMedia):
		m.app.ContentManager.HandleError(w, r, err.Error(), nil, http.StatusUnprocessableEntity)
	case err != nil:
		m.storageError(w, r, err)
	default:
		util.RedirectToURL(w, r, "/post/s/"+saved.Slug)
	}
}
