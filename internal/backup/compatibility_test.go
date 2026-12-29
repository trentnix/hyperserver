package backup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dbsqlite "github.com/trentnix/hyperserver/pkg/database/sqlite"
)

const imageOnlyBlogSchemaChange = `ALTER TABLE blog_post_media RENAME TO blog_post_images;
ALTER TABLE blog_page_media RENAME TO blog_page_images;
DROP INDEX blog_post_media_url;
DROP INDEX blog_page_media_url;
CREATE INDEX blog_post_images_url ON blog_post_images(url,version_id);
CREATE INDEX blog_page_images_url ON blog_page_images(url,version_id);
ALTER TABLE blog_media DROP COLUMN checksum;
ALTER TABLE blog_media DROP COLUMN uploaded_at;
ALTER TABLE blog_media DROP COLUMN size_bytes;
ALTER TABLE blog_media DROP COLUMN content_type;`

func TestIncompatibleBackupsLeaveOriginalsUntouched(t *testing.T) {
	cfg, configPath := fixture(t)
	archive := filepath.Join(t.TempDir(), "valid.zip")
	if err := Create(t.Context(), cfg, configPath, archive); err != nil {
		t.Fatal(err)
	}
	originals := map[string][]byte{}
	for _, name := range []string{"accounts.db", "blog.db", "uploads/test.png", "config.yaml", "modules/blog/config.yaml"} {
		filename := filepath.Join(cfg.App.WorkingDirectory, name)
		data, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		originals[filename] = data
	}
	for _, role := range []struct{ name, file, table string }{
		{"blog", "databases/blog.db", "blog_schema_version"},
		{"accounts", "databases/accounts.db", "hyperserver_account_version"},
		{"sessions", "databases/accounts.db", "hyperserver_session_version_sessions"},
	} {
		changes := []string{
			"UPDATE %s SET version=0", "UPDATE %s SET version=2", "UPDATE %s SET version=3",
			"UPDATE %s SET dirty=true", "DROP TABLE %s", "DELETE FROM %s",
			"INSERT INTO %s VALUES (2, false)", "UPDATE %s SET version=NULL",
			"UPDATE %s SET dirty=NULL", "ALTER TABLE %s RENAME COLUMN version TO missing",
		}
		for i := range changes {
			changes[i] = fmt.Sprintf(changes[i], role.table)
		}
		if role.name == "blog" {
			changes = append(changes, imageOnlyBlogSchemaChange, "DROP INDEX blog_post_media_url", "ALTER TABLE blog_media DROP COLUMN size_bytes")
		}
		for _, change := range changes {
			t.Run(role.name+"/"+change, func(t *testing.T) {
				extracted, _ := unpack(t, archive)
				filename := filepath.Join(extracted, filepath.FromSlash(role.file))
				db, err := dbsqlite.Open(filename)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.ExecContext(t.Context(), change)
				closeErr := db.Close()
				if err != nil || closeErr != nil {
					t.Fatal(err, closeErr)
				}
				data, err := os.ReadFile(filename)
				if err != nil {
					t.Fatal(err)
				}
				bad := filepath.Join(t.TempDir(), "incompatible.zip")
				rewriteArchive(t, archive, bad, func(name string, original []byte) (string, []byte, os.FileMode) {
					if name == role.file {
						return name, data, 0600
					}
					if name == "manifest.json" {
						var m manifest
						if err := json.Unmarshal(original, &m); err != nil {
							t.Fatal(err)
						}
						for i := range m.Files {
							if m.Files[i].Path == role.file {
								digest := sha256.Sum256(data)
								m.Files[i].Size, m.Files[i].SHA256 = int64(len(data)), hex.EncodeToString(digest[:])
							}
						}
						original, err = json.Marshal(m)
						if err != nil {
							t.Fatal(err)
						}
					}
					return name, original, 0600
				})
				before, err := os.ReadFile(bad)
				if err != nil {
					t.Fatal(err)
				}
				if err := Verify(t.Context(), bad); err == nil || !strings.Contains(err.Error(), "incompatible "+role.name+" backup") {
					t.Fatalf("compatibility error = %v", err)
				}
				after, err := os.ReadFile(bad)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("verification changed the archive", err)
				}
				for filename, before := range originals {
					after, err := os.ReadFile(filename)
					if err != nil || !bytes.Equal(before, after) {
						t.Fatal("verification changed source data", filename, err)
					}
				}
			})
		}
	}
}

func TestBackupCompatibilityCustomSessionTable(t *testing.T) {
	const table = `custom"sessions`
	t.Setenv("HYPERSERVER_HTTP_SESSION_STORES__sqliteStore__sessionTable", table)
	cfg, configPath := fixture(t)
	if cfg.HTTP.Session.Stores["sqlitestore"]["sessionTable"] != table {
		t.Fatal("custom session table was not selected")
	}
	archive := filepath.Join(t.TempDir(), "custom.zip")
	if err := Create(t.Context(), cfg, configPath, archive); err != nil {
		t.Fatal(err)
	}
	if err := Verify(t.Context(), archive); err != nil {
		t.Fatal(err)
	}
}

func TestIncompatibleSourceDoesNotPublishBackup(t *testing.T) {
	for _, change := range []string{`UPDATE blog_schema_version SET version=2`, imageOnlyBlogSchemaChange} {
		t.Run(change, func(t *testing.T) {
			cfg, configPath := fixture(t)
			filename := filepath.Join(cfg.App.WorkingDirectory, "blog.db")
			db, err := dbsqlite.Open(filename)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.ExecContext(t.Context(), change)
			closeErr := db.Close()
			if err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
			before, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(t.TempDir(), "incompatible.zip")
			if err := Create(t.Context(), cfg, configPath, destination); err == nil || !strings.Contains(err.Error(), "incompatible blog backup") {
				t.Fatalf("backup error = %v", err)
			}
			if _, err := os.Stat(destination); !os.IsNotExist(err) {
				t.Fatal("incompatible backup was published", err)
			}
			after, err := os.ReadFile(filename)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("failed backup changed source data", err)
			}
		})
	}
}
