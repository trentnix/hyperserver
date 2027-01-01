package blog

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
)

// storedMedia pairs a seekable body with the metadata needed for HTTP serving.
// Digest is the lowercase hexadecimal SHA-256 digest of Content.
type storedMedia struct {
	Content   io.ReadSeekCloser
	MediaType string
	Modified  time.Time
	Digest    string
}

// openMedia gives reference validation and cleanup one closeable representation.
func (m *module) openMedia(ctx context.Context, id string) (storedMedia, error) {
	if !media.ValidDownloadID(id) {
		return m.images.Open(ctx, id)
	}
	file, err := m.downloads.Open(ctx, id)
	if err != nil {
		return storedMedia{}, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return storedMedia{}, err
	}
	return storedMedia{Content: file, MediaType: media.DownloadType(id), Modified: info.ModTime(), Digest: id[:64]}, nil
}

// mediaFile describes an upload without opening or decoding its contents.
type mediaFile struct {
	ID       string
	Size     int64
	Modified time.Time
}

// Version detects uploads replaced after a cleanup page was loaded.
func (f mediaFile) Version() int64 { return f.Modified.UnixNano() }

func (f mediaFile) IsDownload() bool { return media.ValidDownloadID(f.ID) }

// SizeLabel formats total stored bytes for the media cards, not the download size.
func (f mediaFile) SizeLabel() string {
	return media.SizeLabel(f.Size)
}

// mediaStore browses and removes generated upload files, never application assets.
type mediaStore interface {
	List(context.Context) ([]mediaFile, error)
	Remove(context.Context, string, int64) error
}

var errMediaChanged = errors.New("the upload changed since it was listed")

// combinedMedia lists both upload directories for quota checks and cleanup.
type combinedMedia struct {
	images, downloads mediaStore
}

func (s combinedMedia) List(ctx context.Context) ([]mediaFile, error) {
	images, err := s.images.List(ctx)
	if err != nil {
		return nil, err
	}
	downloads, err := s.downloads.List(ctx)
	if err != nil {
		return nil, err
	}
	return append(images, downloads...), nil
}

func (s combinedMedia) Remove(ctx context.Context, id string, version int64) error {
	if media.ValidImageID(id) {
		return s.images.Remove(ctx, id, version)
	}
	return s.downloads.Remove(ctx, id, version)
}

// Each store recognizes only its own generated filenames.
type mediaDirectory struct {
	root    *os.Root
	validID func(string) bool
}

// Close releases the directory handle.
func (s mediaDirectory) Close() error { return s.root.Close() }

func (s mediaDirectory) Stat(ctx context.Context, id string) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.validID(id) {
		return nil, errNotFound
	}
	info, err := s.root.Lstat(id)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return nil, errNotFound
	}
	return info, err
}

// List excludes temporary files, directories, symlinks, and unrelated files.
func (s mediaDirectory) List(ctx context.Context) ([]mediaFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(s.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var files []mediaFile
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !s.validID(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() {
			files = append(files, mediaFile{ID: entry.Name(), Size: info.Size(), Modified: info.ModTime()})
		}
	}
	return files, ctx.Err()
}

// Remove checks the selected version before unlinking one regular upload file.
// The module serializes this operation against uploads and content saves.
func (s mediaDirectory) Remove(ctx context.Context, id string, version int64) error {
	info, err := s.Stat(ctx, id)
	if err != nil {
		return err
	}
	if info.ModTime().UnixNano() != version {
		return errMediaChanged
	}
	return s.root.Remove(id)
}

// contextWriter lets storage writes stop between chunks.
type contextWriter struct {
	ctx context.Context
	io.Writer
}

// Write stops a staged upload when the request is canceled.
func (w contextWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(p)
}
