package components

import (
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestActionLinkValidation(t *testing.T) {
	for _, source := range []string{
		"", "null", `{"label":"View","url":"/page/projects","style":"dark"}`,
		writing.JSON(ActionLink{Label: " ", URL: "/page/projects"}),
		writing.JSON(ActionLink{Label: strings.Repeat("a", 241), URL: "/page/projects"}),
		writing.JSON(ActionLink{Label: "View"}),
	} {
		_, err := Join("Post body", Input{"actionLink": source, "componentOrder": `["action-link"]`})
		if !slices.Contains(writing.Fields(err), "actionLink") {
			t.Fatalf("expected an action link validation error for %q, got %v", source, err)
		}
	}
	for _, destination := range []string{
		"page/projects", "javascript:alert(1)", "//example.test", "/%2Fexample.test",
		`/\example.test`, "/%5Cexample.test", "/bad%2", "https://user@example.test/", "https://example.test:65536/",
		"/" + strings.Repeat("é", 400),
	} {
		if _, err := parseActionLink(writing.JSON(ActionLink{Label: "View", URL: destination})); err == nil {
			t.Errorf("accepted invalid destination %q", destination)
		}
	}
}
