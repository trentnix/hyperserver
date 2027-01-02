// Package session manages named sessions through application-supplied stores.
//
// Use [WithSessionManager] to attach a manager to each request. [Get] reuses
// the named session within a request. Call [Session.Save] before writing the
// response to persist changes. [Session.Rotate] requires a [RotatingStore].
package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/trentnix/hyperserver/internal/reflectutil"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
)

type (
	// SessionManager maps session names to stores and owns the providers it
	// initializes. Call [SessionManager.Close] after all consumers stop.
	SessionManager struct {
		// Types maps session names to provider names, with "default" as the fallback.
		// Configure mappings before serving requests. Providers are fixed at construction.
		Types   map[string]string
		stores  map[string]SessionStore
		closers []io.Closer
	}

	ctxKey int
)

const (
	sessionRegistryKey ctxKey = iota

	defaultStore = "default"
)

// GetSessionManager returns the manager attached to r, or nil if absent.
func GetSessionManager(r *http.Request) *SessionManager {
	if r == nil {
		return nil
	}
	manager, _ := r.Context().Value(SessionContextKey).(*SessionManager)
	return manager
}

// StoreFactory initializes a session store. On failure it must release any
// partially acquired resources. Success means the store is ready for use and
// the manager owns it. Unavailable stores must return an error.
// The returned store must not be nil, including a typed nil inside an interface.
type StoreFactory func(context.Context) (SessionStore, error)

// CheckHealth probes selected stores that expose CheckHealth(context.Context).
// In-process stores need no I/O probe. Remote stores should implement that method
// to make outages visible. It must be safe for concurrent calls and honor ctx.
func (m *SessionManager) CheckHealth(ctx context.Context) error {
	for _, name := range slices.Sorted(maps.Keys(m.stores)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if check, ok := m.stores[name].(interface{ CheckHealth(context.Context) error }); ok {
			if err := check.CheckHealth(ctx); err != nil {
				return fmt.Errorf("session store %s: %w", name, err)
			}
		}
	}
	return ctx.Err()
}

// NewSessionManager validates selections and initializes each selected provider
// once. It copies session mappings and releases acquired resources on failure.
// Call Close after all consumers stop. Requests never initialize providers.
// Provider names are case-insensitive. Unselected factories are not called.
func NewSessionManager(ctx context.Context, types map[string]string, factories map[string]StoreFactory) (*SessionManager, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	providers := make(map[string]StoreFactory, len(factories))
	for _, name := range slices.Sorted(maps.Keys(factories)) {
		key := strings.ToLower(name)
		if key == "" || strings.TrimSpace(key) != key || factories[name] == nil {
			return nil, fmt.Errorf("invalid session store factory %q", name)
		}
		if _, exists := providers[key]; exists {
			return nil, fmt.Errorf("duplicate session store factory %q", name)
		}
		providers[key] = factories[name]
	}

	m := &SessionManager{Types: maps.Clone(types), stores: make(map[string]SessionStore)}
	selected := make(map[string]bool)
	for _, sessionName := range slices.Sorted(maps.Keys(m.Types)) {
		name := m.Types[sessionName]
		if providers[strings.ToLower(name)] == nil {
			return nil, fmt.Errorf("session %q selects unknown store %q", sessionName, name)
		}
		selected[strings.ToLower(name)] = true
	}

	for _, name := range slices.Sorted(maps.Keys(selected)) {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, m.Close())
		}
		store, err := providers[name](ctx)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("initialize session store %s: %w", name, err), m.Close())
		}
		if reflectutil.IsNil(store) {
			return nil, errors.Join(fmt.Errorf("session store %q returned no instance", name), m.Close())
		}
		if closer, ok := store.(io.Closer); ok {
			m.closers = append(m.closers, closer)
		}
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, m.Close())
		}
		m.stores[name] = store
	}
	return m, nil
}

// Close releases owned provider resources in reverse initialization order.
// Requests and background consumers must have stopped before Close is called.
func (m *SessionManager) Close() error {
	var err error
	closers := m.closers
	m.closers = nil
	for i := len(closers) - 1; i >= 0; i-- {
		err = errors.Join(err, closers[i].Close())
	}
	return err
}

// Get returns the request-cached session or loads it from the selected store.
// The store supplies a fresh session on a miss. Failed loads are never cached.
func Get(r *http.Request, name string) (*Session, error) {
	if r == nil {
		return nil, ErrRequestNotSpecified
	}
	if cached := getCachedSession(r, name); cached != nil {
		return cached, nil
	}

	store, err := GetSessionManager(r).Store(name)
	if err != nil {
		return nil, err
	}
	s, err := store.Get(r, name)
	if err != nil {
		return nil, err
	}
	if !usableSession(s, name) {
		return nil, errors.New("session store Get returned an incomplete session")
	}
	return s, setCachedSession(r, s)
}

// New asks the selected provider for an unsaved session with a new ID and caches it.
// It replaces the request-local session of the same name but does not revoke the old one.
func New(r *http.Request, name string) (*Session, error) {
	if r == nil {
		return nil, ErrRequestNotSpecified
	}
	store, err := GetSessionManager(r).Store(name)
	if err != nil {
		return nil, err
	}
	s, err := createSession(r, store, name)
	if err != nil {
		return nil, err
	}
	return s, setCachedSession(r, s)
}

func createSession(r *http.Request, store SessionStore, name string) (*Session, error) {
	session, err := store.New(r, name)
	if err != nil {
		return nil, err
	}
	if !usableSession(session, name) {
		return nil, ErrSessionCouldNotBeCreated
	}
	return session, nil
}

func usableSession(s *Session, name string) bool {
	return s != nil && s.Name == name && s.ID != "" && s.Data != nil && !reflectutil.IsNil(s.Store)
}

// Store returns the provider selected for a session name, falling back to "default".
// Callers borrow the store and must not close it.
func (m *SessionManager) Store(sessionName string) (SessionStore, error) {
	if m == nil {
		return nil, ErrSessionManagerNotFound
	}
	storeType, ok := m.Types[sessionName]
	if !ok {
		// the session type isn't explicitly defined so check for a default configuration
		if storeType, ok = m.Types[defaultStore]; !ok {
			return nil, hs_errors.WithCause(ErrSessionStoreNotFound, fmt.Errorf("session name: %s", sessionName))
		}
	}

	store := m.stores[strings.ToLower(storeType)]
	if store == nil {
		return nil, hs_errors.WithCause(ErrSessionStoreNotFound, fmt.Errorf("store type: %s", storeType))
	}

	return store, nil
}

// AddSessionManagerToRequestContext returns a copy of r with s in its context.
func AddSessionManagerToRequestContext(r *http.Request, s *SessionManager) *http.Request {
	ctx := r.Context()
	ctx = context.WithValue(ctx, SessionContextKey, s)
	return r.WithContext(ctx)
}
