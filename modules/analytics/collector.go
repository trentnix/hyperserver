package analytics

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/trentnix/hyperserver/pkg/requestinfo"
)

const (
	queueSize     = 1024
	batchSize     = 256
	flushInterval = 5 * time.Second
)

var publicPath = regexp.MustCompile(`^/(?:[A-Za-z0-9._~-]+/)*[A-Za-z0-9._~-]*$`)

// A view carries only the values used for aggregate counts, never the request.
type view struct{ day, page, country, referrer string }

type collector struct {
	*store
	classify classifier
	queue    chan view
	dropped  atomic.Uint64
	cancel   context.CancelFunc
	stop     chan context.Context
	done     chan struct{}
	closeErr error
}

func startCollector(s *store, classify classifier, log *slog.Logger) *collector {
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &collector{
		store: s, classify: classify, queue: make(chan view, queueSize),
		cancel: cancel, stop: make(chan context.Context, 1), done: make(chan struct{}),
	}
	go c.run(ctx, log)
	return c
}

func (c *collector) record(r *http.Request, path string, now time.Time) {
	if r.Method != http.MethodGet || len(path) > 256 || !publicPath.MatchString(path) {
		return
	}
	ip, _ := requestinfo.ClientIP(r)
	if c.classify.bot(ip, r.UserAgent()) {
		return
	}
	item := view{day(now), strings.Clone(path), c.classify.country(ip), referringDomain(r)}
	select {
	case c.queue <- item:
	default:
		c.dropped.Add(1)
	}
}

func (c *collector) run(ctx context.Context, log *slog.Logger) {
	defer close(c.done)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	batch := make(map[bucket]int)
	var size int
	add := func(v view) {
		batch[bucket{v.day, "total", ""}]++
		batch[bucket{v.day, "page", v.page}]++
		batch[bucket{v.day, "country", v.country}]++
		if v.referrer != "" {
			batch[bucket{v.day, "referrer", v.referrer}]++
		}
		size++
	}
	flush := func(ctx context.Context) error {
		var err error
		now := time.Now()
		if size > 0 || c.store.pruned != retentionCutoff(now) {
			err = c.store.write(ctx, batch, now)
			if err != nil && size > 0 {
				c.dropped.Add(uint64(size))
			}
			clear(batch)
			size = 0
		}
		if dropped := c.dropped.Swap(0); dropped > 0 {
			log.Warn("Analytics page views dropped", "count", dropped, "error", err)
		} else if err != nil {
			log.Warn("Unable to prune analytics", "error", err)
		}
		return err
	}
	for {
		select {
		case shutdown := <-c.stop:
			// HTTP requests and other consumers have stopped before shutdown.
			for len(c.queue) > 0 {
				add(<-c.queue)
			}
			c.closeErr = errors.Join(flush(shutdown), c.store.db.Close(), c.classify.close())
			return
		case v := <-c.queue:
			add(v)
			if size < batchSize {
				continue
			}
		case <-ticker.C:
		}
		writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = flush(writeCtx)
		cancel()
	}
}

func (c *collector) close(ctx context.Context) error {
	// Let an in-flight batch finish normally, but interrupt its independent
	// write timeout if the shutdown deadline arrives first.
	stop := context.AfterFunc(ctx, c.cancel)
	c.stop <- ctx
	<-c.done
	stop()
	c.cancel()
	return errors.Join(ctx.Err(), c.closeErr)
}
