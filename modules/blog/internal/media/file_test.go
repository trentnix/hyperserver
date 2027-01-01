package media

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestDownloadValidation(t *testing.T) {
	var zipped bytes.Buffer
	archive := zip.NewWriter(&zipped)
	part, _ := archive.Create("../not-extracted.txt")
	part.Write([]byte("archive contents"))
	archive.Close()
	for _, tc := range []struct {
		name  string
		data  []byte
		valid bool
	}{
		{"notes.txt", []byte("Plain text\nwith Unicode: café"), true},
		{"empty.txt", nil, true},
		{"guide.PDF", []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n"), true},
		{"archive.zip", zipped.Bytes(), true},
		{"script.txt", []byte("<html><script>alert(1)</script>"), false},
		{"binary.txt", []byte{0, 1, 2}, false},
		{"invalid.txt", []byte{255}, false},
		{"notes.pdf", []byte("renaming text does not make a PDF"), false},
		{"broken.pdf", []byte("%PDF-1.7\n"), false},
		{"broken.zip", []byte("PK\x03\x04"), false},
		{"notes.html", []byte("plain text"), false},
		{"large.txt", bytes.Repeat([]byte("x"), MaxDownloadBytes+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extension, err := ValidateDownload(tc.data, tc.name)
			if (err == nil) != tc.valid {
				t.Fatalf("extension %q, error %v", extension, err)
			}
		})
	}
}
