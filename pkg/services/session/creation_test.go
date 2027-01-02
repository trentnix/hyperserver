package session

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type creationStore struct {
	SessionStore
	loaded *Session
	create func(*http.Request, string) (*Session, error)
	end    func() error
}

func (s *creationStore) Get(*http.Request, string) (*Session, error) { return s.loaded, nil }

func (s *creationStore) New(r *http.Request, name string) (*Session, error)     { return s.create(r, name) }
func (s *creationStore) End(http.ResponseWriter, *http.Request, *Session) error { return s.end() }

func TestNewDelegatesToStore(t *testing.T) {
	failure := errors.New("creation failed")
	for _, outcome := range []string{"success", "error", "nil"} {
		t.Run(outcome, func(t *testing.T) {
			store := &creationStore{}
			manager := &SessionManager{Types: map[string]string{"default": "custom"}, stores: map[string]SessionStore{"custom": store}}
			r := AddSessionManagerToRequestContext(httptest.NewRequest("GET", "/", nil), manager)
			old := NewSession(store, "session")
			if err := setCachedSession(r, old); err != nil {
				t.Fatal(err)
			}
			next := NewSession(store, "session")
			next.Data["provider-default"] = true
			calls := 0
			store.create = func(got *http.Request, name string) (*Session, error) {
				calls++
				if got != r || name != "session" {
					t.Fatal("creation lost request or name")
				}
				if outcome == "error" {
					return next, failure
				}
				if outcome == "nil" {
					return nil, nil
				}
				return next, nil
			}
			got, err := New(r, "session")
			if calls != 1 {
				t.Fatal("store.New was not called exactly once")
			}
			if outcome == "success" {
				if err != nil || got != next || getCachedSession(r, "session") != next {
					t.Fatal("provider result was not cached", err)
				}
			} else {
				if err == nil || got != nil || getCachedSession(r, "session") != old {
					t.Fatal("failed creation replaced the cached session", err)
				}
				if outcome == "error" && !errors.Is(err, failure) {
					t.Fatal("lost provider error", err)
				}
			}
		})
	}
}

func TestGetRejectsIncompleteSessionsWithoutCreatingReplacements(t *testing.T) {
	store := &creationStore{create: func(*http.Request, string) (*Session, error) {
		t.Fatal("Get called New after an invalid store result")
		return nil, nil
	}}
	manager := &SessionManager{Types: map[string]string{"default": "custom"}, stores: map[string]SessionStore{"custom": store}}
	for _, tc := range []struct {
		name   string
		loaded *Session
	}{
		{"nil session", nil},
		{"wrong name", NewSession(store, "other")},
		{"missing ID", &Session{Name: "session", Data: map[string]any{}, Store: store}},
		{"nil data", &Session{Name: "session", ID: "id", Store: store}},
		{"nil store", NewSession((*creationStore)(nil), "session")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store.loaded = tc.loaded
			r := AddSessionManagerToRequestContext(httptest.NewRequest("GET", "/", nil), manager)
			got, err := Get(r, "session")
			if got != nil || err == nil || errors.Is(err, ErrSessionInvalid) || errors.Is(err, ErrInvalidToken) {
				t.Fatalf("Get = %v, %v, want a provider failure", got, err)
			}
			if getCachedSession(r, "session") != nil || getCachedSession(r, "other") != nil {
				t.Fatal("cached an incomplete session")
			}
		})
	}
}

type rotationStore struct {
	SessionStore
	next *Session
}

func (s *rotationStore) Rotate(http.ResponseWriter, *http.Request, *Session, map[string]any) (*Session, error) {
	return s.next, nil
}

func TestRotateRejectsInvalidReplacement(t *testing.T) {
	store := &rotationStore{}
	current := NewSession(store, "session")
	current.Data["key"] = "original"
	id := current.ID
	for _, tc := range []struct {
		name string
		next *Session
	}{
		{"nil", nil},
		{"wrong name", &Session{Name: "other", ID: "new", Store: store, Data: map[string]any{}}},
		{"missing ID", &Session{Name: "session", Store: store, Data: map[string]any{}}},
		{"nil store", &Session{Name: "session", ID: "new", Data: map[string]any{}}},
		{"nil data", &Session{Name: "session", ID: "new", Store: store}},
		{"unchanged ID", &Session{Name: "session", ID: id, Store: store, Data: map[string]any{}}},
		{"unsaved", NewSession(store, "session")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			store.next = tc.next
			if err := current.Rotate(httptest.NewRecorder(), r, nil); err == nil {
				t.Fatal("accepted invalid replacement")
			}
			if current.ID != id || current.Data["key"] != "original" || getCachedSession(r, "session") != nil || getCachedSession(r, "other") != nil {
				t.Fatal("failed rotation changed the session or request cache")
			}
		})
	}
}

func TestEndCreatesReplacementBeforeRevocation(t *testing.T) {
	failure := errors.New("provider failure")
	for _, outcome := range []string{"success", "creation error", "nil replacement", "revocation error"} {
		t.Run(outcome, func(t *testing.T) {
			store := &creationStore{}
			r := httptest.NewRequest("GET", "/", nil)
			current := NewSession(store, "session")
			current.Data["secret"] = "old"
			oldID, oldData := current.ID, current.Data
			if err := setCachedSession(r, current); err != nil {
				t.Fatal(err)
			}
			next := NewSession(store, "session")
			next.Data["provider-default"] = true
			created, ended := false, false
			store.create = func(got *http.Request, name string) (*Session, error) {
				created = true
				if got != r || name != "session" {
					t.Fatal("wrong replacement inputs")
				}
				if outcome == "creation error" {
					return nil, failure
				}
				if outcome == "nil replacement" {
					return nil, nil
				}
				return next, nil
			}
			store.end = func() error {
				if !created {
					t.Fatal("revoked before creating replacement")
				}
				ended = true
				if outcome == "revocation error" {
					return failure
				}
				return nil
			}
			err := current.End(httptest.NewRecorder(), r)
			if outcome == "success" {
				if err != nil || !ended || current.ID != next.ID || current.Data["provider-default"] != true || len(oldData) != 0 {
					t.Fatal("replacement was not published", err)
				}
			} else {
				if err == nil || current.ID != oldID || oldData["secret"] != "old" {
					t.Fatal("failure changed the session", err)
				}
				if ended != (outcome == "revocation error") {
					t.Fatal("creation failure attempted revocation")
				}
			}
			if getCachedSession(r, "session") != current {
				t.Fatal("lost cached session")
			}
		})
	}
}
