package media

import (
	"os"
	"slices"
	"testing"
)

func TestMP3Validation(t *testing.T) {
	data, err := os.ReadFile("../../testdata/audio.mp3")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture is a generated three-second tone, not a third-party recording.
	if !validMP3(data) {
		t.Fatal("valid tagged MP3 rejected")
	}
	tagSize := int(data[9]) | int(data[8])<<7 | int(data[7])<<14 | int(data[6])<<21
	untagged := data[10+tagSize:]
	if !validMP3(untagged) {
		t.Fatal("valid untagged MP3 rejected")
	}
	for _, invalid := range [][]byte{nil, []byte("ID3"), data[:10], data[:50], []byte("renamed text"), append([]byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7f"), untagged...), append([]byte("ID3\x04\x00\x00\x80\x00\x00\x00"), untagged...), append([]byte("<html>"), data...)} {
		if _, err := ValidateDownload(invalid, "invalid.mp3"); err == nil {
			t.Fatal("invalid MP3 accepted")
		}
	}
	// Check the header combinations used by standard CBR and VBR MP3 encoders.
	for _, version := range []byte{0, 2, 3} {
		for _, sample := range []byte{0, 1, 2} {
			for _, rate := range []byte{1, 9, 14} {
				header := []byte{255, 0xe3 | version<<3, rate<<4 | sample<<2, 0}
				frame := make([]byte, mp3FrameSize(header))
				copy(frame, header)
				if !validMP3(append(slices.Clone(frame), frame...)) {
					t.Fatalf("version %d, sample %d, rate %d rejected", version, sample, rate)
				}
			}
		}
	}
	for length := 0; length < len(data); length += 17 {
		validMP3(data[:length]) // Truncated input must never panic.
	}
}
