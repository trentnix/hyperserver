package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/trentnix/hyperserver/pkg/imaging"
)

// MaxImageBytes limits the original upload before resizing.
const MaxImageBytes = 8 * 1024 * 1024

// Image groups the original and generated copies stored as one upload.
type Image = imaging.Result

// PrepareImage applies blog limits and translates processing failures into editor messages.
func PrepareImage(ctx context.Context, data []byte) (Image, error) {
	upload, err := imaging.Process(ctx, data, imaging.Options{
		MaxBytes: MaxImageBytes, MaxPixels: 20_000_000,
		DisplaySize: 2048, ThumbnailSize: 480, JPEGQuality: 85,
	})
	switch {
	case errors.Is(err, imaging.ErrByteLimit):
		err = errors.New("Choose an image of at most 8 MiB.")
	case errors.Is(err, imaging.ErrPixelLimit):
		err = errors.New("Images must contain at most 20 million pixels.")
	case errors.Is(err, imaging.ErrFormat):
		err = errors.New("Choose a valid PNG, JPEG, or GIF.")
	case errors.Is(err, imaging.ErrInvalidImage):
		err = errors.New("The image is incomplete or damaged.")
	case errors.Is(err, imaging.ErrOrientation):
		err = errors.New("Unable to read image orientation. Export the image without metadata and try again.")
	case errors.Is(err, imaging.ErrAnimation):
		err = errors.New("Animated PNGs are not supported. Use an animated GIF instead.")
	}
	return upload, err
}

// ImageID lets upload authorization and storage use the same content key.
func ImageID(upload Image) string {
	digest := sha256.Sum256(upload.Original)
	return hex.EncodeToString(digest[:]) + "." + strings.TrimPrefix(upload.MediaType, "image/")
}

// ValidImageID checks the digest and extension format produced by [ImageID].
func ValidImageID(id string) bool {
	digest, extension, ok := strings.Cut(id, ".")
	if !ok || len(digest) != sha256.Size*2 || (extension != "png" && extension != "jpeg" && extension != "gif") {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil && digest == strings.ToLower(digest)
}
