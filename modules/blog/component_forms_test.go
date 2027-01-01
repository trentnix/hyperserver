package blog

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
)

func TestActionLinkPostAndFeed(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	const extra = "action-link:11111111111111111111111111111111"
	fields := url.Values{
		"title": {"Action link review"}, "slug": {"action-link-review"}, "published": {"on"},
		"content":        {"Before the link.\n\n" + placementMarker("action-link") + "\n\nAfter the link."},
		"componentOrder": {writing.JSON([]string{"action-link", extra})},
		"actionLink":     {writing.JSON(components.ActionLink{Label: " View the projects <archive> ", URL: " /page/projects?tag=go&sort=new#examples "})},
		extra:            {writing.JSON(components.ActionLink{Label: "Open the demo", URL: "https://example.test:8443/demo"})},
	}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusSeeOther)
	post, err := h.blog.posts.GetBySlug(t.Context(), "action-link-review", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(components.SearchText(post.Markdown), "View the projects <archive>") {
		t.Fatal("searchable writing omitted the action label")
	}
	clear(h.cookies)

	page := h.request(http.MethodGet, "/post/s/action-link-review", nil, false)
	requireStatus(t, page, http.StatusOK)
	body := page.Body.String()
	local := `<a class="button-primary" href="/page/projects?tag=go&amp;sort=new#examples"><span>View the projects &lt;archive&gt;</span></a>`
	external := `href="https://example.test:8443/demo" target="_blank" rel="noopener noreferrer" hx-boost="false" aria-label="Open the demo (opens in a new tab)"`
	placed := strings.Index(body, local)
	if placed < 0 || strings.Index(body, "Before the link.") >= placed || strings.Index(body, "After the link.") <= placed ||
		!strings.Contains(body, external) || strings.Count(body, `class="post-action-link"`) != 2 {
		t.Fatal("the page must render both links with the right destinations, tab behavior, and placement")
	}

	response := h.request(http.MethodGet, "/rss", nil, false)
	requireStatus(t, response, http.StatusOK)
	var rss feed
	if err := xml.Unmarshal(response.Body.Bytes(), &rss); err != nil || len(rss.Channel.Items) != 1 {
		t.Fatalf("expected one feed item: %v, %s", err, response.Body)
	}
	content := rss.Channel.Items[0].Content
	if !strings.Contains(content, `<a href="https://blog.example/page/projects?tag=go&amp;sort=new#examples">View the projects &lt;archive&gt;</a>`) ||
		!strings.Contains(content, `<a href="https://example.test:8443/demo">Open the demo</a>`) ||
		strings.Contains(content, `class="post-action-link"`) {
		t.Fatalf("expected plain links with absolute URLs in RSS: %s", content)
	}
}

func TestCalloutPostAndFeed(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	image := mediaUpload(t, h.blog, "Callout image")
	note := components.Callout{
		Title: "  Correction <Nov 20>  ",
		Body:  "Use the **updated** [guide](guide).\n\n![Diagram](/images/" + image.ID + ")\n\n<script>alert(1)</script>",
	}
	fields := url.Values{
		"title": {"Callout review"}, "slug": {"callout-review"}, "published": {"on"},
		"content": {"Before the correction.\n\n" + placementMarker("callout") + "\n\nAfter the correction."},
		"callout": {writing.JSON(note)}, "componentOrder": {`["callout"]`},
	}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusSeeOther)
	post, err := h.blog.posts.GetBySlug(t.Context(), "callout-review", false)
	if err != nil {
		t.Fatal(err)
	}
	search := components.SearchText(post.Markdown)
	if !strings.Contains(search, "Correction <Nov 20>") || !strings.Contains(search, "updated") {
		t.Fatal("searchable writing omitted the callout heading or text")
	}
	clear(h.cookies)
	requireStatus(t, h.request(http.MethodGet, "/images/"+image.ID, nil, false), http.StatusOK)

	page := h.request(http.MethodGet, "/post/s/callout-review", nil, false)
	requireStatus(t, page, http.StatusOK)
	body := page.Body.String()
	before := strings.Index(body, "Before the correction.")
	position := strings.Index(body, `<div class="post-callout" role="note">`)
	if before < 0 || position <= before || position >= strings.Index(body, "After the correction.") ||
		!strings.Contains(body, "<strong>Correction &lt;Nov 20&gt;</strong>") ||
		!strings.Contains(body, "<strong>updated</strong>") || strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatalf("unexpected callout markup: %s", body)
	}

	response := h.request(http.MethodGet, "/rss", nil, false)
	requireStatus(t, response, http.StatusOK)
	var rss feed
	if err := xml.Unmarshal(response.Body.Bytes(), &rss); err != nil || len(rss.Channel.Items) != 1 {
		t.Fatalf("expected one feed item: %v, %s", err, response.Body)
	}
	content := rss.Channel.Items[0].Content
	if !strings.Contains(content, "<strong>Correction &lt;Nov 20&gt;</strong>") ||
		!strings.Contains(content, `<strong>updated</strong> <a href="https://blog.example/post/s/guide">`) {
		t.Fatalf("feed omitted the callout or its resolved link: %s", content)
	}
}

