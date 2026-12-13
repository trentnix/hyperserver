package blog

import "net/http"

// postPickerData configures the ordered picker shared by series and related content.
type postPickerData struct {
	ID, Name, Source, TitleLabel, SearchURL, SignInURL string
	MaxPosts                                           int
	OptionalTitle, IncludePages                        bool
}

type postPickerChoices struct {
	Choices, Selected []relatedChoice
}

func (m *module) renderPostPickerChoices(w http.ResponseWriter, r *http.Request, choices postPickerChoices) {
	body, err := m.views["postPickerChoices"].RenderFragment(r, choices)
	if err != nil {
		m.app.ContentManager.HandleError(w, r, "Unable to load choices.", err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(body))
}
