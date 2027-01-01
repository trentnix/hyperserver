package blog

import (
	"io/fs"
	"net/http"
	"time"

	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/media"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/ratelimit"
	"github.com/trentnix/hyperserver/pkg/routing"
)

// Routes binds public reading and explicitly protected publishing endpoints.
func (m *module) Routes(routes *routing.Routes) error {
	pages, err := m.auth.PageHandlers(routes)
	if err != nil {
		return err
	}
	routes.Handle("GET /login", m.invitationContext(pages.Login))
	pages.Submissions.Handle("POST /login", m.invitationContext(pages.LoginSubmit))
	routes.Handle("GET /register", m.invitationContext(pages.Registration))
	pages.Submissions.Handle("POST /register", m.invitationContext(pages.RegistrationSubmit))

	if m.settings.MultiUser {
		routes.HandleFunc("GET /invite", m.openInvitation)
		routes.HandleFunc("POST /invite/dismiss", m.dismissInvitation)
		routes.Handle("GET /invite/accept", m.invitationContext(http.HandlerFunc(m.acceptInvitation)))
		routes.Handle("POST /invite/accept", m.invitationContext(http.HandlerFunc(m.acceptInvitation)))
		routes.Handle("GET /users/add", m.requireAdmin(m.userEditor))
		routes.Handle("POST /users", m.requireAdmin(m.saveUser))
		routes.Handle("POST /users/{id}/invite", m.requireAdmin(m.resendInvitation))
	}
	routes.Handle("GET /users", m.requireAdmin(m.users))
	routes.Handle("GET /users/{id}", m.requireAdmin(m.userEditor))
	routes.Handle("POST /users/{id}", m.requireAdmin(m.saveUser))
	routes.Handle("GET /users/{id}/remove", m.requireAdmin(m.removeUser))
	routes.Handle("POST /users/{id}/remove", m.requireAdmin(m.removeUser))
	assets, err := fs.Sub(blogModuleFS, "static")
	if err != nil {
		return err
	}
	assetFiles := http.FileServerFS(assets)
	routes.Handle("GET /assets/", http.StripPrefix("/assets/", assetFiles))
	versioned := "/assets/" + m.site.editorVersion + "/"
	routes.Handle("GET "+versioned+"js/", http.StripPrefix(versioned, assetFiles))
	routes.Handle("GET "+versioned+"js/component-editors.js", components.Default().EditorScript())
	routes.HandleFunc("GET /assets/js/htmx-errors.js", htmx.ServeErrorScript)
	routes.Handle("GET /assets/js/component-editors.js", components.Default().EditorScript())
	if m.localAssets != nil {
		routes.HandleFunc("GET /local-assets/{name}", m.requireSetup(m.localAsset))
	}
	routes.HandleFunc("GET /{$}", m.publicReading(m.index))
	routes.HandleFunc("GET /posts", m.publicReading(m.archive))
	searchRoutes, err := routes.WithRateLimit(ratelimit.Policy{Requests: searchRequestsPerMinute, Window: time.Minute, MaxClients: 4096})
	if err != nil {
		return err
	}
	searchRoutes.HandleFunc("GET /search", m.requireSetup(m.search))
	routes.HandleFunc("GET /posts/recent", m.requireSetup(m.recent))
	routes.HandleFunc("GET /post/s/{slug}", m.publicReading(m.post))
	routes.HandleFunc("GET /post/id/{id}", m.publicReading(m.post))
	routes.HandleFunc("GET /images/{id}", m.requireSetup(m.image))
	routes.HandleFunc("GET /files/{id}", m.requireSetup(m.download))
	routes.HandleFunc("GET /social/mastodon", m.requireSetup(m.mastodonEmbed))
	routes.HandleFunc("GET "+components.EmbedFramePath, m.requireSetup(m.embedFrame))
	routes.HandleFunc("GET /post/files/pick", m.filePicker)
	routes.HandleFunc("GET /post/files/{id}/name", m.audioFilename)
	routes.Handle("GET /post/related", m.requirePicker(m.relatedChoices))
	routes.HandleWithBodyLimit("POST /post/link-preview", http.HandlerFunc(m.fetchLink), 16*1024)
	routes.HandleWithBodyLimit("POST /post/video-details", http.HandlerFunc(m.fetchVideoDetails), 16*1024)
	routes.HandleWithBodyLimit("POST /post/social-preview", m.requireEditorFeedback(m.previewSocialPost, "socialPreviewFeedback"), 32*1024)
	// Let the validator see the entire input even at nine form-encoded bytes per UTF-16 code unit.
	routes.HandleWithBodyLimit("POST /post/embed-preview", m.requireSetup(m.previewEmbed), 24*1024)
	routes.HandleWithBodyLimit("POST /post/files/upload", http.HandlerFunc(m.uploadDownload), (media.MaxDownloadBytes + 2*routing.MiB))
	routes.HandleFunc("GET /rss", m.requireSetup(m.rss))
	routes.HandleFunc("GET /sitemap.xml", m.requireSetup(m.sitemap))
	routes.HandleFunc("GET /robots.txt", m.requireSetup(m.robots))
	routes.Handle("GET /history/{kind}/{id}", m.requireHistoryOwner(m.revisions))
	routes.Handle("GET /history/{kind}/{id}/delete/{revision}", m.requireHistoryOwner(m.confirmRevisionDelete))
	routes.HandleWithBodyLimit("POST /history/{kind}/{id}/restore", m.requireHistoryOwner(m.restoreRevision), routing.MiB)
	routes.Handle("POST /history/{kind}/{id}/delete/{revision}", m.requireHistoryOwner(m.deleteRevision))
	routes.Handle("GET /profile", m.requireAdmin(m.profileEditor))
	routes.Handle("GET /profile/history", m.requireAdmin(m.profileHistory))
	routes.Handle("GET /profile/history/delete/{revision}", m.requireAdmin(m.confirmProfileRevisionDelete))
	routes.Handle("POST /profile/history/delete/{revision}", m.requireAdmin(m.deleteProfileRevision))
	routes.Handle("GET /media", m.requireAdmin(m.mediaLibrary))
	if m.analytics != nil {
		routes.Handle("GET "+analyticsURL, m.requireAdmin(m.analyticsReport))
	}
	routes.HandleWithBodyLimit("POST /media/select", m.requireRoleWithFeedback(m.checkImageSelection, func(r role) bool { return r == roleAdmin }, m.imageSelectionError), 1024)
	routes.HandleWithBodyLimit("POST /media/upload", m.requireAdmin(m.uploadMedia), 10*routing.MiB)
	routes.Handle("GET /media/{id}", m.requireAdmin(m.mediaDetail))
	routes.Handle("POST /media/{id}", m.requireAdmin(m.saveMediaMetadata))
	routes.Handle("GET /media/unused", m.requireAdmin(m.unusedMedia))
	routes.Handle("GET /media/delete-unused", m.requireAdmin(m.confirmUnusedMediaDelete))
	routes.HandleWithBodyLimit("POST /media/delete-unused", m.requireAdmin(m.deleteUnusedMedia), routing.MiB)
	routes.Handle("GET /media/delete/{id}", m.requireAdmin(m.confirmMediaDelete))
	routes.Handle("POST /media/delete/{id}", m.requireAdmin(m.deleteMedia))
	routes.HandleWithBodyLimit("POST /profile", m.requireAdmin(m.saveProfile), routing.MiB)
	routes.HandleWithBodyLimit("POST /profile/restore", m.requireAdmin(m.restoreProfile), routing.MiB)
	routes.HandleFunc("GET /about", m.publicReading(m.page))
	routes.HandleFunc("GET /page/{slug}", m.publicReading(m.page))
	routes.Handle("GET /pages", m.requireAdmin(m.pages))
	routes.Handle("GET /pages/create", m.requireAdmin(m.currentEditor(m.pageEditor)))
	routes.Handle("GET /pages/update/{id}", m.requireAdmin(m.currentEditor(m.pageEditor)))
	routes.Handle("GET /pages/delete/{id}", m.requireAdmin(m.confirmPageDelete))
	routes.HandleWithBodyLimit("POST /pages", m.requireAdmin(m.savePage), routing.MiB)
	routes.HandleWithBodyLimit("POST /pages/{id}", m.requireAdmin(m.savePage), routing.MiB)
	routes.Handle("POST /pages/delete/{id}", m.requireAdmin(m.deletePage))
	routes.HandleFunc("GET /projects", m.publicReading(m.page))
	routes.HandleFunc("GET /project/s/{slug}", m.publicReading(m.page)) // Retain published project links.
	routes.Handle("GET /post/create", m.requirePostOwner(m.currentEditor(m.editor)))
	routes.HandleWithBodyLimit("POST /post/markdown-import", m.requireWriter(m.prepareMarkdownImport), components.MaxMarkdownBytes)
	routes.Handle("GET /post/manage", m.requireWriter(m.managePosts))
	routes.Handle("GET /post/update/{id}", m.requirePostOwner(m.currentEditor(m.editor)))
	seriesEditor := m.requirePicker(m.ownedPost(m.seriesEditor))
	routes.Handle("GET /post/series/{id}", seriesEditor)
	routes.Handle("GET /post/series", seriesEditor)
	routes.Handle("GET /post/delete/{id}", m.requireWriter(m.ownedPost(m.confirmDelete)))
	routes.HandleWithBodyLimit("POST /post", m.requirePostOwner(m.save), routing.MiB)
	routes.HandleWithBodyLimit("POST /post/{id}", m.requirePostOwner(m.save), routing.MiB)
	routes.Handle("POST /post/publish/{id}", m.requirePostOwner(m.publishPost))
	routes.Handle("POST /post/delete/{id}", m.requirePostOwner(m.delete))
	routes.HandleWithBodyLimit("POST /post/preview", m.requireEditorFeedback(m.preview, "writingPreview"), routing.MiB)
	routes.HandleWithBodyLimit("POST /post/album-preview", m.requireWriter(m.previewAlbum), routing.MiB)
	routes.HandleWithBodyLimit("POST /post/album-order", m.requireEditorFeedback(m.renderAlbumOrder, "albumOrderError"), routing.MiB)
	routes.HandleWithBodyLimit("POST /post/album-selection", m.requireAdmin(m.checkAlbumSelection), 16*1024)
	routes.HandleWithBodyLimit("POST /post/component-position", m.requireWriter(m.postComponentPosition), routing.MiB)
	routes.HandleWithBodyLimit("POST /post/component-settings", m.requireEditorFeedback(m.validateComponentSettings, "componentSettingsError"), routing.MiB)
	routes.HandleWithBodyLimit("POST /post/images/upload", http.HandlerFunc(m.upload), 10*routing.MiB)
	routes.HandleFunc("GET "+authReturnURL, m.requireSetup(m.continueSetup))
	routes.HandleFunc("/", m.requireSetup(m.app.ContentManager.HandleNotFound))
	return routes.Err()
}
