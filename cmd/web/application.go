package main

import (
	"context"
	"errors"

	_ "github.com/trentnix/hyperserver/auth/modules/email"
	_ "github.com/trentnix/hyperserver/auth/modules/google"
	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/modules/analytics"
	"github.com/trentnix/hyperserver/modules/blog"
	"github.com/trentnix/hyperserver/pkg/application"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/services/configured"
)

// newApplication selects the blog and authentication modules with one shared
// administrator rule. The framework initializes and owns the configured services.
func newApplication(ctx context.Context, cfg config.Config, site *blog.Site) (*application.Application, error) {
	if cfg.HTTP.ListenHost == "" || cfg.HTTP.Port == 0 {
		return nil, errors.New("configure http.listenHost and a nonzero http.port")
	}
	// Blog roles require proof of email ownership.
	cfg.Auth.RegisterRequiresVerification = true
	return application.New(ctx, cfg, application.Options{
		AccountProviders:      configured.AccountProviders(cfg),
		SessionProviders:      configured.SessionProviders(cfg),
		AuthPolicy:            site.AuthenticationPolicy(),
		ContentSecurityPolicy: blog.ContentSecurityPolicy,
		Modules: func(_ context.Context, app *application.Application) ([]handlers.Descriptor, error) {
			module, err := site.Configure(app)
			if err != nil {
				return nil, err
			}
			return []handlers.Descriptor{module, application.AuthModule(), analytics.Module()}, nil
		},
	})
}
