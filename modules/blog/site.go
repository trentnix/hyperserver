package blog

import (
	"context"
	"errors"
	"net/http"

	"github.com/trentnix/hyperserver/pkg/application"
	"github.com/trentnix/hyperserver/pkg/handlers"
	contentservice "github.com/trentnix/hyperserver/pkg/services/content"
)

// Site assembles one application's blog module, rendering, and role-based
// authentication policy. Its zero value is ready to configure. Create one Site per
// application and do not copy it. Assembly methods run during startup, before
// requests are accepted. The application still selects services and modules.
type Site struct {
	access        Access
	profile       ProfileState
	configured    bool
	content       *contentservice.ContentManagerService
	editorVersion string

	// Module initialization supplies navigation after its storage opens.
	populateNavigation func(*http.Request, navigation) navigation
	checkContent       func(context.Context) error
}

// CheckHealth checks the initialized blog content store without loading content.
// It is safe for concurrent calls after application startup.
func (s *Site) CheckHealth(ctx context.Context) error {
	if s.checkContent == nil {
		return errors.New("blog content storage is not initialized")
	}
	return s.checkContent(ctx)
}

// Configure sets up shared rendering and returns the blog descriptor. Call it
// from application.Options.Modules, before views are prepared. A Site can be
// configured only once. The module owns its content and image storage, while
// application services retain their existing owner.
func (s *Site) Configure(app *application.Application) (handlers.Descriptor, error) {
	if s.configured {
		return handlers.Descriptor{}, errors.New("blog site is already configured")
	}
	if app.Accounts == nil || !app.Config.Auth.Enabled {
		return handlers.Descriptor{}, errors.New("blog requires authentication and account storage")
	}
	if app.Config.Auth.RegistrationEnabled && !app.Config.Auth.RegisterRequiresVerification {
		return handlers.Descriptor{}, errors.New("blog requires auth.registerRequiresVerification: true when registration is enabled")
	}
	version, err := editorAssetVersion()
	if err != nil {
		return handlers.Descriptor{}, err
	}
	s.editorVersion = version
	if err := s.configureRendering(app.ContentManager, app.Accounts, app.Config.Auth.RegistrationEnabled); err != nil {
		return handlers.Descriptor{}, err
	}
	s.configured = true
	s.content = app.ContentManager
	accounts := app.Accounts
	return handlers.Descriptor{Name: "blog", Requires: blogRequirements(), New: func() handlers.Handler {
		return &module{settings: defaultSettings(), access: &s.access, profile: &s.profile, accounts: accounts, mail: app.Mail, site: s}
	}}, nil
}
