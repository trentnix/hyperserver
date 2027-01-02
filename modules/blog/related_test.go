package blog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"golang.org/x/net/html"
)

func readPostPickerChoices(t *testing.T, w *httptest.ResponseRecorder) postPickerChoices {
	t.Helper()
	requireStatus(t, w, http.StatusOK)
	if w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected a private HTML fragment, got %v", w.Header())
	}
	doc, err := html.Parse(strings.NewReader(w.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	var result postPickerChoices
	for node := range doc.Descendants() {
		var choice relatedChoice
		for _, attr := range node.Attr {
			switch attr.Key {
			case "data-more":
				result.More = true
			case "data-choice-id":
				choice.ID = attr.Val
			case "data-choice-slug":
				choice.Slug = attr.Val
			case "data-choice-state":
				choice.State = attr.Val
			case "data-choice-kind":
				choice.Kind = attr.Val
			case "title":
				choice.Title = attr.Val
			}
		}
		if choice.ID != "" {
			if node.Parent.Data == "template" {
				result.Selected = append(result.Selected, choice)
			} else {
				result.Choices = append(result.Choices, choice)
			}
		}
	}
	return result
}

func relatedSource(t *testing.T, value components.Related) string {
	t.Helper()
	source, err := components.Join("Body", components.Input{"related": writing.JSON(value), "componentOrder": `["related-posts"]`})
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestRepeatedRelatedPosts(t *testing.T) {
	h := registeredHarness(t)
	ctx := t.Context()
	var ids []string
	for i := range components.MaxRelatedLinks + 1 {
		number := strconv.Itoa(i)
		post, err := savePostFixture(h.blog.posts, ctx, Post{Slug: "other-post-" + number, Title: "Other post " + number, Markdown: "Body"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, post.ID)
	}
	extra := "related-posts:" + strings.Repeat("1", 32)
	source, err := components.Join("Body", components.Input{
		"related":        writing.JSON(components.Related{Title: "First group", Posts: ids[:components.MaxRelatedLinks]}),
		extra:            writing.JSON(components.Related{Title: "Second group", Posts: ids[components.MaxRelatedLinks:]}),
		"componentOrder": writing.JSON([]string{"related-posts", extra}),
	})
	if err != nil {
		t.Fatal(err)
	}
	output, err := h.blog.renderWriting(ctx, source, "")
	first, second, found := strings.Cut(string(output), `aria-label="Second group"`)
	if err != nil || !found || !strings.Contains(first, `href="/post/s/other-post-0"`) ||
		strings.Contains(first, `href="/post/s/other-post-12"`) || !strings.Contains(second, `href="/post/s/other-post-12"`) ||
		strings.Contains(second, `href="/post/s/other-post-0"`) {
		t.Fatalf("related links must render in their own component: %s, %v", output, err)
	}
}

func TestRelatedPageLinksFollowPublication(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	ctx := t.Context()
	save := func(page Page) Page {
		t.Helper()
		page.ChildrenDisplay = "hidden"
		updated, err := h.blog.persistPage(ctx, page)
		if err != nil {
			t.Fatal(err)
		}
		return updated
	}
	parent := save(Page{Title: "Parent", Published: true})
	child := save(Page{Title: "Related guide", ParentID: parent.ID, Published: true})
	post, err := h.blog.persistPost(ctx, Post{Title: "Related article", Markdown: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	fields := pageFields("related-links-source", true)
	fields.Set("componentOrder", `["related-posts"]`)
	fields.Set("related", writing.JSON(components.Related{Links: []string{components.RelatedPagePrefix + child.ID, post.ID}}))
	requireStatus(t, h.request(http.MethodPost, "/pages", fields, true), http.StatusOK)
	source, err := h.blog.pageStore.GetPageBySlug(ctx, "related-links-source", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.blog.persistPost(ctx, Post{Title: "Post linking to a page", Markdown: source.Markdown}); err != nil {
		t.Fatal(err)
	}
	check := func(visible bool) {
		t.Helper()
		for _, path := range []string{source.URL(), "/post/s/post-linking-to-a-page", "/rss"} {
			w := h.request(http.MethodGet, path, nil, false)
			requireStatus(t, w, http.StatusOK)
			body := w.Body.String()
			base := ""
			if path == "/rss" {
				base = "https://blog.example"
			}
			if strings.Contains(body, base+child.URL()) != visible {
				t.Fatalf("incorrect visibility for %s in %s", child.URL(), path)
			}
			if path != "/rss" && visible && !strings.Contains(body, `<li><a href="`+child.URL()+`">`+child.Title+`</a></li><li><a href="/post/s/related-article">Related article</a></li>`) {
				t.Fatalf("related order or title changed on %s", path)
			}
		}
	}
	check(true)
	child.Title, child.Slug = "Renamed guide", "renamed-guide"
	child = save(child)
	check(true)
	if rss := h.request(http.MethodGet, "/rss", nil, false).Body.String(); strings.Contains(rss, "/page/related-guide") {
		t.Fatal("feed retained an old page slug")
	}
	parent.Published = false
	parent = save(parent)
	check(false)
	source.Summary = "Edit with a hidden link."
	source = save(source)
	parent.Published = true
	save(parent)
	check(true)
	requireStatus(t, h.submitDelete(t, "/pages/delete/"+child.ID, false), http.StatusSeeOther)
	check(false)
	source.Summary = "Edit with a deleted link."
	source = save(source)
	if got := components.RelatedReferences(source.Markdown); !slices.Equal(got, []string{components.RelatedPagePrefix + child.ID, post.ID}) {
		t.Fatalf("page link changed after deletion: %v", got)
	}
	fields.Set("version", strconv.FormatInt(source.Version, 10))
	fields.Set("related", writing.JSON(components.Related{Links: []string{components.RelatedPagePrefix + source.ID}}))
	w := h.request(http.MethodPost, "/pages/"+source.ID, fields, true)
	requireStatus(t, w, http.StatusUnprocessableEntity)
	if !strings.Contains(w.Body.String(), `data-error-fields="related"`) {
		t.Fatal("self-link validation must identify the related component")
	}
}

func TestRelatedVisibilityAndCurrentLinks(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	ctx := t.Context()
	first, err := h.blog.persistPost(ctx, Post{Title: "First target", Markdown: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.blog.persistPost(ctx, Post{Title: "Second target", Markdown: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	source, err := h.blog.persistPost(ctx, Post{Title: "Related source", Markdown: relatedSource(t, components.Related{Posts: []string{second.ID, first.ID}})})
	if err != nil {
		t.Fatal(err)
	}
	read := func() string {
		t.Helper()
		w := h.request("GET", "/post/s/related-source", nil, false)
		requireStatus(t, w, http.StatusOK)
		return w.Body.String()
	}
	body := read()
	if strings.Index(body, `>Second target</a>`) < 0 || strings.Index(body, `>Second target</a>`) > strings.Index(body, `>First target</a>`) {
		t.Fatal("selected link order changed")
	}
	if strings.Contains(h.request("GET", "/post/s/first-target", nil, false).Body.String(), `class="related-posts"`) {
		t.Fatal("linking a target created a reciprocal component")
	}
	second.Title, second.Slug = "Renamed target", "renamed-target"
	second, err = h.blog.persistPost(ctx, second)
	if err != nil || !strings.Contains(read(), `href="/post/s/renamed-target">Renamed target</a>`) {
		t.Fatal("links did not follow the current title and slug", err)
	}
	feed := h.request("GET", "/rss", nil, false)
	requireStatus(t, feed, http.StatusOK)
	if !strings.Contains(feed.Body.String(), "https://blog.example/post/s/renamed-target") {
		t.Fatal("feed must resolve absolute related links")
	}
	second.Draft = true
	second, err = h.blog.persistPost(ctx, second)
	if err != nil || strings.Contains(read(), `>Renamed target</a>`) {
		t.Fatal("draft target remained visible", err)
	}
	if strings.Contains(h.request("GET", "/rss", nil, false).Body.String(), "renamed-target") {
		t.Fatal("cached feed retained a draft target")
	}
	source.Summary = "Source can still be edited."
	source, err = h.blog.persistPost(ctx, source)
	if err != nil || !slices.Contains(components.RelatedReferences(source.Markdown), second.ID) {
		t.Fatal("editing source must preserve a hidden target", err)
	}
	second.Draft = false
	if second, err = h.blog.persistPost(ctx, second); err != nil || !strings.Contains(read(), `>Renamed target</a>`) {
		t.Fatal("republishing must restore the link", err)
	}
	for _, p := range []Post{first, second} {
		if err := h.blog.posts.Delete(ctx, p.ID, p.Version); err != nil {
			t.Fatal(err)
		}
	}
	h.blog.invalidatePosts()
	if strings.Contains(read(), `class="related-posts"`) {
		t.Fatal("a component with no public targets must disappear")
	}
	source.Summary = "Deleted references remain stored."
	if saved, err := h.blog.persistPost(ctx, source); err != nil || len(components.RelatedReferences(saved.Markdown)) != 2 {
		t.Fatal("deleted targets must not prevent source edits or lose references", err)
	}
}

func TestRelatedFormsAndHistory(t *testing.T) {
	for _, hx := range []bool{false, true} {
		t.Run(strconv.FormatBool(hx), func(t *testing.T) {
			h := registeredHarness(t)
			h.login(t)
			target, err := h.blog.persistPost(t.Context(), Post{Title: "A target", Markdown: "Body"})
			if err != nil {
				t.Fatal(err)
			}
			value := components.Related{Posts: []string{target.ID}}
			fields := url.Values{"title": {"Related form"}, "slug": {"related-form"}, "related": {writing.JSON(value)}, "componentOrder": {`["related-posts"]`}}
			status := http.StatusSeeOther
			if hx {
				status = http.StatusOK
			}
			requireStatus(t, h.request("POST", "/post", fields, hx), status)
			post, err := h.blog.posts.GetBySlug(t.Context(), "related-form", true)
			if err != nil {
				t.Fatal(err)
			}
			versions, err := h.blog.history.ListRevisions(t.Context(), "post", post.ID)
			if err != nil || len(versions) != 1 {
				t.Fatal("missing component revision", err)
			}
			original, err := h.blog.history.GetRevision(t.Context(), "post", post.ID, versions[0].ID)
			if err != nil || !strings.Contains(original.Markdown, target.ID) {
				t.Fatal("revision lost related references", err)
			}
			fields.Set("version", strconv.FormatInt(post.Version, 10))
			for _, source := range []string{"", writing.JSON(components.Related{Posts: []string{post.ID}}), writing.JSON(components.Related{Posts: []string{strings.Repeat("Z", 26)}})} {
				fields.Set("related", source)
				w := h.request("POST", "/post/"+post.ID, fields, hx)
				requireStatus(t, w, http.StatusUnprocessableEntity)
				if !strings.Contains(w.Body.String(), `data-error-fields="related"`) {
					t.Fatal("validation did not identify the component")
				}
			}
			fields.Set("related", writing.JSON(value))
			fields.Set("title", "")
			w := h.request("POST", "/post/"+post.ID, fields, hx)
			requireStatus(t, w, http.StatusUnprocessableEntity)
			if !hx && !strings.Contains(w.Body.String(), target.ID) {
				t.Fatal("ordinary validation discarded submitted links")
			}
			post.Markdown = relatedSource(t, components.Related{Title: "Changed heading", Posts: value.Posts})
			post, err = h.blog.persistPost(t.Context(), post)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.blog.restoreRevisionContent(adminWritingContext(t.Context()), "post", post.ID, post.Version, original); err != nil {
				t.Fatal("unable to restore related content", err)
			}
			restored, err := h.blog.posts.GetByID(t.Context(), post.ID, true)
			if err != nil || restored.Markdown != original.Markdown {
				t.Fatal("restoration changed the component", err)
			}
		})
	}
}

func TestRelatedPrivateChoicesAndReferences(t *testing.T) {
	h := usersHarness(t)
	private, err := h.blog.persistPost(t.Context(), Post{Title: "Private admin target", Markdown: "Secret", Draft: true, AuthorID: "other"})
	if err != nil {
		t.Fatal(err)
	}
	adminCookies := h.cookies
	poster := registeredPoster(t, h)
	own, err := h.blog.persistPost(t.Context(), Post{Title: "My private target", Markdown: "Body", Draft: true, AuthorID: poster.ID})
	if err != nil {
		t.Fatal(err)
	}
	save := func(page Page) Page {
		t.Helper()
		page, err := savePageFixture(h.blog.pageStore, t.Context(), page)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	parent := save(Page{Title: "Page choice parent", Slug: "private-parent"})
	child := save(Page{Title: "Page choice child", Slug: "private-child", ParentID: parent.ID, Published: true})
	grandchild := save(Page{Title: "Locked grandchild", Slug: "private-grandchild", ParentID: child.ID, Published: true})
	public := save(Page{Title: "Page choice public", Slug: "public-page", Published: true, ParentID: h.projectsID})
	for _, slug := range []string{private.Slug, child.Slug} {
		result := readPostPickerChoices(t, h.request("GET", "/post/related?q="+slug, nil, true))
		if len(result.Choices) != 0 {
			t.Errorf("slug search exposed private content: %+v", result)
		}
	}
	query := "/post/related?" + url.Values{"q": {"Page choice"}, "ids": {components.RelatedPagePrefix + child.ID}}.Encode()
	response := h.request(http.MethodGet, query, nil, true)
	result := readPostPickerChoices(t, response)
	if len(result.Selected) != 0 || len(result.Choices) != 1 || result.Choices[0].ID != components.RelatedPagePrefix+public.ID || strings.Contains(response.Body.String(), child.Title) {
		t.Fatalf("poster must see only public pages: %+v", result)
	}
	fields := url.Values{"title": {"Link to a hidden page"}, "componentOrder": {`["related-posts"]`}, "related": {writing.JSON(components.Related{Links: []string{components.RelatedPagePrefix + child.ID}})}}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusUnprocessableEntity)
	w := h.request("GET", "/post/related?q=does-not-match&ids="+private.ID+","+own.ID, nil, true)
	choices := readPostPickerChoices(t, w)
	if len(choices.Selected) != 1 || choices.Selected[0].ID != own.ID || len(choices.Choices) != 0 || strings.Contains(w.Body.String(), private.Title) {
		t.Fatalf("picker leaked private metadata or lost a selection during search: %+v", choices)
	}
	selected := []string{private.ID, own.ID, components.RelatedPagePrefix + parent.ID, components.RelatedPagePrefix + grandchild.ID, components.RelatedPagePrefix + public.ID}
	selectionPath := "/post/related?" + url.Values{"ids": {strings.Join(selected, ",")}}.Encode()
	result = readPostPickerChoices(t, h.request(http.MethodGet, selectionPath, nil, true))
	if len(result.Choices) != 0 || len(result.Selected) != 2 || result.Selected[0].ID != own.ID || result.Selected[1].ID != components.RelatedPagePrefix+public.ID {
		t.Fatalf("selected labels exposed private content or missed visible descendants: %+v", result)
	}
	for _, test := range []struct {
		id     string
		status int
	}{{private.ID, http.StatusUnprocessableEntity}, {own.ID, http.StatusSeeOther}} {
		fields := url.Values{"title": {"Related private review"}, "related": {writing.JSON(components.Related{Posts: []string{test.id}})}, "componentOrder": {`["related-posts"]`}}
		requireStatus(t, h.request("POST", "/post", fields, false), test.status)
	}
	for _, query := range []string{"ids=bad", "exclude=bad", "q=" + strings.Repeat("x", 241)} {
		requireStatus(t, h.request("GET", "/post/related?"+query, nil, false), http.StatusBadRequest)
	}
	h.cookies = adminCookies
	response = h.request(http.MethodGet, query, nil, true)
	result = readPostPickerChoices(t, response)
	if len(result.Selected) != 1 ||
		result.Selected[0].State != "Hidden" || result.Selected[0].Kind != "Page" || len(result.Choices) != 2 || result.Choices[0].State != "Draft" {
		t.Fatalf("admin must see draft and hidden statuses: %+v", result)
	}
	result = readPostPickerChoices(t, h.request(http.MethodGet, selectionPath, nil, true))
	states := make(map[string]string)
	for _, choice := range result.Selected {
		states[choice.ID] = choice.State
	}
	if len(states) != len(selected) || states[private.ID] != "Draft" || states[components.RelatedPagePrefix+parent.ID] != "Draft" || states[components.RelatedPagePrefix+grandchild.ID] != "Hidden" || states[components.RelatedPagePrefix+public.ID] != "" {
		t.Fatalf("selected labels returned incorrect visibility: %+v", result)
	}
	requireStatus(t, h.request(http.MethodPost, "/post", fields, false), http.StatusSeeOther)
	h.cookies = nil
	if w := h.request("GET", "/post/related", nil, false); w.Code == http.StatusOK || strings.Contains(w.Body.String(), own.Title) {
		t.Fatal("anonymous picker access exposed posts")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.blog.posts.PublicPostLinks(ctx, []string{own.ID}); !errors.Is(err, context.Canceled) {
		t.Fatal("lookup ignored cancellation", err)
	}
}

func TestRelatedSchedulingAndFailures(t *testing.T) {
	h := registeredHarness(t)
	start := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	advance := publicationClock(h, start)
	target, err := h.blog.persistPost(t.Context(), Post{Title: "Later target", Markdown: "Body", Published: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	source := relatedSource(t, components.Related{Title: "Scheduled links", Posts: []string{target.ID}})
	if _, err := h.blog.posts.Save(t.Context(), Post{Title: "Source", Slug: "source", Markdown: source}, nil); err != nil {
		t.Fatal(err)
	}
	h.blog.invalidatePosts()
	for _, visible := range []bool{false, true} {
		if visible {
			advance(start.Add(time.Hour))
		}
		for _, path := range []string{"/post/s/source", "/rss"} {
			w := h.request("GET", path, nil, false)
			requireStatus(t, w, http.StatusOK)
			if strings.Contains(w.Body.String(), "Scheduled links") != visible {
				t.Fatalf("scheduled related links have incorrect visibility in %s", path)
			}
		}
	}
	original := h.blog.posts
	h.blog.posts = failedRelatedPosts{original}
	defer func() { h.blog.posts = original }()
	if _, err := h.blog.renderWriting(t.Context(), source, ""); err == nil {
		t.Fatal("renderer concealed a storage failure")
	}
	h.login(t)
	w := h.request("GET", "/post/related?q=target", nil, false)
	requireStatus(t, w, http.StatusInternalServerError)
}

type failedRelatedPosts struct{ repository }

func (failedRelatedPosts) PublicPostLinks(context.Context, []string) ([]Post, error) {
	return nil, errors.New("post lookup unavailable")
}
func (failedRelatedPosts) ListMetadata(context.Context) ([]Post, error) {
	return nil, errors.New("post choices unavailable")
}

func TestRelatedChoicesRequireSearch(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	const title = `Searchable <em>"title"</em>`
	post, err := h.blog.persistPost(t.Context(), Post{Title: title, Markdown: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		query           string
		posts, selected int
	}{
		{"", 0, 0},
		{"?q=%20%20", 0, 0},
		{"?ids=" + post.ID, 0, 1},
		{"?q=Searchable", 1, 0},
	} {
		w := h.request("GET", "/post/related"+test.query, nil, true)
		choices := readPostPickerChoices(t, w)
		if len(choices.Choices) != test.posts || len(choices.Selected) != test.selected {
			t.Fatalf("unexpected choices for %q: %+v", test.query, choices)
		}
		if strings.Contains(w.Body.String(), "<em>") || test.posts > 0 && choices.Choices[0].Title != title ||
			test.selected > 0 && choices.Selected[0].Title != title {
			t.Fatalf("picker must preserve the title as text: %s", w.Body.String())
		}
	}
}

func TestRelatedChoicesPrioritizeExactTitle(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	for i := range 31 {
		if _, err := h.blog.persistPost(t.Context(), Post{Title: "A guide " + strconv.Itoa(i), Markdown: "Body"}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Title: "Guide", Slug: "guide-page", Published: true})
	if err != nil {
		t.Fatal(err)
	}
	w := h.request(http.MethodGet, "/post/related?q=GUIDE", nil, true)
	result := readPostPickerChoices(t, w)
	if len(result.Choices) != 30 || result.Choices[0].ID != components.RelatedPagePrefix+page.ID {
		t.Fatalf("the exact page title must lead the capped matches: %+v", result)
	}
}

func TestPostPickersRankBeforeLimiting(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	selected := seriesPost(t, h, "Already chosen")
	first := seriesPost(t, h, "Café")
	second := seriesPost(t, h, "Café")
	for i := range 30 {
		seriesPost(t, h, "Café notes "+strconv.Itoa(i))
	}
	for _, path := range []string{"/post/related?", "/post/series?choices=1&"} {
		w := h.request("GET", path+"q=CAFE%CC%81&ids="+selected.ID, nil, true)
		result := readPostPickerChoices(t, w)
		if !result.More || len(result.Choices) != 30 || len(result.Selected) != 1 || result.Selected[0].ID != selected.ID {
			t.Fatalf("%s: expected capped results and an independent selection", path)
		}
		if result.Choices[2].Slug != "" {
			t.Errorf("%s: unique titles should omit the slug", path)
		}
		for i, want := range []Post{second, first} {
			got := result.Choices[i]
			if got.ID != want.ID || got.Title != want.Title || got.Slug != want.Slug {
				t.Errorf("%s: choice %d = %+v, want exact match %s", path, i, got, want.Slug)
			}
		}
	}
}

func TestPostPickersExplainSlugMatches(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	for _, post := range []Post{
		{Title: "Handbook", Slug: "guide", Markdown: "Body"},
		{Title: "Guide", Slug: "guide-2027", Markdown: "Body"},
	} {
		if _, err := h.blog.persistPost(t.Context(), post); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/post/related?q=guide", "/post/series?choices=1&q=guide"} {
		got := readPostPickerChoices(t, h.request("GET", path, nil, true)).Choices
		if len(got) != 2 || got[0].Title != "Handbook" || got[0].Slug != "guide" || got[1].Title != "Guide" || got[1].Slug != "" {
			t.Errorf("%s: want Handbook (guide) followed by Guide, got %+v", path, got)
		}
	}
}

func TestPostPickersFindDuplicateTitlesBySlug(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	oldest := seriesPost(t, h, "Weekly recap")
	for range pickerLimit {
		seriesPost(t, h, "Weekly recap")
	}
	for _, path := range []string{"/post/related?q=", "/post/series?choices=1&q="} {
		byTitle := readPostPickerChoices(t, h.request("GET", path+"Weekly+recap", nil, true))
		if !byTitle.More || slices.ContainsFunc(byTitle.Choices, func(c relatedChoice) bool { return c.ID == oldest.ID }) {
			t.Fatalf("%s: expected oldest post outside the title results", path)
		}
		bySlug := readPostPickerChoices(t, h.request("GET", path+strings.ToUpper(oldest.Slug), nil, true))
		if bySlug.More || len(bySlug.Choices) != 1 || bySlug.Choices[0].ID != oldest.ID {
			t.Errorf("%s: exact slug did not identify the oldest post: %+v", path, bySlug)
		}
	}
}

func TestRelatedSelectionResolvesOnlySelectedKinds(t *testing.T) {
	h := registeredHarness(t)
	h.login(t)
	post, err := h.blog.persistPost(t.Context(), Post{Title: "Related target", Markdown: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := savePageFixture(h.blog.pageStore, t.Context(), Page{Title: "Page target", Slug: "page-target", Published: true})
	if err != nil {
		t.Fatal(err)
	}
	check := func(id string) {
		t.Helper()
		w := h.request(http.MethodGet, "/post/related?"+url.Values{"ids": {id}}.Encode(), nil, true)
		result := readPostPickerChoices(t, w)
		if len(result.Selected) != 1 || result.Selected[0].ID != id {
			t.Fatalf("selection must resolve independently: %+v", result)
		}
	}
	pageStore := h.blog.pageStore
	h.blog.posts = failedRelatedPosts{h.blog.posts}
	h.blog.pageStore = unavailablePages{}
	check(post.ID)
	h.blog.pageStore = unavailablePageNavigation{pageStore}
	check(components.RelatedPagePrefix + page.ID)
}
