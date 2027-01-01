package components

import (
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestCalloutValidation(t *testing.T) {
	for _, source := range []string{
		"null", `{"body":"Note","style":"warning"}`, `{"body":"Note","style":"amber-rail"}`, `{"body":"Note","style":"honey-fill"}`,
		writing.JSON(Callout{Title: "Heading only", Body: " \n\t"}),
		writing.JSON(Callout{Title: strings.Repeat("a", 241), Body: "Text"}),
		writing.JSON(Callout{Body: strings.Repeat("a", 20001)}),
	} {
		_, err := Join("Post body", Input{"callout": source})
		if !slices.Contains(writing.Fields(err), "callout") {
			t.Fatalf("expected a callout validation error: %v", err)
		}
	}
}
