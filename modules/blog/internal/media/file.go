// Package media handles blog upload formats, identifiers and file limits.
package media

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/routing"
)

// MaxDownloadBytes limits a single downloadable file, including audio.
const MaxDownloadBytes = 32 * routing.MiB

// DownloadType returns the content type for a supported file extension,
// or an empty string for an unknown extension.
func DownloadType(id string) string {
	switch filepath.Ext(id) {
	case ".mp3":
		return "audio/mpeg"
	case ".pdf":
		return "application/pdf"
	case ".zip":
		return "application/zip"
	case ".txt":
		return "text/plain; charset=utf-8"
	}
	return ""
}

// ValidDownloadID checks the digest and extension format without reading the file.
func ValidDownloadID(id string) bool {
	digest, extension, ok := strings.Cut(id, ".")
	if !ok || len(digest) != 64 || (extension != "pdf" && extension != "zip" && extension != "txt" && extension != "mp3") {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil && digest == strings.ToLower(digest) && !strings.ContainsAny(id, `/\`)
}

// ValidateDownload checks file signatures and structure, never the submitted MIME
// type. ZIP entries are not extracted. MP3 checks do not decode the recording.
func ValidateDownload(data []byte, filename string) (string, error) {
	if len(data) > MaxDownloadBytes {
		return "", writing.Error("Choose a file of at most 32 MiB.")
	}
	extension := strings.ToLower(filepath.Ext(filename))
	valid := false
	switch extension {
	case ".mp3":
		valid = validMP3(data)
	case ".pdf":
		valid = len(data) >= 9 && bytes.HasPrefix(data, []byte("%PDF-")) &&
			(data[5] == '1' || data[5] == '2') && data[6] == '.' && data[7] >= '0' && data[7] <= '9' &&
			bytes.Contains(data[max(0, len(data)-1024):], []byte("%%EOF"))
	case ".zip":
		_, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		valid = err == nil
	case ".txt":
		valid = utf8.Valid(data) && (len(data) == 0 || strings.HasPrefix(http.DetectContentType(data), "text/plain"))
		for _, r := range string(data) {
			if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
				valid = false
				break
			}
		}
	}
	if !valid {
		return "", writing.Error("Choose a valid PDF, ZIP, UTF-8 text, or MP3 file with a .pdf, .zip, .txt, or .mp3 extension.")
	}
	return extension, nil
}

// DownloadID combines the content digest with the dotted extension returned
// by [ValidateDownload].
func DownloadID(data []byte, extension string) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]) + extension
}

// SizeLabel formats a byte count in bytes, KiB or MiB.
func SizeLabel(size int64) string {
	switch {
	case size >= 1024*1024:
		return fmt.Sprintf("%.1f MiB", float64(size)/(1024*1024))
	case size >= 1024:
		return fmt.Sprintf("%.1f KiB", float64(size)/1024)
	default:
		return fmt.Sprintf("%d B", size)
	}
}
