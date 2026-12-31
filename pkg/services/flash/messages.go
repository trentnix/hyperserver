// Package flash stores categorized flash messages, notifications, and browser
// console messages in sessions. Its HTTP helpers require session management in
// the request context. Get helpers remove messages immediately. LoadNotifications
// defers removal until rendering succeeds. HEAD requests do not retrieve messages.
// SQLite retains empty message sessions until expiration so overlapping requests
// can keep using the same cookie. Cookie-only stores expire empty sessions.
package flash

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/trentnix/hyperserver/pkg/components/messages"
	hs_errors "github.com/trentnix/hyperserver/pkg/errors"
	"github.com/trentnix/hyperserver/pkg/services/session"
)

type (
	// SessionKey names a session used for messages.
	SessionKey string
)

const (
	messagesSession SessionKey = "hs-message-session"
)

// String returns the underlying string value.
func (s SessionKey) String() string {
	return string(s)
}

// ValidateSessionManager checks that flash messages have a selected store.
// Call during startup. It does not read or write session data.
func ValidateSessionManager(manager *session.SessionManager) error {
	if _, err := manager.Store(messagesSession.String()); err != nil {
		return fmt.Errorf("flash messages require session %q: %w", messagesSession, err)
	}
	return nil
}

// All categories share one session, so every writer must use the same
// atomic update when available.
type storedMessageUpdater interface {
	UpdateExisting(context.Context, *session.Session, func(*session.Session) (bool, error)) error
}

type queuedMessage struct {
	messages.SessionMessage
	// Distinguish a later identical notification from one already consumed.
	ID string `json:"id,omitempty"`
}

// updateCategory applies a change to the latest queue. New sessions and
// cookie stores have only the request's copy.
func updateCategory(w http.ResponseWriter, r *http.Request, s *session.Session, category string, change func([]queuedMessage) []queuedMessage) error {
	edit := func(current *session.Session) (bool, error) {
		var queue []queuedMessage
		if err := current.DecodeValue(category, &queue); err != nil {
			return false, hs_errors.WithCause(ErrRetrievingContentMessages, err)
		}
		next := change(queue)
		// Flash operations only append or remove entries.
		if len(next) == len(queue) {
			return false, nil
		}
		if len(next) == 0 {
			delete(current.Data, category)
		} else {
			current.Data[category] = next
		}
		return true, nil
	}
	if store, ok := s.Store.(storedMessageUpdater); ok && !s.IsNew {
		return store.UpdateExisting(r.Context(), s, edit)
	}

	stored, exists := s.Data[category]
	if changed, err := edit(s); err != nil || !changed {
		return err
	}
	var err error
	if len(s.Data) == 0 {
		err = s.End(w, r)
	} else {
		err = s.Save(w, r)
	}
	if err != nil {
		if exists {
			s.Data[category] = stored
		} else {
			delete(s.Data, category)
		}
	}
	return err
}

// addMessage creates a Message (using the message and messageType values) and adds it to the
// specified category in the messages session
func addMessage(w http.ResponseWriter, r *http.Request, message string, messageType string, category string) error {
	s, err := session.Get(r, messagesSession.String())
	if errors.Is(err, session.ErrInvalidToken) {
		s, err = session.New(r, messagesSession.String())
	}
	if err != nil {
		return hs_errors.WithCause(ErrRetrievingContentMessages, err)
	}

	m := queuedMessage{SessionMessage: messages.SessionMessage{Message: message, Type: messageType}}
	if _, ok := s.Store.(storedMessageUpdater); ok {
		m.ID = rand.Text()
	}
	err = updateCategory(w, r, s, category, func(queue []queuedMessage) []queuedMessage {
		return append(queue, m)
	})
	if err != nil {
		return hs_errors.WithCause(ErrSavingContentMessages, err)
	}

	return nil
}

// getMessages retrieves (and removes) the Messages from the specified category from the
// Messages session.
func getMessages(w http.ResponseWriter, r *http.Request, category string) ([]messages.SessionMessage, error) {
	msgs, acknowledge, err := loadMessages(r, category)
	if err != nil {
		return nil, err
	}
	if acknowledge != nil {
		if err := acknowledge(w); err != nil {
			return nil, err
		}
	}
	return msgs, nil
}

