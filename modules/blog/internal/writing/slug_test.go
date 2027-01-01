package writing

import (
	"strings"
	"testing"
)

// TestSlugFromTitle covers normalization, empty results, and the URL length limit.
func TestSlugFromTitle(t *testing.T) {
	for _, test := range []struct{ title, want string }{
		{"Hello World", "hello-world"},
		{"  Go & HTMX: a practical guide!  ", "go-htmx-a-practical-guide"},
		{"Version 2.0 -- Update", "version-2-0-update"},
		{"Tabs\tand\nlines", "tabs-and-lines"},
		{"Hello 世界", "hello"},
		{"İGo Kit", "go-it"},
		{"世界", ""},
		{" !!! ", ""},
		{"", ""},
		{strings.Repeat("A", 240), strings.Repeat("a", 120)},
		{strings.Repeat("a", 119) + " -- end", strings.Repeat("a", 119)},
	} {
		t.Run(test.title, func(t *testing.T) {
			got := SlugFromTitle(test.title)
			if got != test.want || got != "" && !ValidSlug(got) {
				t.Fatalf("slugFromTitle(%q) = %q, want %q", test.title, got, test.want)
			}
		})
	}
}

// TestNumberedSlug leaves room for the suffix without trailing or repeated hyphens.
func TestNumberedSlug(t *testing.T) {
	for _, test := range []struct {
		base   string
		number int
		want   string
	}{
		{"my-post", 2, "my-post-2"},
		{"my-post-2", 3, "my-post-2-3"},
		{strings.Repeat("a", 120), 10, strings.Repeat("a", 117) + "-10"},
		{strings.Repeat("a", 117) + "-bc", 2, strings.Repeat("a", 117) + "-2"},
	} {
		got := NumberedSlug(test.base, test.number)
		if got != test.want || !ValidSlug(got) {
			t.Errorf("numberedSlug(%q, %d) = %q, want %q", test.base, test.number, got, test.want)
		}
	}
}
