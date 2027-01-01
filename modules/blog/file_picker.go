package blog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/pkg/services/logger"
)

const filePickerLimit = 24

type filePickerResults struct {
	Files                []components.Download
	Query                string
	Extension            string
	Page, Previous, Next int
	Feedback             editorFeedback
	Verify               bool
}

// Browsing never saves a component or grants access to a file. Saving the
// editor still validates its references against current permissions.
func (m *module) filePicker(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code, message string) {
		view := filePickerResults{Feedback: editorFeedback{Error: message}, Verify: code == "verification_required"}
		if code == "authentication_required" {
			view.Feedback.SignInURL = loginURL
		}
		m.writeEditorPartial(w, r, "filePickerResults", status, view)
	}
	account, permission, ok := m.mediaActorWithFeedback(w, r, fail)
	if !ok {
		return
	}
	query := r.URL.Query()
	view := filePickerResults{Query: strings.TrimSpace(query.Get("q")), Extension: query.Get("extension"), Page: 1}
	if query.Has("page") {
		page, err := strconv.Atoi(query.Get("page"))
		if err != nil || len(query["page"]) != 1 || page < 1 || page > math.MaxInt/filePickerLimit {
			fail(http.StatusBadRequest, "", "Invalid file page.")
			return
		}
		view.Page, view.Previous = page, page-1
	}
	if len(query["q"]) > 1 || len(query["extension"]) > 1 || !utf8.ValidString(view.Query) || utf8.RuneCountInString(view.Query) > 240 ||
		view.Extension != "" && view.Extension != "pdf" && view.Extension != "mp3" {
		fail(http.StatusBadRequest, "", "Invalid file search.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	err := m.findPickerFiles(ctx, account.ID, permission, &view)
	if err != nil {
		logger.LogRequestError(r, err)
		fail(http.StatusServiceUnavailable, "", "Unable to load files. Try again.")
		return
	}
	m.writeEditorPartial(w, r, "filePickerResults", http.StatusOK, view)
}

func (m *module) findPickerFiles(ctx context.Context, actor string, permission role, view *filePickerResults) error {
	// Derive prefixes from the same normalized URLs used by direct downloads.
	const example = "file"
	prefixes := m.localMediaURLs("/files/" + example)
	for i := range prefixes {
		prefixes[i] = strings.TrimSuffix(prefixes[i], example)
	}
	// Like a direct download, the chooser can expose an attachment referenced by
	// the public profile, but only when its URL points to this site.
	var profileFiles []string
	if permission != roleAdmin {
		profile := m.profile.Current()
		for _, raw := range []string{profile.ImageURL, profile.FaviconURL} {
			if id := referencedMediaID(raw); media.ValidDownloadID(id) && slices.Contains(m.mediaLookupReferences(id), media.ReferenceURL(raw, "/")) {
				profileFiles = append(profileFiles, id)
			}
		}
	}
	query := strings.ToLower(view.Query)
	skip := (view.Page - 1) * filePickerLimit
	return m.mediaMetadata.visitDownloads(ctx, actor, permission, view.Extension, prefixes, profileFiles, func(id, label string) (bool, error) {
		entry := components.Download{ID: id, Label: label}
		if !media.ValidDownloadID(entry.ID) || !strings.Contains(strings.ToLower(entry.Label+" "+entry.TypeLabel()), query) {
			return true, nil
		}
		info, err := m.downloads.Stat(ctx, entry.ID)
		if errors.Is(err, errNotFound) {
			return true, nil // Cleanup retains the metadata of removed files.
		}
		if err != nil {
			return false, err
		}
		// Count only accessible matches that still exist on disk.
		if skip > 0 {
			skip--
			return true, nil
		}
		if len(view.Files) == filePickerLimit {
			view.Next = view.Page + 1
			return false, nil
		}
		entry.Size = info.Size()
		view.Files = append(view.Files, entry)
		return true, nil
	})
}

// visitDownloads streams attachments, including their current access decision,
// from one query. The visitor may check files but must not query this SQLite pool.
func (s *sqliteRepository) visitDownloads(ctx context.Context, actor string, permission role, extension string, prefixes, profileFiles []string, visit func(id, label string) (bool, error)) error {
	query := `SELECT m.id, coalesce(nullif(m.filename,''), m.id) FROM blog_media m
 WHERE length(m.id)=68 AND substr(m.id,65) IN ('.mp3','.pdf','.txt','.zip')`
	var args []any
	if extension != "" {
		query += " AND substr(m.id,65)=?"
		args = append(args, "."+extension)
	}
	if permission != roleAdmin {
		refs := strings.TrimSuffix(strings.Repeat("? || m.id,", len(prefixes)), ",")
		query = publishedPages + query + " AND (m.uploaded_by=? OR " + fmt.Sprintf(authorMediaPredicate, refs) + " OR " + fmt.Sprintf(publicMediaPredicate, refs)
		args = append(args, actor)
		prefixArgs := make([]any, len(prefixes))
		for i, prefix := range prefixes {
			prefixArgs[i] = prefix
		}
		args = append(args, prefixArgs...)
		args = append(args, actor)
		args = append(args, prefixArgs...)
		args = append(args, s.now().Unix())
		args = append(args, prefixArgs...)
		for _, id := range profileFiles {
			query += " OR m.id=?"
			args = append(args, id)
		}
		query += ")"
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY m.uploaded_at DESC, m.id", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, label string
		if err := rows.Scan(&id, &label); err != nil {
			return err
		}
		if next, err := visit(id, label); !next || err != nil {
			return err
		}
	}
	return rows.Err()
}
