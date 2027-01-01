package application

import (
	"context"
	"errors"

	"github.com/trentnix/hyperserver/auth"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/services/flash"
	"github.com/trentnix/hyperserver/pkg/util"
)

// AuthModule selects authentication in Options.Modules. New supplies the
// application's services, policy, and providers when authentication is enabled.
func AuthModule() handlers.Descriptor {
	return auth.Module(auth.Dependencies{}, nil)
}

// configureAuthentication supplies services without implicitly selecting modules.
// The auth module validates its manager and enabled providers during initialization.
func (a *Application) configureAuthentication(ctx context.Context, catalog []handlers.Descriptor, options Options) ([]handlers.Descriptor, error) {
	if err := flash.ValidateSessionManager(a.Sessions); err != nil {
		return nil, err
	}
	cm := a.ContentManager
	if cm.AuthURL == "" {
		cm.AuthURL = "/login"
	}
	if util.SafeRedirectURL(cm.AuthURL, "") != cm.AuthURL {
		return nil, errors.New("auth login URL must be a local absolute path")
	}
	if cm.HomeURL == "" || util.SafeRedirectURL(cm.HomeURL, "") != cm.HomeURL {
		return nil, errors.New("auth home URL must be a local absolute path")
	}
	var providers []auth.Descriptor
	if options.AuthProviders == nil {
		providers = auth.Registered()
	} else {
		var err error
		providers, err = options.AuthProviders(ctx, a)
		if err != nil {
			return nil, err
		}
	}
	return handlers.Replace(catalog, auth.Module(auth.Dependencies{
		Accounts: a.Accounts, Sessions: a.Sessions, Mail: a.Mail, Policy: options.AuthPolicy,
	}, providers))
}
