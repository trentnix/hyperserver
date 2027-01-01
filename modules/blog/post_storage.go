package blog

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mattn/go-sqlite3"
	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

const postColumns = "id, slug, title, summary, markdown, published, draft, preview_image, version, tags, author_id"
const postMetadataColumns = "id, slug, title, '', '', published, draft, '', version, '', author_id"
const postMetadataOrder = " ORDER BY draft DESC, CASE WHEN draft=0 THEN published END DESC, rowid DESC"

// scanPost decodes postColumns followed by any query-specific columns.
func scanPost(row interface{ Scan(...any) error }, extra ...any) (Post, error) {
	var p Post
	var published int64
	fields := make([]any, 0, 11+len(extra))
	fields = append(fields, &p.ID, &p.Slug, &p.Title, &p.Summary, &p.Markdown, &published,
		&p.Draft, &p.PreviewImage, &p.Version, &p.Tags, &p.AuthorID)
	fields = append(fields, extra...)
	err := row.Scan(fields...)
	if errors.Is(err, sql.ErrNoRows) {
		err = errNotFound
	}
	if published != 0 {
		p.Published = time.Unix(published, 0).UTC()
	}
	return p, err
}

// ListPublished limits complete public posts in SQLite, using insertion order to break ties.
func (s *sqliteRepository) ListPublished(ctx context.Context, limit int) ([]Post, error) {
	if limit < 0 {
		return nil, errors.New("published post limit must be zero or greater")
	}
	if limit == 0 {
		limit = -1 // SQLite uses a negative LIMIT for an unlimited result.
	}
	return s.listPosts(ctx, "SELECT "+postColumns+" FROM blog_post_current WHERE draft=0 AND published<=? ORDER BY published DESC, rowid DESC LIMIT ?", s.now().Unix(), limit)
}

// ListMetadata returns drafts newest-created first, then posts newest-published first.
func (s *sqliteRepository) ListMetadata(ctx context.Context) ([]Post, error) {
	return s.listPosts(ctx, "SELECT "+postMetadataColumns+" FROM blog_post_current"+postMetadataOrder)
}

func (s *sqliteRepository) PostMetadataByIDs(ctx context.Context, ids []string) ([]Post, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	selection, args := sqlIDList(ids)
	return s.listPosts(ctx, "SELECT "+postMetadataColumns+" FROM blog_post_current WHERE id IN "+selection+postMetadataOrder, args...)
}

