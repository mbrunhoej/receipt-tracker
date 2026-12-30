package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"common/servicekey"
	"user-manager/src/db"
)

// The cases are numbered per feature. Those of the metrics are marked "Metrics TC".

const testRootPath = "/api/user-manager"

func newTestAPI(store userStore) http.Handler {
	return newAPI(configuration{rootPath: testRootPath, version: "1.2.3", serviceKey: testServiceKey}, store, unlimited())
}

// withKey adds the service key to every request.
func withKey(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(servicekey.Header, testServiceKey)
		handler.ServeHTTP(w, r)
	})
}

func storeWithAlice() *fakeStore {
	return &fakeStore{users: map[string]db.User{"alice": {ID: 7, Username: "alice", PasswordHash: testHash}}}
}

// Metrics TC1
func TestMetricsAreNotPublic(t *testing.T) {
	assertNoMetricsRoute(t, newTestAPI(storeWithAlice()), testRootPath)
}

// Metrics TC6, TC7
func TestRouteLabels(t *testing.T) {
	assertRouted(t, withKey(newTestAPI(storeWithAlice())), testRootPath, []routed{
		{"GET", "/", 200, "/"},
		{"POST", "/", 405, "/"},
		{"POST", "/user", 422, "/user"},
		{"BREW", "/user", 405, "/user"},
		{"GET", "/user/alice", 200, "/user/{user}"},
		{"HEAD", "/user/alice", 200, "/user/{user}"},
		{"GET", "/user/bob", 404, "/user/{user}"},
		{"BREW", "/user/alice", 405, "/user/{user}"},
		{"GET", "/user/alice/", 404, "unmatched"},
		{"BREW", "/nowhere", 404, "unmatched"},
	})
}

// Metrics TC5
func TestSeriesAreBounded(t *testing.T) {
	assertBounded(t, newTestAPI(storeWithAlice()),
		func(i int) *http.Request { return lookup(fmt.Sprintf("/user/user%d", i)) },
		func(i int) *http.Request { return registration(fmt.Sprintf("bad_name%d", i), testPassword) },
		func(i int) *http.Request { return get(fmt.Sprintf("/path%d//x", i)) },
		func(i int) *http.Request { return httptest.NewRequest(fmt.Sprintf("BREW%d", i), "/user", nil) })
}

// Metrics TC18
func TestConcurrentHandlers(t *testing.T) {
	assertConcurrent(t, func() http.Handler { return newTestAPI(storeWithAlice()) })
}

// Metrics TC4
func TestMetricsHoldNoCredentials(t *testing.T) {
	store := &fakeStore{users: map[string]db.User{
		"markeruser": {ID: 7, Username: "markeruser", PasswordHash: "$2b$12$markerhash"},
	}}
	handler := newTestAPI(store)
	for _, requests := range [][]*http.Request{
		{registration("markernew", "marker-password"), registration("marker_name", "marker-password"),
			registration("markernew", "marker password"), lookup("/user/markeruser?q=marker-query")},
		{lookup("/user/markeruser"), registration("markernew", "marker-password")},
	} {
		for _, request := range requests {
			handler.ServeHTTP(httptest.NewRecorder(), request)
		}
		store.err = errStore // For the second round.
	}
	assertHidden(t, "marker", store.inserted[0].PasswordHash, "postgres-internal")
}

// Metrics TC13
func TestRegistrationResults(t *testing.T) {
	for _, test := range []struct {
		name    string
		request *http.Request
		err     error
		status  int
		result  string
		hashed  bool
	}{
		{"success", registration("alice", testPassword), nil, 200, "success", true},
		{"unreadable", postRequest("/user", formType, "a=%zz"), nil, 400, "unreadable", false},
		{"missing field", registration("alice", ""), nil, 422, "missing_field", false},
		{"invalid username", registration("a", testPassword), nil, 400, "invalid_username", false},
		{"invalid password", registration("alice", "a"), nil, 400, "invalid_password", false},
		{"username taken", registration("alice", testPassword), db.ErrUserExists, 400, "username_taken", true},
		{"store failure", registration("alice", testPassword), errStore, 500, "error", true},
		{"closed", registration("alice", testPassword), nil, 403, "closed", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := scrape(t)
			store := &fakeStore{err: test.err}
			if test.result == "closed" {
				store.count = unlimited().allowed
			}
			if response := send(store, test.request); response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			before.assertCounted(t, "users_registrations_total",
				map[string]float64{`result="` + test.result + `"`: 1})
			hashes := map[string]float64{}
			if test.hashed {
				hashes[""] = 1
			}
			before.assertCounted(t, "users_password_hash_duration_seconds_count", hashes)
		})
	}
}

// Metrics TC13
func TestRejectedCredentialRules(t *testing.T) {
	tests := []struct{ username, password, rule string }{
		{"bad_name", testPassword, "username_characters"},
		{"1alice", testPassword, "username_start"},
		{"a", testPassword, "username_short"},
		{strings.Repeat("a", 15), testPassword, "username_long"},
		{"alice", "secret\xff", "password_encoding"},
		{"alice", "short", "password_short"},
		{"alice", strings.Repeat("a", 64), "password_long"},
		{"alice", "with space", "password_space"},
		{"alice", strings.Repeat("é", 37), "password_bytes"},
	}
	for _, test := range tests {
		t.Run(test.rule, func(t *testing.T) {
			before := scrape(t)
			if response := send(&fakeStore{}, registration(test.username, test.password)); response.Code != 400 {
				t.Errorf("status = %d, want 400", response.Code)
			}
			before.assertCounted(t, "users_rejected_credentials_total",
				map[string]float64{`rule="` + test.rule + `"`: 1})
		})
	}

	// A new rule must be added above, or its label would be "other" without anyone noticing.
	source, err := os.ReadFile("validation.go")
	if err != nil {
		t.Fatal(err)
	}
	rules := regexp.MustCompile(`(?m)^\s*err\w+\s*= errors\.New`).FindAll(source, -1)
	if len(rules) != len(tests) {
		t.Errorf("validation.go has %d rules, tested are %d", len(rules), len(tests))
	}
}

// Metrics TC13
func TestLookupResults(t *testing.T) {
	broken := storeWithAlice()
	broken.err = errStore
	for _, test := range []struct {
		username string
		store    *fakeStore
		result   string
	}{
		{"alice", storeWithAlice(), "found"},
		{"bob", storeWithAlice(), "not_found"},
		{"alice", broken, "error"},
	} {
		before := scrape(t)
		send(test.store, lookup("/user/"+test.username))
		before.assertCounted(t, "users_lookups_total", map[string]float64{`result="` + test.result + `"`: 1})
	}
}

// Metrics TC10
func TestLargeFormClosesTheConnection(t *testing.T) {
	server := httptest.NewServer(newTestAPI(&fakeStore{}))
	defer server.Close()
	before := scrape(t)
	response, err := http.Post(server.URL+"/user", formType, strings.NewReader("a="+strings.Repeat("a", 64<<10)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge || !response.Close {
		t.Errorf("status = %d, Connection: close = %t, want 413 and true", response.StatusCode, response.Close)
	}
	before.assertCounted(t, "users_registrations_total", map[string]float64{`result="unreadable"`: 1})
}
