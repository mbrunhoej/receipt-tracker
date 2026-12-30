package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"common/authentication"
)

const (
	activeToken     = `{"active":true,"id":"7"}`
	unauthenticated = `{"error":"Unauthenticated"}`
	internalFailure = `{"error":"Internal server error."}`
	// Nothing listens on port 1. The port of a closed test server could be reused by another test.
	unreachableURL = "http://127.0.0.1:1"
)

// fakeGateway answers introspection requests and records them.
type fakeGateway struct {
	*httptest.Server
	mu       sync.Mutex
	status   int
	body     string
	requests []string
}

func newGateway(t *testing.T, status int, body string) *fakeGateway {
	t.Helper()
	gateway := &fakeGateway{status: status, body: body}
	gateway.Server = httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			gateway.mu.Lock()
			defer gateway.mu.Unlock()
			gateway.requests = append(gateway.requests,
				r.Method+" "+r.RequestURI+" "+r.Header.Get("Authorization"))
			w.WriteHeader(gateway.status)
			_, _ = io.WriteString(w, gateway.body)
		}))
	t.Cleanup(gateway.Close)
	return gateway
}

func (g *fakeGateway) received() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.requests...)
}

// protectedRequests returns a valid request without credentials for every route that needs a token.
func protectedRequests() map[string]*http.Request {
	return map[string]*http.Request{
		"get settings": get("/settings"),
		"put settings": putSettingsForm(settingsForm("6", "60")),
	}
}

func sendThrough(
	store settingsStore, gatewayURL string, request *http.Request,
) *httptest.ResponseRecorder {
	return sendWith(store, authentication.NewIntrospector(gatewayURL), request)
}

// ST10, ST11
func TestNoCredentials(t *testing.T) {
	t.Parallel()
	for _, authorization := range []string{"", "Basic abc", "Bearer ", "Bearer"} {
		for name, request := range protectedRequests() {
			t.Run(name+" with "+authorization, func(t *testing.T) {
				t.Parallel()
				if authorization != "" {
					request.Header.Set("Authorization", authorization)
				}
				gateway := newGateway(t, http.StatusOK, activeToken)
				store := newStore()
				response := sendThrough(store, gateway.URL, request)
				assertJSON(t, response, http.StatusUnauthorized, `{"detail":"Not authenticated"}`)
				if got := response.Header().Get("WWW-Authenticate"); got != "Bearer" {
					t.Errorf("WWW-Authenticate = %q, want Bearer", got)
				}
				if got := gateway.received(); len(got) != 0 {
					t.Errorf("introspection was called: %q", got)
				}
				assertStoreUnused(t, store)
			})
		}
	}
}

// Shared behaviour
func TestIntrospectionResults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		status       int
		body         string
		wantedStatus int
		want         string
	}{
		{"rejected", 401, `{"detail":"no"}`, http.StatusUnauthorized, unauthenticated},
		{"inactive", 200, `{"active":false,"id":"7"}`, http.StatusUnauthorized, unauthenticated},
		{"no active field", 200, `{"id":"7"}`, http.StatusUnauthorized, unauthenticated},
		{"status 500", 500, "upstream text", http.StatusInternalServerError, internalFailure},
		{"not JSON", 200, "upstream text", http.StatusInternalServerError, internalFailure},
		{"no id", 200, `{"active":true}`, http.StatusInternalServerError, internalFailure},
		{"null id", 200, `{"active":true,"id":null}`, http.StatusInternalServerError, internalFailure},
		{"empty id", 200, `{"active":true,"id":""}`, http.StatusInternalServerError, internalFailure},
	}
	for _, test := range tests {
		for name, request := range protectedRequests() {
			t.Run(test.name+" on "+name, func(t *testing.T) {
				t.Parallel()
				gateway := newGateway(t, test.status, test.body)
				store := newStore()
				response := sendThrough(store, gateway.URL, authorized(request))
				// The exact body also proves that nothing about the gateway leaks.
				assertJSON(t, response, test.wantedStatus, test.want)
				if got := gateway.received(); len(got) != 1 {
					t.Errorf("introspection calls = %d, want 1", len(got))
				}
				assertStoreUnused(t, store)
			})
		}
	}
}

// Shared behaviour
func TestIntrospectionUnreachable(t *testing.T) {
	t.Parallel()
	for name, request := range protectedRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			response := sendThrough(store, unreachableURL, authorized(request))
			assertJSON(t, response, http.StatusInternalServerError, internalFailure)
			assertStoreUnused(t, store)
		})
	}
}

// hangingTransport never answers, and records how long the caller is willing to wait.
type hangingTransport struct {
	left time.Duration
}

func (h *hangingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	h.left = timeLeft(request.Context())
	<-request.Context().Done()
	return nil, request.Context().Err()
}

// timeLeft returns -1 if the context has no deadline.
func timeLeft(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return -1
	}
	return time.Until(deadline)
}

// Shared behaviour: synctest's fake clock makes the real timeout pass at once.
func TestIntrospectionHangs(t *testing.T) {
	t.Parallel()
	for name, request := range protectedRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				transport := &hangingTransport{}
				tokens := authentication.NewIntrospector("http://gateway.invalid")
				tokens.Client.Transport = transport
				store := newStore()
				started := time.Now()
				response := sendWith(store, tokens, authorized(request))
				if waited := time.Since(started); waited > requestTimeout {
					t.Errorf("the client waited %v, want at most %v", waited, requestTimeout)
				}
				assertJSON(t, response, http.StatusInternalServerError, internalFailure)
				if transport.left <= 0 || transport.left > requestTimeout {
					t.Errorf("time left = %v, want between 0 and %v", transport.left, requestTimeout)
				}
				assertStoreUnused(t, store)
			})
		})
	}
}

// Shared behaviour: replaces the default logger, so it must not run in parallel.
func TestLogsHaveNoToken(t *testing.T) {
	logs := captureLogs(t)
	const token = "very-secret-token"
	accepted := newGateway(t, http.StatusOK, activeToken)
	rejected := newGateway(t, http.StatusUnauthorized, "")
	failing := newGateway(t, http.StatusInternalServerError, "")
	broken := newStore()
	broken.err = errStore

	for _, scenario := range []struct {
		gatewayURL string
		store      *fakeStore
	}{
		{accepted.URL, newStore()},
		{rejected.URL, newStore()},
		{failing.URL, newStore()},
		{unreachableURL, newStore()},
		{accepted.URL, broken},
		{accepted.URL, &fakeStore{}}, // No setting is stored.
	} {
		for _, request := range storeRequests() {
			request.Header.Set("Authorization", "Bearer "+token)
			sendThrough(scenario.store, scenario.gatewayURL, request)
		}
	}

	for _, message := range []string{
		"Settings saved", "Validating a token failed", "Saving a user's settings failed",
		"Reading a user's settings failed", "Reading the system settings failed",
		"A stored setting cannot be used",
	} {
		if !strings.Contains(logs.String(), message) {
			t.Fatalf("%q was not logged", message)
		}
	}
	if strings.Contains(logs.String(), token) {
		t.Error("the logs contain the token")
	}
}
