package flash

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/trentnix/hyperserver/pkg/services/session"
	"github.com/trentnix/hyperserver/pkg/services/session/cookie"
	"github.com/trentnix/hyperserver/pkg/services/session/sqlite"
)

type validationStore struct{ session.SessionStore }

func TestValidateSessionManager(t *testing.T) {
	for _, tc := range []struct {
		name  string
		types map[string]string
		valid bool
	}{
		{"no manager", nil, false},
		{"missing selection", map[string]string{}, false},
		{"named selection", map[string]string{messagesSession.String(): "test"}, true},
		{"default selection", map[string]string{"default": "test"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var manager *session.SessionManager
			if tc.types != nil {
				var err error
				manager, err = session.NewSessionManager(t.Context(), tc.types, map[string]session.StoreFactory{
					"test": func(context.Context) (session.SessionStore, error) { return validationStore{}, nil },
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { manager.Close() })
			}

			err := ValidateSessionManager(manager)
			if (err == nil) != tc.valid {
				t.Fatalf("validation error = %v, valid = %t", err, tc.valid)
			}
			if !tc.valid {
				if !errors.Is(err, session.ErrSessionManagerNotFound) && !errors.Is(err, session.ErrSessionStoreNotFound) {
					t.Fatalf("validation lost the session error: %v", err)
				}
			}
		})
	}
}

func messageRequests(t *testing.T) func([]*http.Cookie) *http.Request {
	return messageStoreRequests(t, "cookieStore")
}

func messageStoreRequests(t *testing.T, provider string) func([]*http.Cookie) *http.Request {
	t.Helper()
	manager, err := session.NewSessionManager(t.Context(), map[string]string{"default": provider}, map[string]session.StoreFactory{
		"cookieStore": func(context.Context) (session.SessionStore, error) {
			return cookie.NewCookieStore(cookie.Options{
				SigningKey: "message-test-key0000000000000000", TokenLifetime: time.Hour, CookieLifetime: time.Hour,
			})
		},
		"sqliteStore": func(ctx context.Context) (session.SessionStore, error) {
			return sqlite.NewSQLiteStore(ctx, sqlite.Options{
				Connection: filepath.Join(t.TempDir(), "messages.db"), Table: "messages",
				SigningKey: "message-test-key0000000000000000", TokenLifetime: time.Hour, CookieLifetime: time.Hour,
			})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { manager.Close() })
	return func(cookies []*http.Cookie) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		return session.AddSessionManagerToRequestContext(r, manager)
	}
}

// A response can leave the existing cookie alone or replace it several times.
func messageCookies(previous []*http.Cookie, w *httptest.ResponseRecorder) []*http.Cookie {
	cookies := w.Result().Cookies()
	if len(cookies) == 0 {
		return previous
	}
	last := cookies[len(cookies)-1:]
	if last[0].MaxAge < 0 {
		return nil
	}
	return last
}

func TestMessageCategoriesAreConsumedAcrossRequests(t *testing.T) {
	for _, provider := range []string{"cookieStore", "sqliteStore"} {
		t.Run(provider, func(t *testing.T) {
			request := messageStoreRequests(t, provider)
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			origin := &url.URL{Scheme: "http", Host: "example.com", Path: "/"}
			roundTrip := func(action func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				action(w, request(jar.Cookies(origin)))
				jar.SetCookies(origin, w.Result().Cookies())
				return w
			}
			for _, add := range []func(http.ResponseWriter, *http.Request) error{
				func(w http.ResponseWriter, r *http.Request) error { return AddMessage(w, r, "auth", AuthMessages) },
				func(w http.ResponseWriter, r *http.Request) error {
					return AddSuccessNotification(w, r, "notification")
				},
				func(w http.ResponseWriter, r *http.Request) error { return AddSystemInfoMessage(w, r, "console") },
			} {
				roundTrip(func(w http.ResponseWriter, r *http.Request) {
					if err := add(w, r); err != nil {
						t.Fatal(err)
					}
				})
			}
			getters := []struct {
				want string
				get  func(http.ResponseWriter, *http.Request) ([]string, error)
			}{
				{"auth", func(w http.ResponseWriter, r *http.Request) ([]string, error) {
					msgs, err := GetMessages(w, r, AuthMessages)
					var text []string
					for _, msg := range msgs {
						text = append(text, msg.Message)
					}
					return text, err
				}},
				{"notification", func(w http.ResponseWriter, r *http.Request) ([]string, error) {
					msgs, err := GetNotifications(w, r)
					var text []string
					for _, msg := range msgs {
						text = append(text, msg.Message)
					}
					return text, err
				}},
				{"console", func(w http.ResponseWriter, r *http.Request) ([]string, error) {
					msgs, err := GetSystemMessages(w, r)
					var text []string
					for _, msg := range msgs {
						text = append(text, msg.Message)
					}
					return text, err
				}},
			}
			for i, getter := range getters {
				w := roundTrip(func(w http.ResponseWriter, r *http.Request) {
					got, err := getter.get(w, r)
					if err != nil || len(got) != 1 || got[0] != getter.want {
						t.Fatalf("%s retrieval = %v, %v", getter.want, got, err)
					}
				})
				cookies := w.Result().Cookies()
				if provider == "sqliteStore" {
					if len(cookies) != 0 {
						t.Fatal("SQLite acknowledgment changed the cookie")
					}
				} else if len(cookies) != 1 || (cookies[0].MaxAge == -1) != (i == len(getters)-1) {
					t.Fatalf("wrong save/end cookie: %v", cookies)
				}
				// A fresh request must not see any already-consumed category again.
				for _, consumed := range getters[:i+1] {
					w := roundTrip(func(w http.ResponseWriter, r *http.Request) {
						got, err := consumed.get(w, r)
						if err != nil || len(got) != 0 {
							t.Fatalf("category replayed: %v, %v", got, err)
						}
					})
					if len(w.Result().Cookies()) != 0 {
						t.Fatal("missing category wrote a session cookie")
					}
				}
			}
		})
	}
}

// This wrapper hides optional store methods to exercise the Save/End fallback.
type failingMessageStore struct {
	session.SessionStore
	err         error
	saves, ends int
}

func (s *failingMessageStore) Save(w http.ResponseWriter, r *http.Request, value *session.Session) error {
	s.saves++
	if s.err != nil {
		return s.err
	}
	return s.SessionStore.Save(w, r, value)
}

func (s *failingMessageStore) End(w http.ResponseWriter, r *http.Request, value *session.Session) error {
	s.ends++
	if s.err != nil {
		return s.err
	}
	return s.SessionStore.End(w, r, value)
}

func TestFallbackMessageRemovalFailurePreservesCategoryForRetry(t *testing.T) {
	for _, provider := range []string{"cookieStore", "sqliteStore"} {
		for _, operation := range []string{"save", "end"} {
			t.Run(provider+"/"+operation, func(t *testing.T) {
				request := messageStoreRequests(t, provider)
				r, w := request(nil), httptest.NewRecorder()
				if err := AddSuccessNotification(w, r, "retained"); err != nil {
					t.Fatal(err)
				}
				if operation == "save" {
					if err := AddMessage(w, r, "other", AuthMessages); err != nil {
						t.Fatal(err)
					}
				}
				cookies := messageCookies(nil, w)
				r, w = request(cookies), httptest.NewRecorder()
				value, err := session.Get(r, messagesSession.String())
				if err != nil {
					t.Fatal(err)
				}
				before := maps.Clone(value.Data)
				failure := errors.New("storage failure")
				store := &failingMessageStore{SessionStore: value.Store, err: failure}
				value.Store = store
				got, err := GetNotifications(w, r)
				if got != nil || !errors.Is(err, failure) || !errors.Is(err, ErrDeletingContentMessages) || !reflect.DeepEqual(value.Data, before) || len(w.Result().Cookies()) != 0 {
					t.Fatalf("failed removal changed state: messages=%v, error=%v, data=%v", got, err, value.Data)
				}
				if (store.saves == 1) != (operation == "save") || (store.ends == 1) != (operation == "end") {
					t.Fatal("wrong persistence operation")
				}
				fresh, err := session.Get(request(cookies), messagesSession.String())
				if err != nil || !reflect.DeepEqual(fresh.Data, before) {
					t.Fatalf("failed removal changed stored state: %v", err)
				}
				store.err = nil
				got, err = GetNotifications(w, r)
				if err != nil || len(got) != 1 || got[0].Message != "retained" {
					t.Fatalf("retry failed: %v, %v", got, err)
				}
				if got, err := GetNotifications(httptest.NewRecorder(), request(w.Result().Cookies())); err != nil || len(got) != 0 {
					t.Fatalf("retry did not persist removal: %v, %v", got, err)
				}
			})
		}
	}
}

type rejectEmptyMessages struct {
	session.JSONSerializer
	err error
}

func (s rejectEmptyMessages) Encode(data map[string]any) ([]byte, error) {
	if len(data) == 0 {
		return nil, s.err
	}
	return s.JSONSerializer.Encode(data)
}

func TestSQLiteAcknowledgmentRetryAfterEncodeFailure(t *testing.T) {
	request := messageStoreRequests(t, "sqliteStore")
	store, err := session.GetSessionManager(request(nil)).Store(messagesSession.String())
	if err != nil {
		t.Fatal(err)
	}
	// Fail after the transaction removes the only notification, before commit.
	failure := errors.New("cannot encode empty queue")
	store.(*sqlite.SQLiteStore).Serializer = rejectEmptyMessages{err: failure}
	seed := httptest.NewRecorder()
	if err := AddErrorNotification(seed, request(nil), "same"); err != nil {
		t.Fatal(err)
	}
	cookies := seed.Result().Cookies()
	reader := request(cookies)
	queue := func(r *http.Request) []queuedMessage {
		t.Helper()
		s, err := session.Get(r, messagesSession.String())
		if err != nil {
			t.Fatal(err)
		}
		var entries []queuedMessage
		if err := s.DecodeValue(categoryNotification, &entries); err != nil {
			t.Fatal(err)
		}
		return entries
	}
	before := queue(reader)
	got, ack, err := LoadErrorNotifications(reader)
	if err != nil || len(got) != 1 || ack == nil {
		t.Fatalf("load = %v, %v", got, err)
	}
	w := httptest.NewRecorder()
	if err := ack(w); !errors.Is(err, failure) || !errors.Is(err, ErrDeletingContentMessages) || len(w.Header()) != 0 {
		t.Fatalf("failed acknowledgment = %v, headers = %v", err, w.Header())
	}
	if !reflect.DeepEqual(queue(reader), before) || !reflect.DeepEqual(queue(request(cookies)), before) {
		t.Fatal("failed acknowledgment changed local or stored messages")
	}

	// The retry now has a nonempty result. Only the newer ID should survive.
	writer := request(cookies)
	if err := AddErrorNotification(httptest.NewRecorder(), writer, "same"); err != nil {
		t.Fatal(err)
	}
	both := queue(writer)
	if len(both) != 2 || both[0].ID == both[1].ID {
		t.Fatalf("expected two distinct notifications, got %v", both)
	}
	if err := ack(w); err != nil || len(w.Header()) != 0 {
		t.Fatalf("retry = %v, headers = %v", err, w.Header())
	}
	if !reflect.DeepEqual(queue(reader), both[1:]) || !reflect.DeepEqual(queue(request(cookies)), both[1:]) {
		t.Fatal("retry did not preserve exactly the later notification")
	}
}

func TestMessagesJSONRoundTrip(t *testing.T) {
	request := messageRequests(t)
	w := httptest.NewRecorder()
	r := request(nil)
	if err := AddSuccessNotification(w, r, "first"); err != nil {
		t.Fatal(err)
	}
	// Append after deserialization, then read both messages in another request.
	r = request(w.Result().Cookies())
	w = httptest.NewRecorder()
	if err := AddErrorNotification(w, r, "second"); err != nil {
		t.Fatal(err)
	}
	r = request(w.Result().Cookies())
	w = httptest.NewRecorder()
	messages, err := GetNotifications(w, r)
	if err != nil || len(messages) != 2 || messages[0].Message != "first" || !messages[0].IsSuccess() || messages[1].Message != "second" || !messages[1].IsError() {
		t.Fatalf("notifications = %+v, %v", messages, err)
	}
	if cookies := w.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge != -1 {
		t.Fatalf("consumed message cookie not expired: %v", cookies)
	}
	if messages, err := GetNotifications(w, r); err != nil || len(messages) != 0 {
		t.Fatalf("consumed messages returned again: %+v, %v", messages, err)
	}
}

func TestMessagesRejectInvalidStoredValues(t *testing.T) {
	request := messageRequests(t)
	for _, value := range []any{"not a message array", []any{map[string]any{"message": 42}}} {
		r := request(nil)
		s, err := session.Get(r, messagesSession.String())
		if err != nil {
			t.Fatal(err)
		}
		s.Data[categoryNotification] = value
		w := httptest.NewRecorder()
		if err := AddSuccessNotification(w, r, "new"); err == nil {
			t.Fatal("malformed messages overwritten")
		}
		if _, err := GetNotifications(w, r); err == nil {
			t.Fatal("malformed messages accepted")
		}
		if len(s.Data) != 1 || len(w.Result().Cookies()) != 0 {
			t.Fatal("failed retrieval changed session")
		}
	}
}

func TestSQLiteConcurrentMessageAppends(t *testing.T) {
	request := messageStoreRequests(t, "sqliteStore")
	seed := httptest.NewRecorder()
	if err := AddMessage(seed, request(nil), "keep", AuthMessages); err != nil {
		t.Fatal(err)
	}
	cookies := seed.Result().Cookies()
	// Both writers have cached the same session before either append.
	writers := []*http.Request{request(cookies), request(cookies)}
	for _, r := range writers {
		if _, err := session.Get(r, messagesSession.String()); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, len(writers))
	for _, r := range writers {
		go func() {
			results <- AddSuccessNotification(httptest.NewRecorder(), r, "saved")
		}()
	}
	for range writers {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	got, err := GetNotifications(httptest.NewRecorder(), request(cookies))
	if err != nil || len(got) != 2 {
		t.Fatalf("concurrent notifications = %v, %v", got, err)
	}
	other, err := GetMessages(httptest.NewRecorder(), request(cookies), AuthMessages)
	if err != nil || len(other) != 1 || other[0].Message != "keep" {
		t.Fatalf("other category = %v, %v", other, err)
	}
}

func TestSQLiteAppendAfterLastAcknowledgment(t *testing.T) {
	request := messageStoreRequests(t, "sqliteStore")
	seed := httptest.NewRecorder()
	if err := AddSuccessNotification(seed, request(nil), "first"); err != nil {
		t.Fatal(err)
	}
	cookies := seed.Result().Cookies()
	writer := request(cookies)
	if _, err := session.Get(writer, messagesSession.String()); err != nil {
		t.Fatal(err)
	}
	delayed := httptest.NewRecorder()
	if got, err := GetNotifications(delayed, request(cookies)); err != nil || len(got) != 1 {
		t.Fatalf("first acknowledgment: %v, %v", got, err)
	}
	added := httptest.NewRecorder()
	if err := AddSuccessNotification(added, writer, "later"); err != nil {
		t.Fatal(err)
	}
	// The acknowledgment reaches the browser after the append.
	cookies = messageCookies(messageCookies(cookies, added), delayed)
	got, _, err := LoadNotifications(request(cookies))
	if err != nil || len(got) != 1 || got[0].Message != "later" {
		t.Fatalf("after delayed response: %v, %v", got, err)
	}
}
