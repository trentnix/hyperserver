// Command hello serves a greeting as a full page or an HTMX fragment
// using one route and a shared template partial.
package main

import (
	"context"
	"embed"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/pkg/application"
	"github.com/trentnix/hyperserver/pkg/components/content"
	"github.com/trentnix/hyperserver/pkg/components/form"
	"github.com/trentnix/hyperserver/pkg/components/htmx"
	"github.com/trentnix/hyperserver/pkg/handlers"
	"github.com/trentnix/hyperserver/pkg/routing"
	"github.com/trentnix/hyperserver/pkg/server"
)

//go:embed templates static/htmx.min.js
var files embed.FS

type greeting struct {
	view *content.View
}

func (m *greeting) Init(_ context.Context, app *server.ApplicationServer) error {
	var err error
	m.view, err = content.PrepareView(app.ContentManager, "hello.greeting",
		content.TemplatePath{FS: files, Path: "templates/greeting.html"})
	return err
}

func (m *greeting) Routes(routes *routing.Routes) error {
	routes.Handle("GET /static/htmx.min.js", http.FileServerFS(files))
	routes.HandleFunc("GET /static/htmx-errors.js", htmx.ServeErrorScript)
	routes.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if err := form.Parse(r); err != nil {
			http.Error(w, err.Message, err.StatusCode)
			return
		}
		page := m.view.Content(r, r.Form.Get("name"))
		if err := page.Render(w, r); err != nil {
			page.HandleRenderError(w, r, "Unable to display the greeting", err)
		}
	})
	return routes.Err()
}

func newApplication(ctx context.Context, cfg config.Config) (*application.Application, error) {
	return application.New(ctx, cfg, application.Options{
		ContentSecurityPolicy: "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
		Modules: func(_ context.Context, app *application.Application) ([]handlers.Descriptor, error) {
			app.ContentManager.AddLayout(content.PageType, files, "templates/page.html")
			app.ContentManager.AddLayout(content.HTMXType, files, "templates/fragment.html")
			return []handlers.Descriptor{
				{Name: "greeting", New: func() handlers.Handler { return &greeting{} }},
			}, nil
		},
	})
}

func run(ctx context.Context) error {
	cfg, err := config.GetConfig()
	if err != nil {
		return err
	}
	app, err := newApplication(ctx, cfg)
	if err != nil {
		return err
	}
	return app.Run(ctx, func(ctx context.Context) (*http.Server, net.Listener, error) {
		httpServer, err := server.NewHTTPServer(app.Config.HTTP, app.Handler)
		if err != nil {
			return nil, nil, err
		}
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", httpServer.Addr)
		if err == nil {
			log.Printf("Listening on %s", listener.Addr())
		}
		return httpServer, listener, err
	})
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
