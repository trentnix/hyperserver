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

type fileDownloadStore struct{ mediaDirectory }

func openDownloadStore(uploads *os.Root) (*fileDownloadStore, error) {
	if err := uploads.MkdirAll("files", 0700); err != nil {
		return nil, err
	}
	root, err := uploads.OpenRoot("files")
	if err != nil {
		return nil, err
	}
	return &fileDownloadStore{mediaDirectory{root: root, validID: media.ValidDownloadID}}, nil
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
