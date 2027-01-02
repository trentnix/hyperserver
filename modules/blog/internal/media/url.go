package media

import (
	"net/url"
	"path"
	"strings"
)

// URL returns the site-relative path for a validated download or image ID.
func URL(id string) string {
	if ValidDownloadID(id) {
		return "/files/" + id
	}
	return "/images/" + id
}

// ReferenceURL normalizes upload references for lookup. Queries and fragments
// do not change the file. A host is retained so foreign URLs cannot expose uploads.
func ReferenceURL(raw, contentPath string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Opaque != "" || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if u.Scheme != "" && u.Host == "" {
		return ""
	}
	u = (&url.URL{Path: contentPath}).ResolveReference(u)
	u.Path = path.Clean(u.Path)
	if !strings.HasPrefix(u.Path, "/images/") && !strings.HasPrefix(u.Path, "/files/") {
		return ""
	}
	if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		u.Host = u.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	}
	u.Scheme, u.RawPath, u.RawQuery, u.Fragment, u.RawFragment = "", "", "", "", ""
	u.ForceQuery = false
	u.Host = strings.ToLower(u.Host)
	return u.String()
}
