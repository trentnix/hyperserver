package blog

import (
	"container/list"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/trentnix/hyperserver/pkg/components/content"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/components/messages"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"github.com/trentnix/hyperserver/pkg/util"
)

const (
	publicResponseTTL        = 30 * time.Second
	publicResponseLimit      = 128
	publicResponseBodyLimit  = 512 * 1024
	publicResponseCacheLimit = 16 * 1024 * 1024
	publicResponseKeyLimit   = 1024
	publicResponseType       = "text/html; charset=utf-8"
)

type publicResponseKey struct {
	url           string
	fragment, tls bool
}

type readingNotifications struct {
	items []messages.Notification
	ack   func(http.ResponseWriter) error
	err   error
}

func (n readingNotifications) load(*http.Request) ([]messages.Notification, func(http.ResponseWriter) error, error) {
	return n.items, n.ack, n.err
}

func (n readingNotifications) empty() bool { return len(n.items) == 0 && n.ack == nil && n.err == nil }

type publicResponse struct {
	key     publicResponseKey
	body    []byte
	page    string
	expires time.Time
}

// publicResponseCache owns complete HTML bodies for one blog. Entries are immutable.
type publicResponseCache struct {
	mu         sync.Mutex
	entries    map[publicResponseKey]*list.Element
	lru        list.List
	bytes      int
	generation uint64
}

func (c *publicResponseCache) lookup(key publicResponseKey, now time.Time) (publicResponse, uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if item := c.entries[key]; item != nil {
		entry := item.Value.(publicResponse)
		if now.Before(entry.expires) {
			c.lru.MoveToFront(item)
			return entry, c.generation
		}
		c.remove(item)
	}
	return publicResponse{}, c.generation
}

func (c *publicResponseCache) store(generation uint64, entry publicResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.generation || cap(entry.body) > publicResponseCacheLimit {
		return
	}
	if c.entries == nil {
		c.entries = make(map[publicResponseKey]*list.Element)
	}
	if old := c.entries[entry.key]; old != nil {
		if !old.Value.(publicResponse).expires.Before(entry.expires) {
			return
		}
		c.remove(old)
	}
	for len(c.entries) >= publicResponseLimit || c.bytes+cap(entry.body) > publicResponseCacheLimit {
		c.remove(c.lru.Back())
	}
	entry.key.url = strings.Clone(entry.key.url)
	c.entries[entry.key] = c.lru.PushFront(entry)
	c.bytes += cap(entry.body)
}

func (c *publicResponseCache) remove(item *list.Element) {
	entry := item.Value.(publicResponse)
	delete(c.entries, entry.key)
	c.lru.Remove(item)
	c.bytes -= cap(entry.body)
}

func (c *publicResponseCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	clear(c.entries)
	c.lru.Init()
	c.bytes = 0
}

// publicReading keeps setup and the application's normal request middleware ahead
// of the cache. A miss streams the ordinary response and retains only eligible HTML.
func (m *module) publicReading(next http.HandlerFunc) http.HandlerFunc {
	return m.requireSetup(func(w http.ResponseWriter, r *http.Request) {
		if !m.settings.CachePublicResponses || !m.access.setup.complete.Load() {
			next(w, r)
			return
		}
		key, ok := publicReadingKey(r)
		if !ok || !cacheableReadingHeaders(w.Header()) {
			next(w, r)
			return
		}
		now := m.currentTime()
		entry, generation := m.publicResponses.lookup(key, now)
		if entry.body != nil {
			// A custom loader can supply notifications without a cookie. Preserve
			// its ordinary render and acknowledgment path, including on errors.
			if load := m.app.ContentManager.LoadNotifications; load != nil {
				items, ack, err := load(r)
				n := readingNotifications{items: items, ack: ack, err: err}
				if n.empty() {
					// A loader may block across a publication boundary or edit.
					entry, _ = m.publicResponses.lookup(key, m.currentTime())
				}
				if !n.empty() || entry.body == nil {
					fresh := publicResponseWriter{ResponseWriter: w, skip: true, loaded: &n}
					next(&fresh, r)
					return
				}
			}
			setPublicReadingHeaders(w.Header())
			w.WriteHeader(http.StatusOK)
			if n, err := w.Write(entry.body); err != nil {
				logger.LogRequestError(r, err)
			} else if n == len(entry.body) {
				m.recordReading(r, entry.page)
			}
			return
		}

		// Read the boundary before rendering so a response built across a scheduled
		// publication cannot be retained. A failed lookup leaves the page uncached.
		expires := now.Add(publicResponseTTL)
		nextPublication, err := m.posts.NextPublication(r.Context())
		if err != nil {
			next(w, r)
			return
		}
		if !nextPublication.IsZero() && nextPublication.Before(expires) {
			expires = nextPublication
		}
		expected := w.Header().Clone()
		if expected == nil {
			expected = make(http.Header)
		}
		setPublicReadingHeaders(expected)
		capture := publicResponseWriter{ResponseWriter: w, expected: expected}
		next(&capture, r)
		if len(capture.body) != 0 && r.Context().Err() == nil && m.currentTime().Before(expires) && sameReadingHeaders(expected, w.Header()) {
			m.publicResponses.store(generation, publicResponse{key: key, body: capture.body, page: capture.page, expires: expires})
		}
	})
}

