package writing

import (
	"strconv"
	"strings"
)

// ValidID checks the base32 identifiers shared by posts, pages and series.
func ValidID(id string) bool {
	return len(id) == 26 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

// SlugFromTitle uses lowercase ASCII letters and digits, separates other runs
// with hyphens, and caps the result at 120 bytes. An empty result needs a custom slug.
func SlugFromTitle(title string) string {
	slug := make([]byte, 0, 120)
	for _, ch := range title {
		if len(slug) == 120 {
			break
		}
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' {
			slug = append(slug, byte(ch))
		} else if len(slug) > 0 && slug[len(slug)-1] != '-' {
			slug = append(slug, '-')
		}
	}
	return strings.TrimRight(string(slug), "-")
}

// NumberedSlug appends a collision suffix to a valid base without exceeding 120 bytes.
func NumberedSlug(base string, number int) string {
	suffix := "-" + strconv.Itoa(number)
	if len(base)+len(suffix) > 120 {
		base = base[:120-len(suffix)]
	}
	return strings.TrimRight(base, "-") + suffix
}

// ValidSlug accepts lowercase ASCII letters and digits separated by single hyphens,
// with no leading or trailing hyphen and a maximum length of 120 bytes.
func ValidSlug(slug string) bool {
	if slug == "" || len(slug) > 120 || strings.HasPrefix(slug, "-") || strings.HasSuffix(slug, "-") || strings.Contains(slug, "--") {
		return false
	}
	for _, ch := range slug {
		if !(ch >= 'a' && ch <= 'z') && !(ch >= '0' && ch <= '9') && ch != '-' {
			return false
		}
	}
	return true
}
