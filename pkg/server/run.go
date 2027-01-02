package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

// ErrHTTPDrainIncomplete means handlers may still be using application services.
// The caller must exit or wait for those handlers before closing their services.
var ErrHTTPDrainIncomplete = errors.New("HTTP shutdown did not finish draining requests; shared services left open until process exit")

// Run calls prepare, serves HTTP and runs the application's shutdown hooks.
// Call it once per application. The caller handles signals and cancels ctx
// to stop serving.
//
// prepare must return a server and a listener without starting the server.
// Run closes the listener even if prepare returns an error. Register other
// resources with [ApplicationServer.OnShutdown] as they are acquired.
//
// The HTTP drain timeout defaults to ten seconds and can be set with
// http.shutdownTimeout. [ApplicationServer.Shutdown] uses a separate deadline.
// Startup failures also run shutdown hooks. If draining fails, Run skips the
// hooks and returns an error matching [ErrHTTPDrainIncomplete]. Exit or wait
// for handlers to finish before releasing shared resources. The caller remains
// responsible for hijacked connections.
func (s *ApplicationServer) Run(ctx context.Context, prepare func(context.Context) (*http.Server, net.Listener, error)) (err error) {
	if s == nil {
		return fmt.Errorf("run requires an application")
	}
	drained := true
	defer func() {
		if drained {
			err = errors.Join(err, s.Shutdown())
		}
	}()

	timeout := 10 * time.Second
	if s.Config != nil && s.Config.HTTP.ShutdownTimeout != nil {
		timeout = *s.Config.HTTP.ShutdownTimeout
	}
	if timeout <= 0 {
		return fmt.Errorf("http.shutdownTimeout must be positive")
	}
	if prepare == nil {
		return fmt.Errorf("run requires a preparation function")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	httpServer, listener, err := prepare(ctx)
	if err != nil {
		if listener != nil {
			listener.Close()
		}
		return err
	}

	err = ServeHTTP(ctx, httpServer, listener, timeout)
	drained = !errors.Is(err, ErrHTTPDrainIncomplete)
	return err
}

// Serve closes its listener, but ServeTLS can fail before it reaches Serve.
type onceCloseListener struct {
	net.Listener
	close func() error
}

func (l *onceCloseListener) Close() error { return l.close() }

// ServeHTTP serves s until ctx is canceled or serving fails. It takes ownership
// of listener and closes it even on startup failure. For plain HTTP, BaseContext
// receives the original listener. A non-nil s.TLSConfig selects ServeTLS and
// must supply the server certificate.
//
// The server must not already be serving. The positive timeout limits request
// draining independently of ctx. If draining fails, ServeHTTP closes connections
// and returns an error matching [ErrHTTPDrainIncomplete]. The caller manages
// hijacked connections and application resources. Use [ApplicationServer.Run]
// to include application cleanup.
func ServeHTTP(ctx context.Context, s *http.Server, listener net.Listener, timeout time.Duration) error {
	var err error
	switch {
	case s == nil || listener == nil:
		err = fmt.Errorf("serving requires an HTTP server and listener")
	case timeout <= 0:
		err = fmt.Errorf("HTTP drain timeout must be positive")
	default:
		err = ctx.Err()
	}
	if err != nil {
		if listener != nil {
			listener.Close()
		}
		return err
	}

	if s.TLSConfig != nil {
		listener = &onceCloseListener{listener, sync.OnceValue(listener.Close)}
		defer listener.Close()
	}

	done := make(chan error, 1)
	go func() {
		if s.TLSConfig != nil {
			done <- s.ServeTLS(listener, "", "")
		} else {
			done <- s.Serve(listener)
		}
	}()

	select {
	case err = <-done:
	case <-ctx.Done():
	}

	// Active requests need a drain budget independent of the canceled run context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	shutdownErr := s.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		shutdownErr = errors.Join(ErrHTTPDrainIncomplete, shutdownErr, s.Close())
	}
	if err == nil {
		err = <-done
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return errors.Join(err, shutdownErr)
}
