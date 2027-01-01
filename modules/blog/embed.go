package blog

import (
	"net/http"
	"net/url"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/services/logger"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

func embedTarget(values url.Values) (components.Embed, *url.URL, error) {
	if len(values) != 2 || len(values["url"]) != 1 || len(values["title"]) != 1 {
		return components.Embed{}, nil, writing.Error("Enter an HTTPS embed URL and title to preview it.")
	}
	e := components.Embed{URL: values.Get("url"), Title: values.Get("title")}
	u, err := e.Validate()
	return e, u, err
}

type embedPreviewData struct {
	components.Embed
	FrameURL, Error, Field, SignInURL string
}

// previewEmbed renders editor feedback without loading or saving the embed.
func (m *module) previewEmbed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	account := user.GetUserFromContext(r.Context())
	if account == nil {
		m.renderEmbedPreview(w, r, http.StatusUnauthorized, embedPreviewData{SignInURL: loginURL})
		return
	}
	permission, err := m.access.Role(r.Context(), account)
	if err != nil {
		logger.LogRequestError(r, err)
		http.Error(w, "Unable to check your site access. Try again.", http.StatusServiceUnavailable)
		return
	}
	if !permission.valid() {
		m.renderEmbedPreview(w, r, http.StatusForbidden, embedPreviewData{Error: "Your account cannot preview embeds."})
		return
	}
	if err := form.Parse(r); err != nil {
		http.Error(w, err.Message, err.StatusCode)
		return
	}
	e, u, err := embedTarget(r.PostForm)
	data := embedPreviewData{Embed: e}
	status := http.StatusOK
	if err != nil {
		status, data.Error = http.StatusUnprocessableEntity, err.Error()
		if fields := writing.Fields(err); len(fields) == 2 {
			data.Field = fields[1]
		}
	} else if _, allowed := m.embedOrigins[u.Host]; allowed {
		data.FrameURL = e.FrameURL()
	}
	m.renderEmbedPreview(w, r, status, data)
}

func (m *module) renderEmbedPreview(w http.ResponseWriter, r *http.Request, status int, data embedPreviewData) {
	body, err := m.views["embedPreview"].RenderFragment(r, data)
	if err != nil {
		logger.LogRequestError(r, err)
		http.Error(w, "Unable to check the embed. Try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte(body))
}

// The frame document gives an approved provider its own CSP. The blog's
// document policy only needs to allow the same-origin frame.
func (m *module) embedFrame(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	query, err := url.ParseQuery(r.URL.RawQuery)
	var e components.Embed
	var u *url.URL
	if err == nil {
		e, u, err = embedTarget(query)
	} else {
		err = writing.Error("Enter an HTTPS embed URL and title to preview it.")
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, allowed := m.embedOrigins[u.Host]; !allowed {
		http.Error(w, "This site has not been enabled for embeds. Add its origin to the blog settings to display it in a frame.", http.StatusForbidden)
		return
	}
	body, err := m.views["embedFrame"].RenderFragment(r, e)
	if err != nil {
		logger.LogRequestError(r, err)
		http.Error(w, "Unable to display the embed.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; frame-src https://"+u.Host+"; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	w.Write([]byte(body))
}
