package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"common/authentication"
	"receipt-manager/src/db"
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

func (g *fakeGateway) answer(status int, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status, g.body = status, body
}

func (g *fakeGateway) received() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.requests...)
}

// protectedRequests returns a valid request without credentials for every receipt route.
func protectedRequests() map[string]*http.Request {
	return map[string]*http.Request{
		"list":   get("/receipts"),
		"count":  get("/receipt/count"),
		"insert": postForm("name=Kettle"),
		"get":    get("/receipt/1"),
		"attach": attachRequest("1", "file_id=9"),
		"update": updateRequest("/receipt/1", "name=Kettle"), // ED18
		"remove": removeRequest("1", "9"),                    // ED18
		"rename": renameRequest("1", "9", "kettle.pdf"),      // Rename TC10
	}
}

func withAuthorization(request *http.Request, value string) *http.Request {
	request.Header.Set("Authorization", value)
	return request
}

// sendThrough uses the gateway for both introspection and file-vault, so that the requests it
// received also show whether file-vault was called.
func sendThrough(
	store receiptStore, gatewayURL string, request *http.Request,
) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	newTestAPIWithFiles(store, authentication.NewIntrospector(gatewayURL), newFileVault(gatewayURL)).
		ServeHTTP(recorder, request)
	return recorder
}

// TC1, TC3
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
				store := &fakeStore{}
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

func TestIntrospectionResults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		status       int
		body         string
		wantedStatus int
		want         string
	}{
		// TC2
		{"rejected", 401, `{"detail":"no"}`, http.StatusUnauthorized, unauthenticated},
		{"inactive", 200, `{"active":false,"id":"7"}`, http.StatusUnauthorized, unauthenticated},
		{"no active field", 200, `{"id":"7"}`, http.StatusUnauthorized, unauthenticated},
		// TC5
		{"status 500", 500, "upstream text", http.StatusInternalServerError, internalFailure},
		{"not JSON", 200, "upstream text", http.StatusInternalServerError, internalFailure},
		// TC6
		{"no id", 200, `{"active":true}`, http.StatusInternalServerError, internalFailure},
		{"null id", 200, `{"active":true,"id":null}`, http.StatusInternalServerError, internalFailure},
		{"empty id", 200, `{"active":true,"id":""}`, http.StatusInternalServerError, internalFailure},
	}
	for _, test := range tests {
		for name, request := range protectedRequests() {
			t.Run(test.name+" on "+name, func(t *testing.T) {
				t.Parallel()
				gateway := newGateway(t, test.status, test.body)
				store := &fakeStore{}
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

// TC5
func TestIntrospectionUnreachable(t *testing.T) {
	t.Parallel()
	for name, request := range protectedRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := sendThrough(store, unreachableURL, authorized(request))
			assertJSON(t, response, http.StatusInternalServerError, internalFailure)
			assertStoreUnused(t, store)
		})
	}
}

// TC4
func TestIntrospectionRequest(t *testing.T) {
	t.Parallel()
	for _, authorization := range []string{"Bearer tok-1", "bearer tok-1"} {
		t.Run(authorization, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusOK, activeToken)
			store := &fakeStore{}
			request := withAuthorization(get("/receipts"), authorization)
			response := sendThrough(store, gateway.URL, request)
			assertJSON(t, response, http.StatusOK, `{"status":"success","receipts":[]}`)
			want := []string{"POST /authorization-server/introspect Bearer tok-1"}
			if got := gateway.received(); !reflect.DeepEqual(got, want) {
				t.Errorf("introspection requests = %q, want %q", got, want)
			}
			if !reflect.DeepEqual(store.owners, []string{"7"}) {
				t.Errorf("owners = %q, want only 7", store.owners)
			}
		})
	}
}

// TC7
func TestTokenIsNotCached(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusOK, activeToken)
	store := &fakeStore{}
	handler := newTestAPI(store, authentication.NewIntrospector(gateway.URL))
	for _, want := range []int{http.StatusOK, http.StatusUnauthorized} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, authorized(get("/receipts")))
		if recorder.Code != want {
			t.Errorf("status = %d, want %d", recorder.Code, want)
		}
		gateway.answer(http.StatusUnauthorized, "")
	}
	if store.calls() != 1 {
		t.Errorf("store calls = %d, want 1", store.calls())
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

// TC8: synctest's fake clock makes the real timeout pass at once.
func TestIntrospectionHangs(t *testing.T) {
	t.Parallel()
	for name, request := range protectedRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				transport := &hangingTransport{}
				tokens := authentication.NewIntrospector("http://gateway.invalid")
				tokens.Client.Transport = transport
				store := &fakeStore{}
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

// TC28
func TestRejectedTokenBeforeValidation(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"invalid date": "name=Kettle&purchaseDate=abc",
		"missing name": "boughtAt=Shop",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusUnauthorized, "")
			store := &fakeStore{}
			response := sendThrough(store, gateway.URL, authorized(postForm(body)))
			assertJSON(t, response, http.StatusUnauthorized, unauthenticated)
			assertStoreUnused(t, store)
		})
	}
}

// TC34: replaces the default logger, so it must not run in parallel.
func TestLogsHaveNoToken(t *testing.T) {
	logs := captureLogs(t)
	const token = "very-secret-token"
	accepted := newGateway(t, http.StatusOK, activeToken)
	rejected := newGateway(t, http.StatusUnauthorized, "")
	failing := newGateway(t, http.StatusInternalServerError, "")

	for _, scenario := range []struct {
		gatewayURL string
		store      *fakeStore
	}{
		{accepted.URL, &fakeStore{}},
		{rejected.URL, &fakeStore{}},
		{failing.URL, &fakeStore{}},
		{unreachableURL, &fakeStore{}},
		{accepted.URL, &fakeStore{err: errStore}},
	} {
		for _, request := range protectedRequests() {
			request.Header.Set("Authorization", "Bearer "+token)
			sendThrough(scenario.store, scenario.gatewayURL, request)
		}
	}
	// Here the token is accepted, so that attaching gets as far as file-vault and the store.
	receipts := func() []db.Receipt { return []db.Receipt{ownedReceipt(1, "7", "Kettle")} }
	for _, scenario := range []struct {
		files userFiles
		store *fakeStore
	}{
		{everyFile{}, &fakeStore{receipts: receipts()}},
		{everyFile{}, &fakeStore{err: errStore}},
		{newFileVault(rejected.URL), &fakeStore{receipts: receipts()}},
		{newFileVault(failing.URL), &fakeStore{receipts: receipts()}},
		{newFileVault(unreachableURL), &fakeStore{receipts: receipts()}},
	} {
		request := withAuthorization(attachRequest("1", "file_id=9"), "Bearer "+token)
		newTestAPIWithFiles(scenario.store, acceptAll{}, scenario.files).
			ServeHTTP(httptest.NewRecorder(), request)
	}

	for _, message := range []string{
		"Receipt created", "Validating a token failed", "Inserting a receipt failed",
		"File attached", "Looking up a file failed", "Attaching a file failed",
	} {
		if !strings.Contains(logs.String(), message) {
			t.Fatalf("%q was not logged", message)
		}
	}
	if strings.Contains(logs.String(), token) {
		t.Error("the logs contain the token")
	}
}
