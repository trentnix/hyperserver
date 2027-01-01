// Package blog provides a Markdown blog with role-based publishing.
// The module owns its configuration, authorization rules, templates, and content storage.
package blog

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/trentnix/hyperserver/auth"
	"github.com/trentnix/hyperserver/modules/analytics"
	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/linkpreview"
	"github.com/trentnix/hyperserver/modules/blog/internal/writing"
	"github.com/trentnix/hyperserver/pkg/components/content"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/server"
	"github.com/trentnix/hyperserver/pkg/services/messaging"
	"github.com/trentnix/hyperserver/pkg/services/user"
	"gopkg.in/yaml.v3"
)

//go:embed templates static internal/components/*.html
var blogModuleFS embed.FS

const (
	defaultRSSPostLimit        = 50
	defaultFileStorageLimitMiB = 1024
)

func defaultSettings() *Settings {
	return &Settings{InviteExpiration: 7 * 24 * time.Hour, RSSPostLimit: defaultRSSPostLimit, FileStorageLimitMiB: defaultFileStorageLimitMiB}
}

// Settings is loaded from modules/blog/config.yaml during module initialization.
type Settings struct {
	AdminEmail       string        `yaml:"adminEmail"`
	MultiUser        bool          `yaml:"multiUser"`
	InviteExpiration time.Duration `yaml:"inviteExpiration"`

	// TimeZone is the IANA time zone for author-entered times. It defaults to UTC.
	TimeZone string `yaml:"timeZone"`

	// EmbedOrigins lists HTTPS origins that the Embed component can frame.
	EmbedOrigins []string `yaml:"embedOrigins"`

	// RecentPostCount limits sidebar and footer links, not the full archive.
	RecentPostCount int `yaml:"recentPostCount"`

	// RSSPostLimit limits feed entries. Zero includes all published posts.
	RSSPostLimit int `yaml:"rssPostLimit"`
	// CachePublicResponses enables in-process caching of anonymous reading pages.
	CachePublicResponses bool `yaml:"cachePublicResponses"`
	// FileStorageLimitMiB caps image bundles, downloads, PDFs, and audio stored by the site.
	FileStorageLimitMiB int64 `yaml:"fileStorageLimitMiB"`

	// UploadsDirectory holds uploaded images and files, relative to the application configuration directory.
	UploadsDirectory string `yaml:"uploadsDirectory"`

	// AssetsDirectory optionally serves application-owned files at /local-assets/{name}.
	// The directory must exist. Relative paths use the application configuration directory.
	AssetsDirectory string `yaml:"assetsDirectory"`

	Storage struct {
		Provider   string `yaml:"provider"`
		Connection string `yaml:"connection"`
	} `yaml:"storage"`
}

// UnmarshalYAML rejects fractional limits instead of letting YAML truncate them.
// The callback preserves the caller's strict field validation.
func (s *Settings) UnmarshalYAML(unmarshal func(any) error) error {
	var fields map[string]yaml.Node
	if err := unmarshal(&fields); err != nil {
		return err
	}
	for _, key := range []string{"rssPostLimit", "fileStorageLimitMiB"} {
		if value, ok := fields[key]; ok && value.ShortTag() != "!!int" {
			return fmt.Errorf("yaml: line %d: blog.%s must be an integer", value.Line, key)
		}
	}
	type plain Settings
	return unmarshal((*plain)(s))
}

// Access shares blog access with authentication and rendering.
// Module initialization sets the identity once, before requests are accepted.
type Access struct {
	emailKey       string
	multiUser      bool
	accounts       user.AccountRepository
	administration user.AdministrationRepository
	setup          *setupState
}

// AllowAccount admits assigned accounts and the initial administrator during setup.
func (a *Access) AllowAccount(ctx context.Context, address string) (bool, error) {
	if a == nil || a.accounts == nil {
		return false, errors.New("blog access is not initialized")
	}
	account, err := a.accounts.GetByEmail(ctx, address)
	if err == nil && role(account.Role).valid() {
		return a.multiUser || account.RegistrationAuthType != "", nil
	}
	if err != nil && !errors.Is(err, user.ErrUserNotFound) {
		return false, err
	}
	if user.EmailKey(address) != a.emailKey {
		return false, nil
	}
	users, err := a.administration.ListUsers(ctx)
	if err != nil {
		return false, err
	}
	// Another request may have assigned the initial role after GetByEmail.
	// Use the newer snapshot before denying the configured administrator.
	for _, current := range users {
		if user.EmailKey(current.Email) == a.emailKey && role(current.Role).valid() {
			return a.multiUser || current.RegistrationAuthType != "", nil
		}
	}
	return len(users) == 0, nil
}

