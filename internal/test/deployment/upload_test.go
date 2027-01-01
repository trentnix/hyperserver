package deployment

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestUploadTemporaryStorageConfiguration(t *testing.T) {
	data, err := os.ReadFile("../../../deploy/local/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			ReadOnly bool `yaml:"read_only"`
			Tmpfs    []string
		}
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"edge", "app"} {
		service := compose.Services[name]
		if !service.ReadOnly || !slices.Contains(service.Tmpfs, "/tmp:size=64m,mode=1777") {
			t.Errorf("%s needs bounded, writable temporary upload storage", name)
		}
	}
}

func TestDeploymentUpload(t *testing.T) {
	dir, client := deployment(t)
	command(t, dir, "docker", "compose", "up", "-d", "--wait")
	loginAdministrator(t, client)
	t.Run("image", func(t *testing.T) { checkImageUpload(t, client) })
	t.Run("attachment", func(t *testing.T) { checkAttachmentUpload(t, client) })
	t.Run("proxy", func(t *testing.T) { checkProxyLimits(t, client) })
}

// Stop at the first response so Nginx checks the declared request size
// before the blog receives any data. Keep accepted requests open until cleanup.
func checkProxyLimits(t *testing.T, client *http.Client) {
	const headers = "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Length: %d\r\nExpect: 100-continue\r\n\r\n"
	host := strings.TrimPrefix(origin, "https://")
	dialer := tls.Dialer{Config: client.Transport.(*http.Transport).TLSClientConfig}
	deadline := time.Now().Add(client.Timeout)
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	expect := func(path string, size, want int) {
		t.Helper()
		conn, err := dialer.DialContext(ctx, "tcp", host)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(conn, headers, path, host, size); err != nil {
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("%s with %d bytes: got %d, want %d", path, size, response.StatusCode, want)
		}
	}

	const defaultLimit = 10 << 20
	const attachmentLimit = 34 << 20
	expect("/post/images/upload", defaultLimit, http.StatusContinue)
	expect("/post/images/upload", defaultLimit+1, http.StatusRequestEntityTooLarge)
	expect("/post/files/upload/extra", defaultLimit+1, http.StatusRequestEntityTooLarge)
	expect("/post/files/upload", attachmentLimit+1, http.StatusRequestEntityTooLarge)
	expect("/post/files/upload", attachmentLimit, http.StatusContinue)
	expect("/post/files/upload", attachmentLimit, http.StatusTooManyRequests)
}

func checkImageUpload(t *testing.T, client *http.Client) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 640))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	var original bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&original, img); err != nil {
		t.Fatal(err)
	}
	if original.Len() <= 1<<20 || original.Len() > maxResponseBytes {
		t.Fatalf("fixture must exceed multipart memory threshold: %d bytes", original.Len())
	}
	response, message := upload(t, client, "/media/upload", "image", "large-upload.png", original.Bytes())
	location := response.Header.Get("Location")
	if response.StatusCode != http.StatusSeeOther || !strings.HasPrefix(location, "/media/") {
		t.Fatalf("image upload: %d %s", response.StatusCode, message)
	}
	response, downloaded := request(t, client, "/images/"+strings.TrimPrefix(location, "/media/")+"?variant=original", nil, false, false)
	if response.StatusCode != http.StatusOK || downloaded != original.String() {
		t.Fatal("uploaded original was not preserved")
	}
}

func checkAttachmentUpload(t *testing.T, client *http.Client) {
	const limit = 32 << 20
	file := bytes.Repeat([]byte("x"), limit+1)
	response, message := upload(t, client, "/post/files/upload", "file", "notes.txt", file)
	if response.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(message, "32 MiB") {
		t.Fatalf("oversized attachment: %d %s", response.StatusCode, message)
	}
	file = file[:limit]
	response, message = upload(t, client, "/post/files/upload", "file", "notes.txt", file)
	var entry struct {
		ID   string
		Size int
	}
	if response.StatusCode != http.StatusOK || json.Unmarshal([]byte(message), &entry) != nil ||
		entry.Size != limit || entry.ID != fmt.Sprintf("%x.txt", sha256.Sum256(file)) {
		t.Fatalf("maximum-size attachment: %d %s", response.StatusCode, message)
	}
}

func upload(t *testing.T, client *http.Client, path, field, name string, data []byte) (*http.Response, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, origin+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r.Header.Set("Origin", origin)
	return doRequest(t, client, r)
}
