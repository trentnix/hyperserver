// Package analytics collects daily page-view counts for applications that opt in.
package analytics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/server"
	"github.com/trentnix/hyperserver/pkg/services/logger"
)

// Capability provides collection and reports. Applications choose which views to
// count and how to authorize and present reports. The module has no HTTP routes.
const Capability = "analytics.page-views"

type settings struct {
	Enabled       bool     `yaml:"enabled"`
	Database      string   `yaml:"database"`
	GeoIP         string   `yaml:"geoIP"`
	CrawlerRanges []string `yaml:"crawlerRanges"`
}

type module struct {
	settings settings
	*collector
}

func init() { handlers.Register(Module()) }

// Module returns the descriptor for the optional page-view collector.
func Module() handlers.Descriptor {
	return handlers.Descriptor{Name: "analytics", Provides: []string{Capability}, New: func() handlers.Handler {
		return &module{settings: settings{Database: "analytics.db"}}
	}}
}

func (m *module) Configuration() any { return &m.settings }

func (m *module) Capabilities() map[string]any { return map[string]any{Capability: m} }

func (m *module) Routes(*routing.Routes) error { return nil }

func (m *module) Init(ctx context.Context, app *server.ApplicationServer) error {
	if !m.settings.Enabled {
		return nil
	}
	if m.settings.Database == "" {
		return errors.New("analytics.database must name a SQLite file")
	}
	classify, err := openClassifier(app.Config.FilePath(m.settings.GeoIP), m.settings.CrawlerRanges)
	if err != nil {
		return err
	}
	store, err := openStore(ctx, app.Config.FilePath(m.settings.Database), time.Now())
	if err != nil {
		return errors.Join(fmt.Errorf("open analytics storage: %w", err), classify.close())
	}
	m.collector = startCollector(store, classify, logger.Get(ctx))
	return nil
}

func (m *module) Enabled() bool { return m.collector != nil }

// RecordPageView counts a successfully served public page. Pass a canonical
// application path, not a raw request URL, query, or fragment.
func (m *module) RecordPageView(r *http.Request, path string) {
	if m.Enabled() {
		m.collector.record(r, path, time.Now())
	}
}

func (m *module) Report(ctx context.Context) (Report, error) {
	if !m.Enabled() {
		return Report{}, errors.New("analytics is disabled")
	}
	return m.collector.report(ctx, time.Now())
}

func (m *module) Shutdown(ctx context.Context) error {
	if !m.Enabled() {
		return nil
	}
	return m.collector.close(ctx)
}
