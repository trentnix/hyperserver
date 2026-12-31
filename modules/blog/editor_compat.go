package blog

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"

	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/util"
)

const editorVersionHeader = "X-Blog-Editor-Version"

// Bind fragments and their browser modules to the same embedded sources.
func editorAssetVersion() (string, error) {
	hash := sha256.New()
	for _, root := range []string{"templates", "static/js"} {
		if err := fs.WalkDir(blogModuleFS, root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := blogModuleFS.ReadFile(path)
			if err == nil {
				hash.Write([]byte(path + "\x00"))
				hash.Write(data)
				hash.Write([]byte{0})
			}
			return err
		}); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)[:12]), nil
}

func (m *module) currentEditor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if htmx.IsHtmxRequest(r) && r.Header.Get(editorVersionHeader) != m.site.editorVersion {
			// A stale tab cannot safely swap the new markup, including on Back.
			w.Header().Set(htmx.HeaderRedirect, util.SafeRedirectURL(r.URL.RequestURI(), "/"))
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}
