// Package blog provides a Markdown blog with role-based publishing.
//
// Create one [Site] per application. Use [Site.AuthenticationPolicy] for the
// authentication policy and call [Site.Configure] from the module selection
// callback. Select both the returned descriptor and the authentication module.
package blog

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/trentnix/hyperserver/auth"
	"github.com/trentnix/hyperserver/modules/analytics"
	"github.com/trentnix/hyperserver/modules/blog/internal/components"
	"github.com/trentnix/hyperserver/modules/blog/internal/linkpreview"
	"github.com/trentnix/hyperserver/pkg/components/content"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/server"
	"github.com/trentnix/hyperserver/pkg/services/messaging"
	"github.com/trentnix/hyperserver/pkg/services/user"
)

//go:embed templates static internal/components/*.html
var blogModuleFS embed.FS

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
	if err := m.applySettings(); err != nil {
		return err
	}
	if !app.Config.Auth.Enabled || m.accounts == nil {
		return errors.New("blog requires authentication and account storage")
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
	m.views, err = prepareViews(app.ContentManager)
	if err != nil {
		return err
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
			downloadError = downloads.Close()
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
	downloads, err = openDownloadStore(images.root)
	if err != nil {
		return fmt.Errorf("open blog downloads: %w", err)
	}

	m.posts, m.images = store, images
	m.imageProcessing = make(chan struct{}, 1)
	m.linkClient = linkpreview.NewClient()
	m.linkProcessing = make(chan struct{}, 2)
	m.downloads = downloads
	m.media = combinedMedia{images: images, downloads: downloads}
	m.mediaReferences = store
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
