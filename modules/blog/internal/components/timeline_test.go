package components

import (
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestTimelineDates(t *testing.T) {
	for input, display := range map[string]string{
		"2023": "2023", "2024-05": "May 2024", "2025-10-18": "Oct 18, 2025", "2024-02-29": "Feb 29, 2024",
		"0001-01": "Jan 0001", "": "", "0000": "", "2024-1": "", "2024-01-1": "", "2025-02-29": "",
		"1900-02-29": "", "2024-04-31": "", "2024-13": "", "2024-00": "", "2024-01-00": "", "2024-01-01T00:00": "",
	} {
		if got := timelineDateLabel(input); got != display {
			t.Errorf("timelineDateLabel(%q) = %q, want %q", input, got, display)
		}
	}
}

func TestTimelineValidation(t *testing.T) {
	item := TimelineMilestone{Date: "2024", Title: "Prototype"}
	tooMany := make([]TimelineMilestone, maxTimelineMilestones+1)
	for i := range tooMany {
		tooMany[i] = item
	}
	for _, source := range []string{
		"", "null", `{"milestones":[]}`, `{"milestones":[{"date":"2024","title":"Prototype","extra":true}]}`,
		writing.JSON(Timeline{Milestones: tooMany}),
		writing.JSON(Timeline{Title: strings.Repeat("x", 241), Milestones: []TimelineMilestone{item}}),
		writing.JSON(Timeline{Style: "custom", Milestones: []TimelineMilestone{item}}),
		writing.JSON(Timeline{Milestones: []TimelineMilestone{{Date: "2023-02-29", Title: item.Title}}}),
		writing.JSON(Timeline{Milestones: []TimelineMilestone{{Date: item.Date, Title: " "}}}),
		writing.JSON(Timeline{Milestones: []TimelineMilestone{{Date: item.Date, Title: item.Title, Detail: strings.Repeat("x", maxMilestoneDetailRunes+1)}}}),
	} {
		_, err := Join("Body", Input{"timeline": source, "componentOrder": `["timeline"]`})
		if !slices.Contains(writing.Fields(err), "timeline") {
			t.Fatalf("invalid component did not identify the timeline field: %v", err)
		}
	}
}

func TestTimelinePalettes(t *testing.T) {
	for _, style := range []string{"", "white", "parchment", "forest", "brick"} {
		source, err := Join("Body", Input{
			"timeline":       writing.JSON(Timeline{Style: style, Milestones: []TimelineMilestone{{Date: "2025", Title: "First version"}}}),
			"componentOrder": `["timeline"]`,
		})
		if err != nil {
			t.Fatal(err)
		}
		rendered, err := Render(source)
		if err != nil {
			t.Fatal(err)
		}
		if style == "" && strings.Contains(string(rendered), "data-timeline-style") ||
			style != "" && !strings.Contains(string(rendered), `data-timeline-style="`+style+`"`) {
			t.Errorf("style %q rendered as %s", style, rendered)
		}
	}
}

func TestTimelineDetailImageReference(t *testing.T) {
	image := strings.Repeat("a", 64) + ".png"
	source, err := Join("Body", Input{
		"timeline":       writing.JSON(Timeline{Milestones: []TimelineMilestone{{Date: "2025", Title: "First version", Detail: "![Screenshot](/images/" + image + ")"}}}),
		"componentOrder": `["timeline"]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	refs, err := MediaReferences(source, "/post/s/example", "")
	if err != nil || !slices.Equal(refs, []string{"/images/" + image}) {
		t.Fatal("timeline images must count as media references", refs, err)
	}
}