// loadMessages returns a snapshot and a request-local removal operation.
func loadMessages(r *http.Request, category string) ([]messages.SessionMessage, func(http.ResponseWriter) error, error) {
	return loadMessagesOfType(r, category, "")
}

// An empty messageType selects every message. Other types remain queued.
func loadMessagesOfType(r *http.Request, category, messageType string) ([]messages.SessionMessage, func(http.ResponseWriter) error, error) {
	if r.Method == http.MethodHead {
		return nil, nil, nil
	}
	s, err := session.Get(r, messagesSession.String())
	if errors.Is(err, session.ErrInvalidToken) {
		// Discard invalid cookies only after successful rendering. A message
		// added before acknowledgment replaces the cookie and must survive.
		acknowledged := false
		return nil, func(w http.ResponseWriter) error {
			if acknowledged {
				return nil
			}
			_, err := session.Get(r, messagesSession.String())
			if errors.Is(err, session.ErrInvalidToken) {
				session.ExpireCookie(w, r, messagesSession.String())
			} else if err != nil {
				return hs_errors.WithCause(ErrRetrievingContentMessages, err)
			}
			acknowledged = true
			return nil
		}, nil
	}
	if err != nil {
		return nil, nil, hs_errors.WithCause(ErrRetrievingContentMessages, err)
	}

	if _, exists := s.Data[category]; !exists {
		return nil, nil, nil
	}
	var contentMessages []queuedMessage
	if err := s.DecodeValue(category, &contentMessages); err != nil {
		return nil, nil, hs_errors.WithCause(ErrRetrievingContentMessages, err)
	}

	selected, removals := selectMessages(contentMessages, messageType)
	if len(selected) == 0 {
		return nil, nil, nil
	}

	acknowledged := false
	acknowledge := func(w http.ResponseWriter) error {
		if acknowledged {
			return nil
		}
		if err := validateLocalQueue(s, category, contentMessages); err != nil {
			return hs_errors.WithCause(ErrDeletingContentMessages, err)
		}
		err := updateCategory(w, r, s, category, removals.apply)
		if errors.Is(err, session.ErrSessionGone) {
			_, err = session.New(r, s.Name)
		}
		if err != nil {
			return hs_errors.WithCause(ErrDeletingContentMessages, err)
		}
		acknowledged = true
		return nil
	}
	return selected, acknowledge, nil
}

// Counts distinguish repeated cookie and legacy messages. New SQLite entries
// include a unique ID, so an identical later notification has a different key.
type messageRemovals map[queuedMessage]int

func selectMessages(queue []queuedMessage, messageType string) ([]messages.SessionMessage, messageRemovals) {
	var selected []messages.SessionMessage
	remove := make(messageRemovals)
	for _, msg := range queue {
		if messageType == "" || msg.Type == messageType {
			selected = append(selected, msg.SessionMessage)
			remove[msg]++
		}
	}
	return selected, remove
}

func (removals messageRemovals) apply(queue []queuedMessage) []queuedMessage {
	remaining := maps.Clone(removals) // A failed write can be retried.
	return slices.DeleteFunc(queue, func(msg queuedMessage) bool {
		if remaining[msg] == 0 {
			return false
		}
		remaining[msg]--
		return true
	})
}

func validateLocalQueue(s *session.Session, category string, loaded []queuedMessage) error {
	var local []queuedMessage
	if err := s.DecodeValue(category, &local); err != nil {
		return err
	}
	if _, atomic := s.Store.(storedMessageUpdater); !atomic {
		// Cookie updates can only append to the loaded snapshot.
		if len(local) < len(loaded) || !slices.Equal(local[:len(loaded)], loaded) {
			return errors.New("messages changed before acknowledgment")
		}
		return nil
	}

	// A stored update can refresh the local queue after another request
	// consumed messages. Only legacy entries must come from the snapshot.
	for _, msg := range local {
		if msg.ID != "" {
			continue
		}
		i := slices.Index(loaded, msg)
		if i < 0 {
			return errors.New("unexpected legacy message before acknowledgment")
		}
		loaded = loaded[i+1:]
	}
	return nil
}
