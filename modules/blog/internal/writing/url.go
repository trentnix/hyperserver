package writing

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// WebURL checks the syntax of an absolute HTTP or HTTPS URL without credentials.
// It does not resolve the host or check whether it is safe to contact.
func WebURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || !utf8.ValidString(raw) || u == nil || u.Opaque != "" || u.User != nil || u.Hostname() == "" ||
		(u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(u.Host, "\\%") {
		return nil, Error("Enter a complete http:// or https:// URL without a username or password.")
	}
	if strings.HasSuffix(u.Host, ":") || strings.ContainsAny(u.Hostname(), " \t\r\n") {
		return nil, Error("Enter a valid destination hostname.")
	}
	return u, nil
}

// LinkURL accepts standard web ports for destinations that may be fetched or embedded.
func LinkURL(raw string) (*url.URL, error) {
	u, err := WebURL(raw)
	if err != nil {
		return nil, err
	}
	if port := u.Port(); port != "" && !(u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443") {
		return nil, Error("Use a URL with the standard HTTP or HTTPS port.")
	}
	return u, nil
}
