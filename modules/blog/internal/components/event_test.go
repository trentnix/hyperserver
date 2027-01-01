package components

import (
	"net/url"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestEventComponent(t *testing.T) {
	allDay := true
	imageID := strings.Repeat("a", 64) + ".png"
	for _, tc := range []struct {
		name  string
		event Event
		want  []string
	}{
		{
			name: "timed",
			event: Event{Title: "Talk <one>", StartDate: "2027-01-12", StartTime: "18:30", EndTime: "20:00",
				TimeZone: "America/Chicago", Location: "<Community hall>", MapURL: "https://maps.example/?pin=hall&zoom=16",
				URL: "https://example.com/event?x=1&y=2", ImageID: imageID, ImageAlt: "The hall <at night>"},
			want: []string{`<h2>Talk &lt;one&gt;</h2>`, `Tuesday, Jan 12, 2027<br><time datetime="2027-01-12T18:30:00-06:00">6:30 PM</time>`, "2027-01-12T20:00:00-06:00", "8:00 PM UTC-06:00", "&lt;Community hall&gt;", "https://example.com/event?x=1&amp;y=2",
				`href="https://maps.example/?pin=hall&amp;zoom=16" target="_blank" rel="noopener" hx-boost="false" aria-label="View map for &lt;Community hall&gt; (opens in a new tab)">View map</a>`,
				`href="/images/` + imageID + `" data-view-image hx-boost="false" aria-label="View event image. The hall &lt;at night&gt;"`,
				`src="/images/` + imageID + `" alt="The hall &lt;at night&gt;"`},
		},
		{
			name: "offset changes across event",
			event: Event{Title: "Overnight event", StartDate: "2027-03-13", StartTime: "22:00",
				EndDate: "2027-03-14", EndTime: "04:00", TimeZone: "America/Chicago"},
			want: []string{"Saturday, Mar 13, 2027 – Sunday, Mar 14, 2027<br>", "10:00 PM UTC-06:00", "4:00 AM UTC-05:00"},
		},
		{
			name:  "historical offset with seconds",
			event: Event{Title: "Historical event", StartDate: "1900-01-01", StartTime: "09:00", TimeZone: "Europe/Paris"},
			want:  []string{`Monday, Jan 1, 1900<br><time datetime="1900-01-01T08:50:39Z">9:00 AM UTC+00:09:21</time>`},
		},
		{
			name:  "all day",
			event: Event{Title: "Open studio", StartDate: "2027-04-16", EndDate: "2027-04-18", AllDay: &allDay},
			want:  []string{`<time datetime="2027-04-16">Friday, Apr 16, 2027</time> – <time datetime="2027-04-18">Sunday, Apr 18, 2027</time><br>All day`},
		},
		{
			name:  "legacy all day",
			event: Event{Title: "Open studio", StartDate: "2027-04-16", Location: "Online"},
			want:  []string{`datetime="2027-04-16"`, "All day", `<p class="event-location">Online</p>`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, err := Join("Body", Input{"event": writing.JSON(tc.event), "componentOrder": `["event"]`})
			if err != nil {
				t.Fatal(err)
			}
			editor := NewEditorForm(source, nil)
			if got := editor.Fields["event"]; got != writing.JSON(tc.event) {
				t.Fatalf("event did not round trip: %s", got)
			}
			html, err := Render(source)
			if err != nil {
				t.Fatal(err)
			}
			for _, fragment := range tc.want {
				if !strings.Contains(string(html), fragment) {
					t.Fatalf("missing %q in %s", fragment, html)
				}
			}
			if !strings.Contains(string(html), `class="event-link event-calendar-link"`) {
				t.Fatalf("event card did not offer a calendar download: %s", html)
			}
			feed, err := renderFeed(source, &url.URL{Scheme: "https", Host: "blog.example", Path: "/post/s/event"})
			if err != nil || !strings.Contains(string(feed), tc.event.StartDate) {
				t.Fatalf("expected event dates in feed: %s, %v", feed, err)
			}
			if strings.Contains(string(feed), "data:text/calendar") {
				t.Fatal("feeds must omit the browser download link")
			}
			if tc.event.ImageID != "" {
				for _, attr := range []string{"href", "src"} {
					if !strings.Contains(string(feed), attr+`="https://blog.example/images/`+imageID+`"`) {
						t.Fatalf("expected an absolute event image %s in feed: %s", attr, feed)
					}
				}
			}
			if strings.Contains(string(feed), ">View map</a>") != (tc.event.MapURL != "") {
				t.Fatalf("unexpected map link in feed: %s", feed)
			}
			if text := SearchText(source); !strings.Contains(text, "\n"+tc.event.Title) || !strings.Contains(text, tc.event.StartDate) || strings.Contains(text, `"startDate"`) {
				t.Fatalf("unexpected event search text: %s", text)
			}
		})
	}
}

func TestSavedEventWithChangedTimeZoneRules(t *testing.T) {
	event := Event{Title: "Opening", StartDate: "2027-03-14", StartTime: "01:30", TimeZone: "America/Chicago"}
	source, err := Join("Body", Input{"event": writing.JSON(event), "video": `{"url":"https://youtu.be/M7lc1UVf-VE"}`})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a clock time that was valid when saved and is now skipped.
	source = strings.Replace(source, `"startTime":"01:30"`, `"startTime":"02:30"`, 1)
	rendered, err := Render(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{`class="event-component"`, `datetime="2027-03-14T02:30:00"`, "2:30 AM</time> · America/Chicago", `class="video-component"`} {
		if !strings.Contains(string(rendered), fragment) {
			t.Fatalf("missing %q in %s", fragment, rendered)
		}
	}
	if strings.Contains(string(rendered), "data:text/calendar") {
		t.Fatal("a saved clock time that no longer resolves must omit the calendar download")
	}
	event.StartTime = "02:30"
	if got := NewEditorForm(source, nil).Fields["event"]; got != writing.JSON(event) {
		t.Fatalf("the editor must preserve the saved wall time: %s", got)
	}
	if _, err := parseEvent(writing.JSON(event)); err == nil || strings.Join(writing.Fields(err), " ") != "event event.startTime" {
		t.Fatalf("editing the skipped time must identify the start time: %v", err)
	}
}

func TestEventValidation(t *testing.T) {
	allDay, timed := true, false
	valid := Event{Title: "Talk", StartDate: "2027-01-12", StartTime: "09:30", TimeZone: "America/Chicago"}
	for _, tc := range []struct {
		name string
		edit func(*Event)
		want string
	}{
		{"missing name", func(e *Event) { e.Title = " " }, "event name"},
		{"invalid date", func(e *Event) { e.StartDate = "2027-02-29" }, "start date"},
		{"invalid zone", func(e *Event) { e.TimeZone = "Local" }, "time zone"},
		{"skipped time", func(e *Event) { e.StartDate, e.StartTime = "2027-03-14", "02:30" }, "skipped"},
		{"repeated time", func(e *Event) { e.StartDate, e.StartTime = "2027-11-07", "01:30" }, "occurs twice"},
		{"end before start", func(e *Event) { e.EndTime = "09:00" }, "after the start time"},
		{"end date without end time", func(e *Event) { e.EndDate = "2027-01-13" }, "Enter an end time"},
		{"end time without start time", func(e *Event) { e.StartTime, e.EndTime = "", "10:00" }, "Enter a start time"},
		{"timed event missing time", func(e *Event) { e.AllDay, e.StartTime = &timed, "" }, "Enter a start time or select All day"},
		{"all-day event with time", func(e *Event) { e.AllDay = &allDay }, "Clear the start time"},
		{"invalid image", func(e *Event) { e.ImageID = "../example.png" }, "Choose an uploaded image"},
		{"long image description", func(e *Event) { e.ImageAlt = strings.Repeat("a", 501) }, "at most 500 characters"},
		{"unsafe link", func(e *Event) { e.URL = "javascript:alert(1)" }, "https://"},
		{"map link without location", func(e *Event) { e.MapURL = "https://maps.example/" }, "Enter a location for the map link"},
		{"unsafe map link", func(e *Event) { e.Location, e.MapURL = "Community hall", "javascript:alert(1)" }, "https://"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := valid
			tc.edit(&value)
			if _, err := parseEvent(writing.JSON(value)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
	for _, source := range []string{"", "null", `{"unexpected":true}`} {
		if _, err := Join("Body", Input{"event": source, "componentOrder": `["event"]`}); err == nil {
			t.Fatalf("accepted invalid event %q", source)
		}
	}
}

func TestEventMapLinkFromWebsite(t *testing.T) {
	for _, tc := range []struct {
		name, website, location, mapLink string
		wantMap                          bool
	}{
		{name: "shared map", website: "https://maps.app.goo.gl/example", location: "Community hall", wantMap: true},
		{name: "direct map", website: "https://www.google.com/maps/place/Community+hall", location: "Community hall", wantMap: true},
		{name: "event website", website: "https://www.google.com/calendar", location: "Community hall"},
		{name: "explicit map", website: "https://maps.app.goo.gl/venue", location: "Community hall", mapLink: "https://maps.example/entrance"},
		{name: "no location", website: "https://maps.app.goo.gl/example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := Event{Title: "Open studio", StartDate: "2027-04-16", Location: tc.location, URL: tc.website, MapURL: tc.mapLink}
			source := "```post-components\n" + writing.JSON(map[string]any{
				"version": 2, "components": []map[string]any{{"type": "event", "event": event}},
			}) + "\n```"
			if tc.wantMap {
				event.MapURL, event.URL = event.URL, ""
			}
			if got := NewEditorForm(source, nil).Fields["event"]; got != writing.JSON(event) {
				t.Fatalf("unexpected Event editor source: %s", got)
			}
			rendered, err := Render(source)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rendered), ">View map</a>") != (event.MapURL != "") ||
				strings.Contains(string(rendered), ">Event details</a>") != (event.URL != "") {
				t.Fatalf("unexpected Event link labels: %s", rendered)
			}
		})
	}
}