// module owns one application's views, content repositories, and uploads.
type module struct {
	site             *Site
	settings         *Settings
	location         *time.Location
	embedOrigins     components.EmbedOrigins
	access           *Access
	accounts         user.AccountRepository
	administration   user.AdministrationRepository
	mail             *messaging.MailClient
	app              *server.ApplicationServer
	auth             *auth.AuthManager
	posts            repository
	pageStore        pageRepository
	searchStore      publicSearchRepository
	tags             tagRepository
	profileStore     profileRepository
	profile          *ProfileState
	images           imageStore
	downloads        downloadStore
	downloadUploadMu sync.Mutex
	linkClient       *http.Client
	linkBudget       linkpreview.Budget
	linkProcessing   chan struct{}
	media            mediaStore
	mediaReferences  mediaReferenceRepository
	mediaMetadata    mediaMetadataRepository
	mediaAccess      mediaAccessRepository
	history          revisionRepository
	series           seriesRepository
	localAssets      *os.Root
	close            func() error
	views            map[string]*content.View
	feed             feedCache
	recentPosts      cachedValue[int, []ArchiveEntry]
	archivePosts     cachedValue[int, []ArchiveEntry]
	publicResponses  publicResponseCache
	analytics        readerAnalytics
	now              func() time.Time

	// mediaMu prevents cleanup from racing with uploads or saves of media references.
	mediaMu sync.RWMutex
	// imageProcessing bounds decode/resize memory to one upload per application.
	imageProcessing chan struct{}
}

// init registers the factory without opening storage or creating runtime state.
func init() {
	handlers.Register(handlers.Descriptor{Name: "blog", Requires: blogRequirements(), New: func() handlers.Handler {
		return &module{settings: defaultSettings()}
	}})
}

func blogRequirements() []handlers.Requirement {
	return []handlers.Requirement{{Capability: auth.ManagerCapability}, {Capability: analytics.Capability, Optional: true}}
}

func (m *module) BindDependencies(d handlers.Dependencies) error {
	var err error
	if m.auth, err = handlers.GetDependency[*auth.AuthManager](d, auth.ManagerCapability); err != nil {
		return err
	}
	if m.analytics, err = handlers.GetDependency[readerAnalytics](d, analytics.Capability); err != nil {
		return err
	}
	if m.analytics != nil && !m.analytics.Enabled() {
		m.analytics = nil
	}
	return nil
}

// Configuration supplies the destination for the module's YAML settings.
func (m *module) Configuration() any { return m.settings }

