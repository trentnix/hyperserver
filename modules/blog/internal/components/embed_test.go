package components

import (
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestEmbedValidation(t *testing.T) {
	for _, input := range []string{"http://widgets.example.test", "https://*.example.test", "https://widgets.example.test:8443",
		"https://widgets.example.test/path", "https://widgets.example.test/?", "https://widgets.example.test/#", "https://user@widgets.example.test"} {
		if _, err := ParseEmbedOrigins([]string{input}); err == nil {
			t.Errorf("accepted embed origin %q", input)
		}
	}
	origins, err := ParseEmbedOrigins([]string{"https://WIDGETS.example.test:443/", "https://widgets.example.test"})
	if _, ok := origins["widgets.example.test"]; err != nil || len(origins) != 1 || !ok {
		t.Fatalf("expected a single normalized origin, got %v, %v", origins, err)
	}
	for _, tc := range []struct {
		url, title, field string
	}{
		{"http://widgets.example.test/demo", "Widget", "embed.url"},
		{"https://foo@example.test/demo", "Widget", "embed.url"},
		{"https://widgets.example.test:8080/demo", "Widget", "embed.url"},
		{testEmbedURL, " ", "embed.title"},
		{testEmbedURL, strings.Repeat("📊", 241), "embed.title"},
	} {
		if _, err := parseEmbed(writing.JSON(Embed{URL: tc.url, Title: tc.title})); !slices.Equal(writing.Fields(err), []string{"embed", tc.field}) {
			t.Errorf("expected %s validation for %q: %v", tc.field, tc.url, err)
		}
	}
	if _, err := parseEmbed(`{"url":"https://widgets.example.test/demo","title":"Widget","html":"<iframe>"}`); err == nil {
		t.Fatal("accepted unsupported embed fields")
	}
}

func TestEmbedURLLength(t *testing.T) {
	const prefix = "https://widgets.example.test/"
	repeated := (maxEmbedURLBytes - len(prefix)) / len("%C3%A9")
	tail := strings.Repeat("a", maxEmbedURLBytes-len(prefix)-repeated*len("%C3%A9"))
	atLimit := prefix + strings.Repeat("é", repeated) + tail
	e, err := parseEmbed(writing.JSON(Embed{URL: atLimit, Title: "Chart"}))
	if err != nil || len(e.URL) != maxEmbedURLBytes {
		t.Fatalf("expected a normalized URL at the limit: %v", err)
	}
	if saved, err := parseEmbed(e.EditorSource()); err != nil || e.URL != saved.URL {
		t.Fatalf("the accepted URL must survive a round trip: %v", err)
	}
	if _, err := parseEmbed(writing.JSON(Embed{URL: atLimit + "a", Title: "Chart"})); !slices.Equal(writing.Fields(err), []string{"embed", "embed.url"}) {
		t.Fatalf("expected a URL error after normalization: %v", err)
	}
}

func TestEmbedDescription(t *testing.T) {
	e := Embed{URL: testEmbedURL, Title: "Chart", Description: strings.Repeat("é", maxEmbedDescription)}
	if saved, err := parseEmbed(e.EditorSource()); err != nil || saved.Description != e.Description || !strings.Contains(saved.SearchText(), e.Description) {
		t.Fatalf("the description at the limit must survive a round trip and be searchable: %v", err)
	}
	e.Description += "é"
	if _, err := parseEmbed(e.EditorSource()); !slices.Equal(writing.Fields(err), []string{"embed", "embed.description"}) {
		t.Fatalf("expected a description length error: %v", err)
	}
	e.Description = "  \n  "
	if saved, err := parseEmbed(e.EditorSource()); err != nil || saved.Description != "" {
		t.Fatalf("a whitespace-only description must be treated as empty: %v", err)
	}
}

const testEmbedURL = "https://widgets.example.test/demo?theme=light&scale=2"
