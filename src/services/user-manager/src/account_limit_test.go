package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"user-manager/src/db"
)

const (
	closedBody   = `{"error":"Registration is closed."}`
	internalBody = `{"error":"Internal server error."}`
)

func newAPIWithLimit(store userStore, limit accountLimit) http.Handler {
	return newAPI(configuration{serviceKey: testServiceKey}, store, limit)
}

func serve(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// assertRefused registers and checks that it is answered so, without hashing or storing. It counts
// metrics, so a test that uses it must not run in parallel.
func assertRefused(t *testing.T, handler http.Handler, store *fakeStore, status int, body string) {
	t.Helper()
	before := scrape(t)
	inserted := len(store.inserted)
	assertJSON(t, serve(handler, registration("alice", testPassword)), status, body)
	before.assertCounted(t, hashesMetric, nil)
	if len(store.inserted) != inserted {
		t.Error("a user was stored")
	}
}

// TC70
func TestLastFreeAccount(t *testing.T) {
	store := &fakeStore{count: 2}
	handler := newAPIWithLimit(store, &fakeLimit{allowed: 3})
	assertJSON(t, serve(handler, registration("alice", testPassword)), 200, `{"result":"success"}`)
	store.count = 3
	assertRefused(t, handler, store, http.StatusForbidden, closedBody)
}

// TC71: the answer must not tell whether the name exists.
func TestClosedRegistration(t *testing.T) {
	for _, test := range []struct{ allowed, count int64 }{{3, 4}, {0, 0}} {
		for _, storeErr := range []error{nil, db.ErrUserExists} {
			store := &fakeStore{count: test.count, err: storeErr}
			handler := newAPIWithLimit(store, &fakeLimit{allowed: test.allowed})
			assertRefused(t, handler, store, http.StatusForbidden, closedBody)
		}
	}
}

// TC72
func TestUnreadableAccountLimit(t *testing.T) {
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"status 500":    {500, `{"maxAccounts":5}`},
		"missing field": {200, `{"status":"success"}`},
		"null":          {200, `{"maxAccounts":null}`},
	} {
		t.Run(name, func(t *testing.T) {
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(answer.status)
				_, _ = io.WriteString(w, answer.body)
			}))
			defer gateway.Close()
			store := &fakeStore{}
			handler := newAPIWithLimit(store, systemAccountLimit{gateway.URL})
			assertRefused(t, handler, store, http.StatusInternalServerError, internalBody)
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		store := &fakeStore{} // Nothing listens on port 1.
		handler := newAPIWithLimit(store, systemAccountLimit{"http://127.0.0.1:1"})
		assertRefused(t, handler, store, http.StatusInternalServerError, internalBody)
	})
}

// silentLimit stands for a config-store that never answers.
type silentLimit struct{}

func (silentLimit) MaxAccounts(ctx context.Context) (int64, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

// TC73
func TestAccountLimitNeverAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, begin := &fakeStore{}, time.Now()
		assertRefused(t, newAPIWithLimit(store, silentLimit{}), store, http.StatusInternalServerError, internalBody)
		if waited := time.Since(begin); waited > requestTimeout {
			t.Errorf("waited %v, want at most %v", waited, requestTimeout)
		}
	})
}

// TC74: assertJSON compares the whole body, so the cause cannot be in it.
func TestAccountsCannotBeCounted(t *testing.T) {
	store := &fakeStore{countErr: errStore}
	assertRefused(t, newAPIWithLimit(store, unlimited()), store, http.StatusInternalServerError, internalBody)
}

// TC75, with the real client
func TestAccountLimitIsReadEachTime(t *testing.T) {
	answer := `{"maxAccounts":0}`
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, answer)
	}))
	defer gateway.Close()
	store := &fakeStore{}
	handler := newAPIWithLimit(store, systemAccountLimit{gateway.URL})
	assertRefused(t, handler, store, http.StatusForbidden, closedBody)
	answer = `{"maxAccounts":5}`
	assertJSON(t, serve(handler, registration("alice", testPassword)), 200, `{"result":"success"}`)
}

// TC76
func TestClosedRegistrationIsLimitedToo(t *testing.T) {
	store, limit := &fakeStore{}, &fakeLimit{}
	handler := newAPIWithLimit(store, limit)
	for want, request := range map[int]*http.Request{
		400: registration("alice", "short"), 422: registration("alice", ""),
	} {
		if response := serve(handler, request); response.Code != want {
			t.Errorf("status = %d, want %d", response.Code, want)
		}
	}
	if limit.asked.Load() != 0 {
		t.Errorf("config-store was asked %d times for invalid forms", limit.asked.Load())
	}
	for range 10 {
		assertRefused(t, handler, store, http.StatusForbidden, closedBody)
	}
	assertRefused(t, handler, store, http.StatusTooManyRequests, tooManyBody)
	if limit.asked.Load() != 10 {
		t.Errorf("config-store was asked %d times, want 10", limit.asked.Load())
	}
}

// TC77
func TestLookupWhenRegistrationIsClosed(t *testing.T) {
	response := serve(newAPIWithLimit(storeWithAlice(), &fakeLimit{}), lookup("/user/alice"))
	assertJSON(t, response, 200, `{"id":7,"username":"alice","password_hash":"`+testHash+`"}`)
}

// growingStore takes a while to insert, and only then counts the new account.
type growingStore struct {
	*fakeStore
	takes time.Duration
}

func (s growingStore) InsertUser(ctx context.Context, username, passwordHash string) error {
	time.Sleep(s.takes)
	if err := s.fakeStore.InsertUser(ctx, username, passwordHash); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count++
	return nil
}

// TC99. It goes through newAPI, so it also tests how many may register at a time.
func TestSimultaneousRegistrationsForTheLastPlace(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		takes   time.Duration
		refusal int
	}{
		{"others see the new count", time.Second, http.StatusForbidden},
		{"others give up waiting", hashWait + time.Second, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				store := &fakeStore{count: 2}
				handler := newAPIWithLimit(growingStore{store, test.takes}, &fakeLimit{allowed: 3})
				codes := make(chan int, 10)
				for i := range cap(codes) {
					request := from(fmt.Sprintf("203.0.113.%d", i), registration(fmt.Sprintf("alice%d", i), testPassword))
					go func() { codes <- serve(handler, request).Code }()
				}
				counts := map[int]int{}
				for range cap(codes) {
					counts[<-codes]++
				}
				if store.count < 3 || store.count > 3+maxHashes-1 {
					t.Errorf("accounts = %d, want 3, or at most %d", store.count, 3+maxHashes-1)
				}
				stored := len(store.inserted)
				if counts[http.StatusOK] != stored || counts[test.refusal] != cap(codes)-stored {
					t.Errorf("answers by status = %v with %d stored, want %d for the others",
						counts, stored, test.refusal)
				}
			})
		})
	}
}

// TC99
func TestBusyWhileRegistrationIsClosed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		limit := &fakeLimit{}
		a := newLimitedAPI(&fakeStore{}, 0)
		a.limit = limit
		for range maxHashes {
			if err := a.hashes.Enter(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		assertJSON(t, register(a, registration("alice", testPassword)), http.StatusServiceUnavailable,
			`{"error":"The server is busy. Try again in a moment."}`)
		if limit.asked.Load() != 0 {
			t.Errorf("config-store was asked %d times while busy", limit.asked.Load())
		}
		a.hashes.Leave()
		// Twice, because a refusal must give its place back.
		for range 2 {
			assertJSON(t, register(a, registration("alice", testPassword)), http.StatusForbidden, closedBody)
		}
	})
}
