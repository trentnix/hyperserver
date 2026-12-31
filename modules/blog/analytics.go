package blog

import (
	"context"
	"net/http"
	"strings"

	"github.com/trentnix/hyperserver/modules/analytics"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

const analyticsURL = "/analytics"

type readerAnalytics interface {
	Enabled() bool
	RecordPageView(r *http.Request, path string)
	Report(context.Context) (analytics.Report, error)
}

type analyticsPage struct{ analytics.Report }

type analyticsSection struct {
	Title, Label string
	Counts       []analytics.Count
	Footer       analytics.Count
}

func (p analyticsPage) Sections() []analyticsSection {
	return []analyticsSection{
		{Title: "Top pages", Label: "Page", Counts: p.Pages},
		{Title: "Referring domains", Label: "Domain", Counts: p.Referrers,
			Footer: analytics.Count{Name: "Beyond daily domain limit", Views: p.OtherDomainViews}},
		{Title: "Countries", Label: "Country code", Counts: p.Countries,
			Footer: analytics.Count{Name: "Unknown", Views: p.UnknownCountryViews}},
		{Title: "Views by day", Label: "Date", Counts: p.Days},
	}
}

func (m *module) analyticsReport(w http.ResponseWriter, r *http.Request) {
	report, err := m.analytics.Report(r.Context())
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to load analytics.", err, http.StatusServiceUnavailable)
		return
	}
	page := m.views["analytics"].Content(r, analyticsPage{report})
	page.Title = "Analytics"
	if err := page.Render(w, r); err != nil {
		page.HandleRenderError(w, r, "Unable to display analytics.", err)
	}
}

func (m *module) recordReading(r *http.Request, path string) {
	if m.analytics == nil || path == "" || r.Method != http.MethodGet || r.Context().Err() != nil || user.GetUserFromContext(r.Context()) != nil {
		return
	}
	if strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") || r.Header.Get("Purpose") == "prefetch" {
		return
	}
	hx := htmx.GetRequest(r)
	if hx.HistoryRestore || hx.Enabled && hx.Target != "article-content" && !(hx.FullPage && hx.Boosted) {
		return
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); !hx.Enabled && dest != "" && dest != "document" {
		return
	}
	m.analytics.RecordPageView(r, path)
}