// Init validates settings, prepares views, and opens content storage before serving.
// It initializes the shared administrator rule only after setup succeeds.
func (m *module) Init(ctx context.Context, app *server.ApplicationServer) (err error) {
	if m.access == nil {
		return errors.New("configure the blog through Site.Configure")
	}
	if m.settings == nil {
		return errors.New("blog requires settings")
	}
	if !form.ValidEmail(m.settings.AdminEmail) {
		return errors.New("blog.adminEmail must be a valid email address")
	}
	if m.settings.RecentPostCount < 1 {
		return errors.New("blog.recentPostCount must be greater than zero")
	}
	if m.settings.RSSPostLimit < 0 {
		return errors.New("blog.rssPostLimit must be zero or greater")
	}
	if m.settings.FileStorageLimitMiB < 1 || m.settings.FileStorageLimitMiB > math.MaxInt64/routing.MiB {
		return errors.New("blog.fileStorageLimitMiB must be a positive integer that fits in bytes")
	}
	m.location = time.UTC
	if m.settings.TimeZone != "" {
		m.location, err = writing.LoadTimeZone(m.settings.TimeZone)
		if err != nil {
			return fmt.Errorf("blog.timeZone must name an IANA time zone: %w", err)
		}
	}
	m.embedOrigins, err = components.ParseEmbedOrigins(m.settings.EmbedOrigins)
	if err != nil {
		return err
	}
	if !app.Config.Auth.Enabled || m.accounts == nil {
		return errors.New("blog requires authentication and account storage")
	}
	if m.settings.MultiUser && m.settings.InviteExpiration <= 0 {
		return errors.New("blog.inviteExpiration must be greater than zero")
	}
	var ok bool
	m.administration, ok = m.accounts.(user.AdministrationRepository)
	if !ok {
		return errors.New("blog requires account storage with user administration")
	}
	if _, ok := m.accounts.(user.InvitationRepository); m.settings.MultiUser && !ok {
		return errors.New("blog requires account storage with invitation support")
	}
	m.app = app
	templates, err := prepareTemplates(app.ContentManager)
	if err != nil {
		return err
	}
	m.views = make(map[string]*content.View)
	for _, name := range []string{
		"albumViewer",
		"albumSelection",
		"imageSelection",
		"imageUploadFeedback",
		"albumOrder",
		"albumOrderError",
		"filePickerResults",
		"fileUploadFeedback",
		"postPickerChoices",
		"seriesSearchResults",
		"seriesSelection",
		"mastodonEmbed",
		"embedFrame",
		"embedPreview",
		"socialPreviewFeedback",
		"metadataPreview",
		"writingPreview",
		"componentSettingsError",
		"users",
		"userEditor",
		"userRemove",
		"invitation",
		"post",
		"posts",
		"archive",
		"analytics",
		"search",
		"recent",
		"page",
		"pages",
		"pageEditor",
		"editor",
		"seriesNavigation",
		"formError",
		"postError",
		"delete",
		"message",
		"profileEditor",
		"profileHistory",
		"profileRevisionPreview",
		"history",
		"revisionPreview",
		"revisionDelete",
		"media",
		"mediaLibrary",
		"mediaUploadError",
		"mediaDetail",
		"mediaDelete",
		"mediaDeleteAll",
		"mediaDeleteResult",
	} {
		view, err := templates.View(app.ContentManager, "blog."+name)
		if err != nil {
			return err
		}
		m.views[name] = view
	}

	store, closeStore, err := openRepository(ctx, *m.settings, app.Config.App.WorkingDirectory)
	if err != nil {
		return fmt.Errorf("open blog storage: %w", err)
	}
	var images *fileImageStore
	var downloads *fileDownloadStore
	var assets *os.Root
	closeResources := func() error {
		var assetError, imageError, downloadError error
		if downloads != nil {
			downloadError = downloads.root.Close()
		}
		if assets != nil {
			assetError = assets.Close()
		}
		if images != nil {
			imageError = images.Close()
		}
		return errors.Join(assetError, imageError, downloadError, closeStore())
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, closeResources())
		}
	}()

	setupEmail, err := store.initialSetupEmail(ctx, m.settings.AdminEmail)
	if err != nil {
		return err
	}
	account, err := m.accounts.GetByEmail(ctx, setupEmail)
	if err != nil && !errors.Is(err, user.ErrUserNotFound) {
		return fmt.Errorf("load blog setup: %w", err)
	}
	if account != nil && account.Verified {
		if err := m.administration.InitializeRole(ctx, setupEmail, string(roleAdmin)); err != nil {
			return err
		}
		if err := store.assignUnownedContent(ctx, account.ID); err != nil {
			return fmt.Errorf("assign blog ownership: %w", err)
		}
	}
	setup, err := newSetupState(ctx, store, m.accounts, user.EmailKey(setupEmail))
	if err != nil {
		return fmt.Errorf("load blog setup: %w", err)
	}
	profile, err := store.GetProfile(ctx)
	if errors.Is(err, errNotFound) {
		profile, err = Profile{Name: "My Blog"}, nil
	}
	if err == nil {
		err = profile.validate()
	}
	if err != nil {
		return fmt.Errorf("load blog profile: %w", err)
	}
	images, err = openImageStore(m.settings.UploadsDirectory, app.Config.App.WorkingDirectory)
	if err != nil {
		return fmt.Errorf("open blog uploads: %w", err)
	}
	assets, err = openLocalAssets(m.settings.AssetsDirectory, app.Config.App.WorkingDirectory)
	if err != nil {
		return fmt.Errorf("open blog assets: %w", err)
	}
	if err := validateAssetSeparation(images.root, assets); err != nil {
		return err
	}
	m.posts, m.images = store, images
	m.imageProcessing = make(chan struct{}, 1)
	m.linkClient = linkpreview.NewClient()
	m.linkProcessing = make(chan struct{}, 2)
	downloads, err = openDownloadStore(images.root)
	if err != nil {
		return fmt.Errorf("open blog downloads: %w", err)
	}
	m.downloads = downloads
	m.media, m.mediaReferences = downloadMedia{images, downloads}, store
	m.mediaMetadata = store
	m.pageStore = store
	m.searchStore = store
	m.tags = store
	m.profileStore = store
	m.mediaAccess = store
	m.history = store
	m.series = store
	if m.profile == nil {
		m.profile = &ProfileState{}
	}
	m.profile.mu.Lock()
	m.profile.value = profile
	m.profile.mu.Unlock()
	m.localAssets = assets
	m.close = closeResources
	m.access.emailKey = user.EmailKey(setupEmail)
	m.access.multiUser = m.settings.MultiUser
	m.access.setup = setup
	m.access.accounts, m.access.administration = m.accounts, m.administration
	if m.site != nil {
		m.site.populateNavigation = m.populateNavigation
		m.site.checkContent = store.checkHealth
	}
	return nil
}

// Shutdown closes content and image storage after requests have drained.
// It must only be called after successful initialization.
func (m *module) Shutdown(context.Context) error { return m.close() }

// adminPageKey marks management responses without confusing them with public pages viewed by an administrator.
type adminPageKey struct{}

// requireAdmin rejects accounts that do not satisfy the administrator rule, marks management
// responses for rendering, and prevents caching, including access denials.
func (m *module) requireAdmin(next http.HandlerFunc) http.Handler {
	return m.requireRole(next, func(r role) bool { return r == roleAdmin })
}