func TestExpandableDetailsPostAndFeed(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	image := mediaUpload(t, h.blog, "Details image")
	details := components.Details{
		Title: "  Measurements <baseline>  ",
		Body:  "**Five** trials. [See notes](notes).\n\n![Baseline](/images/" + image.ID + ")\n\n<script>alert(1)</script>",
	}
	fields := url.Values{
		"title": {"Details review"}, "slug": {"details-review"}, "published": {"on"},
		"content": {"Before details.\n\n" + placementMarker("expandable-details") + "\n\nAfter details."},
		"details": {writing.JSON(details)}, "componentOrder": {`["expandable-details"]`},
	}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusSeeOther)
	post, err := h.blog.posts.GetBySlug(t.Context(), "details-review", false)
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := components.Split(post.Markdown)
	details.Title = strings.TrimSpace(details.Title)
	if err != nil || len(doc.Components) != 1 || doc.Components[0].Content.EditorSource() != writing.JSON(details) {
		t.Fatalf("saved details changed: %v, %v", doc, err)
	}
	if searchable := components.SearchText(post.Markdown); !strings.Contains(searchable, details.Title) || !strings.Contains(searchable, "trials") {
		t.Fatal("searchable writing omitted the title or body")
	}
	refs, err := components.MediaReferences(post.Markdown, "/post/s/details-review", "")
	if err != nil || !slices.Contains(refs, "/images/"+image.ID) {
		t.Fatalf("details image reference missing: %v, %v", refs, err)
	}

	page := h.request(http.MethodGet, "/post/s/details-review", nil, false)
	requireStatus(t, page, http.StatusOK)
	body := page.Body.String()
	collapsed := strings.Index(body, `<details class="expandable-details"><summary>Measurements &lt;baseline&gt;</summary>`)
	if collapsed < 0 || strings.Index(body, "Before details.") >= collapsed || strings.Index(body, "After details.") <= collapsed ||
		!strings.Contains(body, "<strong>Five</strong> trials.") || strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatalf("unexpected reader details markup: %s", body)
	}

	response := h.request(http.MethodGet, "/rss", nil, false)
	requireStatus(t, response, http.StatusOK)
	var rss feed
	if err := xml.Unmarshal(response.Body.Bytes(), &rss); err != nil || len(rss.Channel.Items) != 1 {
		t.Fatalf("expected one feed item: %v, %s", err, response.Body)
	}
	content := rss.Channel.Items[0].Content
	if strings.Contains(content, "<details") || !strings.Contains(content, "<strong>Measurements &lt;baseline&gt;</strong>") ||
		!strings.Contains(content, "<strong>Five</strong> trials.") || !strings.Contains(content, `href="https://blog.example/post/s/notes"`) {
		t.Fatalf("feed did not include expanded details with absolute links: %s", content)
	}
}

func TestTimelinePostAndFeed(t *testing.T) {
	h := registeredBrowserHarness(t)
	h.login(t)
	value := components.Timeline{Title: " Project <milestones> ", Milestones: []components.TimelineMilestone{
		{Date: " 2025-10-18 ", Title: " Version 1.0 ", Detail: "**Released** with a [handout](handout).\n\n<script>alert(1)</script>"},
		{Date: "2025-10", Title: "October preview"},
		{Date: "2025", Title: "Planning"},
		{Date: "2023", Title: "First prototype"},
		{Date: "2025-10-18", Title: "Release notes"},
	}}
	fields := url.Values{
		"title": {"Timeline review"}, "slug": {"timeline-review"}, "published": {"on"},
		"content":        {"Before milestones.\n\n" + placementMarker("timeline") + "\n\nAfter milestones."},
		"componentOrder": {`["timeline"]`},
		"timeline":       {writing.JSON(value)},
	}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusSeeOther)
	post, err := h.blog.posts.GetBySlug(t.Context(), "timeline-review", false)
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := components.Split(post.Markdown)
	if err != nil || len(doc.Components) != 1 {
		t.Fatal("timeline did not persist", err)
	}
	saved := doc.Components[0].Content.(*components.Timeline)
	if saved.Milestones[0].Date != "2025-10-18" || saved.Milestones[0].Title != "Version 1.0" || saved.Milestones[3].Date != "2023" {
		t.Fatal("editor order or normalized fields changed", saved)
	}
	if !strings.Contains(components.SearchText(post.Markdown), "Released") {
		t.Fatal("search omitted timeline detail")
	}
	clear(h.cookies)

	page := h.request(http.MethodGet, "/post/s/timeline-review", nil, false)
	requireStatus(t, page, http.StatusOK)
	body := page.Body.String()
	ordered := []string{
		"Before milestones.", "<h3>Project &lt;milestones&gt;</h3>",
		`<time datetime="2023">2023</time>`, "<strong>First prototype</strong>",
		`<time datetime="2025">2025</time>`, "<strong>Planning</strong>",
		`<time datetime="2025-10">Oct 2025</time>`, "<strong>October preview</strong>",
		`<time datetime="2025-10-18">Oct 18, 2025</time>`, "<strong>Version 1.0</strong>",
		"<strong>Released</strong>", "<strong>Release notes</strong>", "After milestones.",
	}
	for _, expected := range ordered {
		_, remaining, ok := strings.Cut(body, expected)
		if !ok {
			t.Fatalf("missing or out of order: %q", expected)
		}
		body = remaining
	}
	if strings.Contains(page.Body.String(), "<script>alert(1)</script>") {
		t.Fatal("raw HTML was emitted from a Markdown detail")
	}

	response := h.request(http.MethodGet, "/rss", nil, false)
	requireStatus(t, response, http.StatusOK)
	var rss feed
	if err := xml.Unmarshal(response.Body.Bytes(), &rss); err != nil || len(rss.Channel.Items) != 1 {
		t.Fatalf("expected one feed item: %v, %s", err, response.Body)
	}
	item := rss.Channel.Items[0].Content
	if !strings.Contains(item, `<time datetime="2025-10">Oct 2025</time>`) ||
		!strings.Contains(item, `href="https://blog.example/post/s/handout"`) {
		t.Fatalf("RSS must keep dates and resolve detail links: %s", item)
	}
}
