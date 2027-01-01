package components

import (
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestExpandableDetailsValidation(t *testing.T) {
	for _, source := range []string{
		"null", `{"title":"One","body":"Two","open":true}`,
		writing.JSON(Details{Title: " ", Body: "Details"}),
		writing.JSON(Details{Title: "Title", Body: " \n\t"}),
		writing.JSON(Details{Title: strings.Repeat("a", 241), Body: "Details"}),
		writing.JSON(Details{Title: "Title", Body: strings.Repeat("a", 20001)}),
	} {
		_, err := Join("Post body", Input{"details": source})
		if !slices.Contains(writing.Fields(err), "details") {
			t.Fatalf("expected a details validation error: %v", err)
		}
	}
}
