package blog

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/services/logger"
)

var socialCallbackID = regexp.MustCompile(`^[a-f0-9]{32}$`)

// Keep arbitrary Mastodon frame origins out of the blog's document policy. This
// small same-origin document can frame only the selected public instance.
func (m *module) mastodonEmbed(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	u, err := writing.LinkURL(query.Get("url"))
	if err != nil || len(query["url"]) != 1 || len(query["id"]) != 1 || !socialCallbackID.MatchString(query.Get("id")) {
		http.Error(w, "Invalid Mastodon embed", http.StatusBadRequest)
		return
	}
	canonical, err := components.MastodonPostURL(u)
	if err != nil {
		http.Error(w, "Invalid Mastodon embed", http.StatusBadRequest)
		return
	}
	origin := (&url.URL{Scheme: "https", Host: strings.ToLower(u.Hostname())}).String()
	body, err := m.views["mastodonEmbed"].RenderFragment(r, struct{ URL, Origin, ID string }{canonical + "/embed", origin, query.Get("id")})
	if err != nil {
		logger.LogRequestError(r, err)
		http.Error(w, "Unable to display the Mastodon post", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; style-src-attr 'unsafe-inline'; frame-src "+origin+"; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(body))
}

// previewSocialPost renders unsaved input with the published component renderer.
// Providers load in the browser. This endpoint does not fetch or save anything.
func (m *module) previewSocialPost(w http.ResponseWriter, r *http.Request) {
	if err := form.ParseWithOptions(r, form.ParseOptions{MaxFieldBytes: 8 * 1024}); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	source, err := components.Join("", components.Input{"socialPost": r.PostForm.Get("socialPost"), "componentOrder": `["social-post"]`})
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	rendered, err := components.Render(source)
	if err != nil {
		http.Error(w, "Unable to preview the social media post.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := w.Write([]byte(rendered)); err != nil {
		logger.LogRequestError(r, err)
	}
}
