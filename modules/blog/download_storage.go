package blog

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/trentnix/hyperserver/modules/blog/internal/media"
)

// downloadStore stores immutable attachments separately from generated images.
// The caller owns every returned file and must close it.
type downloadStore interface {
	Put(context.Context, []byte, string) (string, error)
	Open(context.Context, string) (*os.File, error)
	Stat(context.Context, string) (fs.FileInfo, error)
}

type fileDownloadStore struct{ root *os.Root }

func openDownloadStore(uploads *os.Root) (*fileDownloadStore, error) {
	if err := uploads.MkdirAll("files", 0700); err != nil {
		return nil, err
	}
	root, err := uploads.OpenRoot("files")
	if err != nil {
		return nil, err
	}
	return &fileDownloadStore{root}, nil
}

func (s *fileDownloadStore) Put(ctx context.Context, data []byte, extension string) (string, error) {
	id := media.DownloadID(data, extension)
	if !media.ValidDownloadID(id) {
		return "", errors.New("invalid download type")
	}
	temporary := ".upload-" + rand.Text()
	file, err := s.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer s.root.Remove(temporary)
	defer file.Close()
	if _, err := io.Copy(contextWriter{ctx, file}, bytes.NewReader(data)); err != nil {
		return "", err
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Linking publishes without replacing existing bytes or changing their date.
	if err := s.root.Link(temporary, id); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	stored, err := s.Open(ctx, id)
	if err != nil {
		return "", err
	}
	return id, stored.Close()
}

func (s *fileDownloadStore) Open(ctx context.Context, id string) (*os.File, error) {
	if _, err := s.Stat(ctx, id); err != nil {
		return nil, err
	}
	return s.root.Open(id)
}

func (s *fileDownloadStore) Stat(ctx context.Context, id string) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !media.ValidDownloadID(id) {
		return nil, errNotFound
	}
	info, err := s.root.Lstat(id)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	return info, nil
}

// downloadMedia shares the existing cleanup boundary without exposing attachments
// as image-library choices. Both directories remain under the backup uploads root.
type downloadMedia struct {
	images mediaStore
	files  *fileDownloadStore
}

func (s downloadMedia) List(ctx context.Context) ([]mediaFile, error) {
	images, err := s.images.List(ctx)
	if err != nil {
		return nil, err
	}
	files, err := s.files.List(ctx)
	return append(images, files...), err
}

func (s downloadMedia) Remove(ctx context.Context, id string, version int64) error {
	if media.ValidImageID(id) {
		return s.images.Remove(ctx, id, version)
	}
	if !media.ValidDownloadID(id) {
		return errNotFound
	}
	file, err := s.files.Open(ctx, id)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	file.Close()
	if err != nil {
		return err
	}
	if info.ModTime().UnixNano() != version {
		return errMediaChanged
	}
	return s.files.root.Remove(id)
}

func (s *fileDownloadStore) List(ctx context.Context) ([]mediaFile, error) {
	entries, err := fs.ReadDir(s.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var files []mediaFile
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !media.ValidDownloadID(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files = append(files, mediaFile{ID: entry.Name(), Size: info.Size(), Modified: info.ModTime()})
	}
	return files, nil
}

func (f mediaFile) IsDownload() bool { return media.ValidDownloadID(f.ID) }
