package blog

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

var (
	errNotFound         = errors.New("blog content not found")
	errSlugTaken        = errors.New("that slug is already used by another post")
	errAlreadyPublished = errors.New("save the published post as a draft before scheduling it")
)

// Post stores the original Markdown and publication state. Published is the
// publication time or the planned time for a scheduled post. Edits and immediate
// republication preserve a past date. Scheduling a saved draft replaces it.
// PreviewImage is an optional upload ID used for sharing, not the article body.
type Post struct {
	ID, Slug, Title, Summary, Markdown, PreviewImage string
	AuthorID                                         string // Stable account ID, preserved on later edits.
	Tags                                             string // Canonical comma-separated search labels.
	Published                                        time.Time
	Draft                                            bool
	Version                                          int64 // Save requires the current version when updating.
}

// Scheduled reports whether the post is awaiting publication.
func (p Post) Scheduled(now time.Time) bool { return !p.Draft && p.Published.After(now) }

// WasPublished distinguishes past publication from a future schedule.
func (p Post) WasPublished(now time.Time) bool {
	return !p.Published.IsZero() && !p.Published.After(now)
}

// PreviewURL returns the selected sharing image, or an empty string for automatic selection.
func (p Post) PreviewURL() string {
	if p.PreviewImage == "" {
		return ""
	}
	return "/images/" + p.PreviewImage
}

// ArchiveEntry contains only the link, title, and date shown in the post archive.
type ArchiveEntry struct {
	Slug, Title string
	Published   time.Time
}

// repository describes the storage guarantees used by HTTP handlers.
// Slugs must be unique, including under concurrent writes.
type repository interface {
	// ListPublished returns at most limit complete public posts, newest first.
	// Zero means no limit. Negative limits fail. Drafts and scheduled posts are excluded.
	ListPublished(context.Context, int) ([]Post, error)
	// ListMetadata supplies the related-post picker without summaries or Markdown.
	// Drafts come first, then scheduled and published posts newest first.
	ListMetadata(context.Context) ([]Post, error)
	// PostMetadataByIDs resolves selected posts in any publication state, without bodies.
	PostMetadataByIDs(context.Context, []string) ([]Post, error)
	// PublicPostLinks resolves selected IDs without loading post bodies.
	PublicPostLinks(context.Context, []string) ([]Post, error)
	// SearchPosts returns management metadata and history availability in all publication states.
	// An empty query lists posts in management order without searching their content.
	// Literal case-insensitive matches rank title, tags, summary, then Markdown.
	// A nonempty authorID restricts the scan before loading or matching content.
	SearchPosts(ctx context.Context, query, authorID string) ([]managedPost, error)
	// Latest returns errNotFound when no posts have been published.
	Latest(context.Context) (Post, error)
	// ListArchive returns link metadata newest first, without post bodies.
	ListArchive(context.Context) ([]ArchiveEntry, error)
	// ListArchivePage returns at most limit public entries after offset entries.
	// The limit must be positive and the offset nonnegative. Ordering matches ListArchive.
	ListArchivePage(context.Context, int, int) ([]ArchiveEntry, error)
	// ListRecent returns at most limit newest entries. The limit must be positive.
	ListRecent(context.Context, int) ([]ArchiveEntry, error)
	// NextPublication returns the next scheduled time, or zero if none remain.
	NextPublication(context.Context) (time.Time, error)
	// GetByID hides drafts and scheduled posts unless includeDrafts is true.
	GetByID(context.Context, string, bool) (Post, error)
	// GetBySlug hides drafts and scheduled posts unless includeDrafts is true.
	GetBySlug(context.Context, string, bool) (Post, error)
	// Save writes content and Draft together, creating a post when ID is empty.
	// The caller must supply a valid slug.
	// A future Published schedules publication. A saved draft can replace a past
	// date with a new schedule. Scheduling currently published content returns
	// errAlreadyPublished. Other edits preserve past publication dates.
	// Conflicting slugs return errSlugTaken.
	// Updates require the current Version or return errEditConflict. Content changes
	// append a revision in the same transaction as the save and image references.
	// The caller supplies rendered image references for the same content.
	// Unchanged content and settings preserve Version and history.
	Save(context.Context, Post, []string) (Post, error)
	// SaveWithSeries also applies shared membership in the same transaction.
	SaveWithSeries(context.Context, Post, []string, *seriesUpdate) (Post, error)
	// Delete requires the confirmed version and updates the post's series atomically.
	Delete(ctx context.Context, id string, version int64) error
}

// validatePost returns the first user-facing validation error, or an empty string.
func validatePost(p Post) string {
	_, message := validatePostField(p)
	return message
}

// validatePostField identifies the control associated with a validation error.
func validatePostField(p Post) (string, string) {
	if p.Title == "" || !utf8.ValidString(p.Title) || utf8.RuneCountInString(p.Title) > 240 {
		return "title", "Enter a title of at most 240 characters."
	}
	if !utf8.ValidString(p.Summary) || utf8.RuneCountInString(p.Summary) > 2000 {
		return "summary", "Keep the summary under 2,000 characters."
	}
	if strings.TrimSpace(p.Markdown) == "" || len(p.Markdown) > components.MaxMarkdownBytes || !utf8.ValidString(p.Markdown) {
		return "content", "Enter valid Markdown of at most 256 KiB."
	}
	if !writing.ValidSlug(p.Slug) {
		return "slug", "Use a slug of at most 120 lowercase letters, numbers, and single hyphens."
	}
	return "", ""
}
