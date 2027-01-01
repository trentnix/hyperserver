package blog

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/linkpreview"
	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
)

func (m *module) fetchLink(w http.ResponseWriter, r *http.Request) {
	m.fetchPreview(w, r, false)
}

func (m *module) fetchVideoDetails(w http.ResponseWriter, r *http.Request) {
	m.fetchPreview(w, r, true)
}

type metadataPreviewData struct {
	Feedback                             editorFeedback
	Details                              components.Link
	Message, VerifyURL, KeptImageMessage string
	KeepImage, Video                     bool
}

func (m *module) fetchPreview(w http.ResponseWriter, r *http.Request, video bool) {
	w.Header().Add("Vary", htmx.HeaderRequest)
	fragment := htmx.IsHtmxRequest(r)
	feedback := func(status int, code, message string) {
		if !fragment {
			writeMediaError(w, r, status, code, message)
			return
		}
		data := metadataPreviewData{Feedback: editorFeedback{Error: message}, Video: video}
		switch code {
		case "authentication_required":
			data.Feedback.SignInURL = loginURL
		case "verification_required":
			data.VerifyURL = "/auth/request/verify"
		case "access_denied":
			if video {
				data.Feedback.Error = "This account cannot fetch video details."
			} else {
				data.Feedback.Error = "This account cannot fetch link previews."
			}
		}
		m.writeEditorPartial(w, r, "metadataPreview", status, data)
	}
	fail := func(status int, message string) { feedback(status, "", message) }
	account, permission, ok := m.mediaActorWithFeedback(w, r, feedback)
	if !ok {
		return
	}
	if !m.linkBudget.Allow(account.ID, time.Now()) {
		w.Header().Set("Retry-After", "60")
		fail(http.StatusTooManyRequests, "Preview limit reached. Try again in a minute, or enter the details yourself.")
		return
	}
	if err := r.ParseForm(); err != nil {
		fail(http.StatusBadRequest, "Unable to read the URL.")
		return
	}
	rawURL := strings.TrimSpace(r.PostForm.Get("url"))
	destination, err := writing.LinkURL(rawURL)
	var source components.VideoSource
	if err == nil && video {
		source, err = components.ParseVideoURL(destination.String())
		if err == nil {
			destination, _ = url.Parse(source.ViewingURL())
		}
	}
	if err != nil {
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	}
	select {
	case m.linkProcessing <- struct{}{}:
		defer func() { <-m.linkProcessing }()
	default:
		w.Header().Set("Retry-After", "1")
		fail(http.StatusTooManyRequests, "Other previews are loading. Try again shortly.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), linkpreview.Timeout)
	defer cancel()
	data, final, err := linkpreview.FetchHead(ctx, m.linkClient, destination.String())
	if err != nil {
		message := "Couldn't fetch this page. You can enter the details yourself."
		var textError writing.Error
		if errors.As(err, &textError) {
			message = textError.Error()
		}
		fail(http.StatusUnprocessableEntity, message)
		return
	}
	meta, imageURL := linkpreview.ParseMetadata(data, destination)
	link := components.Link{URL: meta.URL, Title: meta.Title, Description: meta.Description, SiteName: meta.SiteName}
	warning := ""
	if video {
		resolved, err := components.ParseVideoURL(final.String())
		if err != nil || resolved.Provider != source.Provider || resolved.ID != source.ID || resolved.Hash != source.Hash || link.Title == destination.Hostname() && link.Description == "" {
			fail(http.StatusUnprocessableEntity, "No video details were available. You can enter them yourself.")
			return
		}
		if link.Title == destination.Hostname() {
			link.Title = ""
		}
		if link.Description == "" {
			warning = "Title fetched. No description was available."
		}
		details := components.Video{URL: rawURL, Title: link.Title, Caption: link.Description}
		if fragment {
			message := warning
			if message == "" {
				message = "Video details fetched."
			}
			m.writeEditorPartial(w, r, "metadataPreview", http.StatusOK, metadataPreviewData{Details: link, Message: message, Video: true})
			return
		}
		writeJSON(w, r, http.StatusOK, struct {
			Video   components.Video `json:"video"`
			Warning string           `json:"warning,omitempty"`
		}{details, warning})
		return
	}
	metadataOnly := r.PostForm.Get("image") == "false"
	if imageURL != "" && !metadataOnly {
		if m.uploadStorageFull(r) {
			reportFullUploadStorage(w, true)
			warning = "Upload storage is full. You can save the link preview without an image."
		} else {
			ref, err := url.Parse(imageURL)
			if err == nil {
				link.ImageID, err = m.importLinkImage(ctx, w, final.ResolveReference(ref).String(), permission)
			}
			var quota uploadQuotaError
			if errors.As(err, &quota) {
				warning = "The preview image exceeds the available storage. You can save the link preview without it."
			} else if err != nil {
				warning = "The preview image couldn't be imported. The card can be saved without it."
			}
		}
	}
	if fragment {
		preview := metadataPreviewData{Details: link, KeepImage: metadataOnly, Message: "Preview ready. Edit the details or save."}
		if warning != "" {
			preview.Message = warning
			preview.KeepImage = true
			preview.KeptImageMessage = "Preview details refreshed. Your existing image was kept."
		}
		m.writeEditorPartial(w, r, "metadataPreview", http.StatusOK, preview)
		return
	}
	writeJSON(w, r, http.StatusOK, struct {
		Link    components.Link `json:"link"`
		Warning string          `json:"warning,omitempty"`
	}{link, warning})
}

func (m *module) importLinkImage(ctx context.Context, w http.ResponseWriter, raw string, permission role) (string, error) {
	select {
	case m.imageProcessing <- struct{}{}:
		defer func() { <-m.imageProcessing }()
	default:
		return "", errors.New("another image is being processed")
	}
	data, final, _, err := linkpreview.FetchBytes(ctx, m.linkClient, raw, "image/png, image/jpeg, image/gif", media.MaxImageBytes)
	if err != nil {
		return "", err
	}
	// The processing pipeline checks bytes, decoded dimensions, and image format.
	id, _, err := m.storeImageData(ctx, w, data, path.Base(final.Path), permission)
	return id, err
}