func publicReadingKey(r *http.Request) (publicResponseKey, bool) {
	if r.Method != http.MethodGet || user.GetUserFromContext(r.Context()) != nil || r.URL.ForceQuery {
		return publicResponseKey{}, false
	}
	for _, field := range []string{"Cookie", "Authorization", "Cache-Control", "Pragma", "Range", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "If-Range"} {
		if len(r.Header.Values(field)) != 0 {
			return publicResponseKey{}, false
		}
	}
	hx := htmx.GetRequest(r)
	if hx.HistoryRestore || hx.FullPage || hx.Enabled && hx.Target != "article-content" {
		return publicResponseKey{}, false
	}
	path := r.URL.EscapedPath()
	if len(path)+len(r.URL.RawQuery) >= publicResponseKeyLimit {
		return publicResponseKey{}, false
	}
	if query := r.URL.RawQuery; query != "" {
		page, ok := strings.CutPrefix(query, "page=")
		n, err := strconv.Atoi(page)
		if r.URL.Path != "/posts" || !ok || err != nil || n < 2 || page != strconv.Itoa(n) {
			return publicResponseKey{}, false
		}
		path += "?" + query
	}
	return publicResponseKey{url: path, fragment: hx.Enabled, tls: r.TLS != nil}, true
}

// renderPublicReading marks degraded layouts and responses with request-local
// notifications ineligible without changing their usual rendering behavior.
func (m *module) renderPublicReading(w http.ResponseWriter, r *http.Request, page *content.Content, path string) {
	capture, caching := w.(*publicResponseWriter)
	if caching {
		if data, ok := page.LayoutData.(navigation); !ok || data.incomplete {
			capture.skip = true
		}
		if len(page.Notifications) != 0 || len(page.Messages) != 0 || len(page.SystemMessages) != 0 {
			capture.skip = true
		}
		if page.ContentManager != nil && page.ContentManager.LoadNotifications != nil && (capture.loaded != nil || !capture.skip) {
			cm := *page.ContentManager
			if capture.loaded != nil {
				cm.LoadNotifications = capture.loaded.load
			} else {
				load := cm.LoadNotifications
				cm.LoadNotifications = func(r *http.Request) ([]messages.Notification, func(http.ResponseWriter) error, error) {
					items, ack, err := load(r)
					capture.skip = capture.skip || len(items) != 0 || ack != nil || err != nil
					return items, ack, err
				}
			}
			page.ContentManager = &cm
		}
	}
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display this page.", err)
		return
	}
	if caching {
		capture.page = path
	}
	m.recordReading(r, path)
}

// publicResponseWriter retains only successful HTML. Writes reach the real client
// immediately. Errors and oversized responses take the normal uncached path.
type publicResponseWriter struct {
	http.ResponseWriter
	expected      http.Header
	page          string
	loaded        *readingNotifications
	started, skip bool
	body          []byte
}

func (w *publicResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *publicResponseWriter) WriteHeader(status int) {
	if !w.started {
		w.started = true
		w.skip = w.skip || status != http.StatusOK || !sameReadingHeaders(w.expected, w.Header())
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *publicResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if w.started && !w.skip {
		if err != nil || n != len(p) || len(p) > publicResponseBodyLimit-len(w.body) {
			w.skip, w.body = true, nil
		} else {
			w.body = append(w.body, p...)
		}
	}
	return n, err
}

func setPublicReadingHeaders(header http.Header) {
	header.Set("Content-Type", publicResponseType)
	header.Set("Cache-Control", "no-store")
	util.AddVary(header, htmx.HeaderRequest, htmx.HeaderHistoryRestoreRequest, htmx.HeaderRequestType)
}

// Cache hits can replay the three reading headers. Any other change made by a
// handler makes the response ineligible. Middleware runs on every request.
func sameReadingHeaders(expected, actual http.Header) bool {
	return maps.EqualFunc(expected, actual, slices.Equal)
}

func cacheableReadingHeaders(header http.Header) bool {
	for name, fields := range header {
		name = http.CanonicalHeaderKey(name)
		switch name {
		case "Content-Type", "Cache-Control":
			want := publicResponseType
			if name == "Cache-Control" {
				want = "no-store"
			}
			if len(fields) != 1 || fields[0] != want {
				return false
			}
		case "Set-Cookie", "Location", "Content-Encoding", "Content-Length", "Trailer":
			return false
		case "Vary":
			for _, field := range fields {
				for value := range strings.SplitSeq(field, ",") {
					switch http.CanonicalHeaderKey(strings.TrimSpace(value)) {
					case "Hx-Request", "Hx-History-Restore-Request", "Hx-Request-Type":
					default:
						return false
					}
				}
			}
		default:
			if strings.HasPrefix(name, "Hx-") {
				return false
			}
		}
	}
	return true
}
