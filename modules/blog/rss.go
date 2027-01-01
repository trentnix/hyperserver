package blog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/pkg/util"
)

// feed is the RSS 2.0 document envelope.
type feed struct {
	XMLName xml.Name    `xml:"rss"`
	Version string      `xml:"version,attr"`
	Channel feedChannel `xml:"channel"`
}

// feedChannel describes the blog and its published entries.
type feedChannel struct {
	Title       string     `xml:"title"`
	Link        string     `xml:"link"`
	Description string     `xml:"description"`
	Items       []feedItem `xml:"item"`
}

// feedItem carries a stable ID link and rendered post content for feed readers.
type feedItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	Published   string `xml:"pubDate"`
	Content     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
}

// rss serves cached XML with standard conditional and HEAD response handling.
// Public URLs come from configuration, never Host or forwarded headers.
func (m *module) rss(w http.ResponseWriter, r *http.Request) {
	origin, err := util.BuildPublicURL(r, m.app.Config.HTTP, "/", nil)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		m.storageError(w, r, err)
		return
	}
	document, err := m.feed.loadUntil(r.Context(), origin.String(), func() ([]byte, time.Time, error) {
		next, err := m.posts.NextPublication(r.Context())
		if err != nil {
			return nil, time.Time{}, err
		}
		data, err := m.buildFeed(r.Context(), origin)
		return data, next, err
	})
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		m.storageError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", document.etag)
	http.ServeContent(w, r, "feed.xml", time.Time{}, bytes.NewReader(document.data))
}

// buildFeed applies the configured public post limit. No account data enters the cache.
func (m *module) buildFeed(ctx context.Context, origin *url.URL) ([]byte, error) {
	posts, err := m.posts.ListPublished(ctx, m.settings.RSSPostLimit)
	if err != nil {
		return nil, err
	}
	profile := m.profile.Current()
	channel := feedChannel{Title: profile.Name, Link: origin.String(), Description: profile.Bio}
	catalog := components.Default().ForFeed()
	for _, p := range posts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		link := *origin
		link.Path = "/post/s/" + p.Slug
		guid := *origin
		guid.Path = "/post/id/" + p.ID
		body, err := m.renderWritingWithCatalog(ctx, p.Markdown, p.ID, catalog)
		if err != nil {
			return nil, err
		}
		navigation, err := m.seriesNavigation(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		if navigation != nil {
			request := (&http.Request{Method: http.MethodGet, URL: &link, Header: make(http.Header)}).WithContext(ctx)
			series, err := m.views["seriesNavigation"].RenderFragment(request, navigation)
			if err != nil {
				return nil, err
			}
			body += series
		}
		body, err = components.PrepareFeedHTML(body, &link)
		if err != nil {
			return nil, err
		}
		channel.Items = append(channel.Items, feedItem{p.Title, link.String(), guid.String(), p.Summary, p.Published.Format(time.RFC1123Z), string(body)})
	}
	data, err := xml.Marshal(feed{Version: "2.0", Channel: channel})
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), data...), nil
}

// feedDocument is immutable after publication.
type feedDocument struct {
	data []byte
	etag string
}

// feedCache retains one complete feed, keyed by the origin of its public URLs.
type feedCache struct {
	cachedValue[string, *feedDocument]
}

// load adds the feed's ETag before publishing its XML through the shared cache.
func (c *feedCache) load(ctx context.Context, origin string, build func() ([]byte, error)) (*feedDocument, error) {
	return c.loadUntil(ctx, origin, func() ([]byte, time.Time, error) {
		data, err := build()
		return data, time.Time{}, err
	})
}

// loadUntil expires a feed when its next scheduled post becomes public.
func (c *feedCache) loadUntil(ctx context.Context, origin string, build func() ([]byte, time.Time, error)) (*feedDocument, error) {
	return c.cachedValue.loadUntil(ctx, origin, func() (*feedDocument, time.Time, error) {
		data, expires, err := build()
		if err != nil {
			return nil, time.Time{}, err
		}
		return &feedDocument{data: data, etag: fmt.Sprintf(`"%x"`, sha256.Sum256(data))}, expires, nil
	})
}