// SearchPosts scopes both management paths before reading content. The second
// revision, when present, proves history exists without counting every version.
func (s *sqliteRepository) SearchPosts(ctx context.Context, query, authorID string) ([]managedPost, error) {
	columns := postMetadataColumns
	read := s.db.QueryContext
	var tx *sql.Tx
	var match *contentMatcher
	if query != "" {
		// Keep metadata and subsequent body reads in the same snapshot.
		var err error
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		read = tx.QueryContext
		columns = "id, slug, title, summary, '', published, draft, '', version, tags, author_id"
		match = newContentMatcher(query)
	}
	statement := "SELECT " + columns + `,
		EXISTS(SELECT 1 FROM blog_posts WHERE owner_id = p.id LIMIT 1 OFFSET 1)
		FROM blog_post_current AS p`
	var args []any
	if authorID != "" {
		statement += " WHERE author_id=?"
		args = append(args, authorID)
	}
	rows, err := read(ctx, statement+postMetadataOrder, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var matches [4][]managedPost
	for rows.Next() {
		var history bool
		post, err := scanPost(rows, &history)
		if err != nil {
			return nil, err
		}
		item := managedPost{Post: post, HasHistory: history}
		if match == nil {
			matches[0] = append(matches[0], item)
			continue
		}
		rank := match.rank(item.Title, item.Tags, item.Summary)
		item.Tags, item.Summary = "", ""
		if rank < 0 {
			found, err := s.matchBody(ctx, tx, match, "post", item.ID, item.Version)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			rank = 3
		}
		matches[rank] = append(matches[rank], item)
	}
	result := matches[0]
	for _, group := range matches[1:] {
		result = append(result, group...)
	}
	return result, rows.Err()
}

// listPosts reads either complete public posts or administration metadata.
func (s *sqliteRepository) listPosts(ctx context.Context, query string, args ...any) ([]Post, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

// Latest fetches only the newest post, or returns errNotFound for an empty blog.
func (s *sqliteRepository) Latest(ctx context.Context) (Post, error) {
	return scanPost(s.db.QueryRowContext(ctx, "SELECT "+postColumns+" FROM blog_post_current WHERE draft=0 AND published<=? ORDER BY published DESC, rowid DESC LIMIT 1", s.now().Unix()))
}

// NextPublication bounds the lifetime of public caches without a background timer.
func (s *sqliteRepository) NextPublication(ctx context.Context) (time.Time, error) {
	var next sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT MIN(published) FROM blog_post_current WHERE draft=0 AND published>?", s.now().Unix()).Scan(&next)
	if err != nil || !next.Valid {
		return time.Time{}, err
	}
	return time.Unix(next.Int64, 0).UTC(), nil
}

// ListArchive returns metadata in the same order as List without loading Markdown.
func (s *sqliteRepository) ListArchive(ctx context.Context) ([]ArchiveEntry, error) {
	return s.listArchive(ctx, 0, 0)
}

// ListArchivePage bounds the metadata read in SQLite, including publication visibility.
func (s *sqliteRepository) ListArchivePage(ctx context.Context, limit, offset int) ([]ArchiveEntry, error) {
	if limit < 1 || offset < 0 {
		return nil, errors.New("archive limit must be positive and offset must be nonnegative")
	}
	return s.listArchive(ctx, limit, offset)
}

// ListRecent limits the database query, not just the rendered navigation.
func (s *sqliteRepository) ListRecent(ctx context.Context, limit int) ([]ArchiveEntry, error) {
	if limit < 1 {
		return nil, errors.New("recent post limit must be greater than zero")
	}
	return s.listArchive(ctx, limit, 0)
}

// listArchive reads link metadata. A zero limit selects the complete archive.
func (s *sqliteRepository) listArchive(ctx context.Context, limit, offset int) ([]ArchiveEntry, error) {
	query := "SELECT slug, title, published FROM blog_post_current WHERE draft=0 AND published<=? ORDER BY published DESC, rowid DESC"
	args := []any{s.now().Unix()}
	if limit > 0 {
		query += " LIMIT ? OFFSET ?"
		args = append(args, limit, offset)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []ArchiveEntry
	for rows.Next() {
		var entry ArchiveEntry
		var published int64
		if err := rows.Scan(&entry.Slug, &entry.Title, &published); err != nil {
			return nil, err
		}
		entry.Published = time.Unix(published, 0).UTC()
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// GetByID hides drafts and scheduled posts unless includeDrafts is true.
func (s *sqliteRepository) GetByID(ctx context.Context, id string, includeDrafts bool) (Post, error) {
	return scanPost(s.db.QueryRowContext(ctx, "SELECT "+postColumns+" FROM blog_post_current WHERE id=? AND (? OR (draft=0 AND published<=?))", id, includeDrafts, s.now().Unix()))
}

// GetBySlug hides drafts and scheduled posts unless includeDrafts is true.
func (s *sqliteRepository) GetBySlug(ctx context.Context, slug string, includeDrafts bool) (Post, error) {
	return scanPost(s.db.QueryRowContext(ctx, "SELECT "+postColumns+" FROM blog_post_current WHERE slug=? AND (? OR (draft=0 AND published<=?))", slug, includeDrafts, s.now().Unix()))
}

// Save atomically writes content and publication state, generating IDs for new posts.
// A future Published schedules publication. A saved draft can replace a past
// publication date with a new schedule. Other edits preserve past publication dates.
// Updates require the current Version and fail if the post no longer exists.
// The database enforces slug uniqueness and conflicts return errSlugTaken.
func (s *sqliteRepository) Save(ctx context.Context, p Post, refs []string) (Post, error) {
	return s.SaveWithSeries(ctx, p, refs, nil)
}

// SaveWithSeries commits writing, history, media references, and shared series
// changes together. A conflict in either edit rolls back the complete save.
func (s *sqliteRepository) SaveWithSeries(ctx context.Context, p Post, refs []string, update *seriesUpdate) (Post, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	// Reserve the writer before reading. Concurrent deferred snapshots cannot
	// upgrade after another writer commits. No rows change in this statement.
	if _, err := tx.ExecContext(ctx, "UPDATE blog_current_posts SET version=version WHERE 0"); err != nil {
		return p, err
	}
	saved, err := s.savePost(ctx, tx, p, refs)
	if err != nil {
		return p, err
	}
	if update != nil {
		ids := update.Posts
		if p.ID == "" {
			ids = append(slices.Clone(ids), saved.ID)
		}
		var current string
		err := tx.QueryRowContext(ctx, `SELECT collection_id FROM blog_collection_content WHERE post_id=?`, saved.ID).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
		if current != "" && current != update.Series.ID {
			return p, writing.At(errEditConflict, "series")
		}
		if current == "" && !slices.Contains(ids, saved.ID) {
			return p, writing.At(writing.Error("Include this post when choosing its series."), "series")
		}
		var saveErr error
		if update.leaves(p.ID) {
			saveErr = s.removeSeriesMember(ctx, tx, update.Series, saved.ID, update.AuthorID)
		} else {
			if len(ids) > maxSeriesPosts {
				return p, writing.At(writing.Error("Choose up to 100 posts for the series."), "series")
			}
			_, saveErr = s.saveSeries(ctx, tx, update.Series, ids, update.AuthorID)
		}
		if saveErr != nil {
			return p, writing.At(saveErr, "series")
		}
	}
	return saved, tx.Commit()
}

func (s *sqliteRepository) savePost(ctx context.Context, tx *sql.Tx, p Post, refs []string) (Post, error) {
	now := s.now().UTC().Truncate(time.Second)
	var publication int64
	if !p.Draft {
		publication = now.Unix()
		if p.Published.After(now) {
			publication = p.Published.Unix()
		}
	}
	if p.ID != "" {
		current, err := scanPost(tx.QueryRowContext(ctx, "SELECT "+postColumns+" FROM blog_post_current WHERE id=?", p.ID))
		if err != nil {
			return p, err
		}
		if p.Version != current.Version {
			return p, errEditConflict
		}
		// Editing content, including restoring a version, never transfers ownership.
		p.AuthorID = current.AuthorID
		candidate := p
		candidate.Published = time.Time{}
		if current.WasPublished(now) && !(current.Draft && publication > now.Unix()) {
			if publication > now.Unix() {
				return p, errAlreadyPublished
			}
			candidate.Published = current.Published
		} else if publication != 0 {
			candidate.Published = time.Unix(publication, 0).UTC()
		}
		if candidate == current {
			return current, nil
		}
	}

	var err error
	if p.ID == "" {
		p.ID = rand.Text()
		var published int64
		p.Published = time.Time{}
		if !p.Draft {
			p.Published = time.Unix(publication, 0).UTC()
			published = p.Published.Unix()
		}
		p.Version = 1
		_, err = tx.ExecContext(ctx, "INSERT INTO blog_current_posts (id,version_id,slug,published,draft,version,author_id) VALUES (?,0,?,?,?,?,?)", p.ID, p.Slug, published, p.Draft, p.Version, p.AuthorID)
	} else {
		var published int64
		err = tx.QueryRowContext(ctx, `UPDATE blog_current_posts SET slug=?, draft=?, version=version+1,
 published=CASE WHEN published>0 AND published<=? AND NOT (draft=1 AND ?>?) THEN published ELSE ? END WHERE id=? AND version=? RETURNING published,version`,
			p.Slug, p.Draft, now.Unix(), publication, now.Unix(), publication, p.ID, p.Version).Scan(&published, &p.Version)
		if errors.Is(err, sql.ErrNoRows) {
			err = editError(ctx, tx, "post", p.ID)
		}
		p.Published = time.Time{}
		if published != 0 {
			p.Published = time.Unix(published, 0).UTC()
		}
		if err == nil && publication > now.Unix() && p.WasPublished(now) {
			return p, errAlreadyPublished
		}
	}
	var constraint sqlite3.Error
	if errors.As(err, &constraint) && constraint.ExtendedCode == sqlite3.ErrConstraintUnique {
		err = errSlugTaken
	}
	if err == nil {
		var number int64
		number, err = saveContentVersion(ctx, tx, "post", p.ID, Revision{Title: p.Title, Summary: p.Summary, Markdown: p.Markdown, PreviewImage: p.PreviewImage, Tags: p.Tags}, refs)
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE blog_current_posts SET version_id=? WHERE id=?", number, p.ID)
		}
	}
	return p, err
}

func (s *sqliteRepository) Delete(ctx context.Context, id string, version int64) error {
	return s.deleteContent(ctx, "post", id, version)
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
