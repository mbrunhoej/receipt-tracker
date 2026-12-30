package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// The cases are numbered per feature. Those of the metrics are marked "Metrics TC".

const testRootPath = "/api/authorization-server"

// quickAlice answers for a user whose password hash takes little time to check.
func quickAlice(t *testing.T) http.HandlerFunc {
	t.Helper()
	return serveUsers(map[string]string{"alice": userJSON(7, "alice", hashPassword(t, testPassword))})
}

// Metrics TC1
func TestMetricsAreNotPublic(t *testing.T) {
	assertNoMetricsRoute(t, newHandler("", &fakeStore{}), testRootPath)
}

// Metrics TC6, TC7
func TestRouteLabels(t *testing.T) {
	assertRouted(t, newHandler("", &fakeStore{}), testRootPath, []routed{
		{"GET", "/", 200, "/"},
		{"HEAD", "/", 200, "/"},
		{"POST", "/token", 422, "/token"},
		{"OPTIONS", "/token", 204, "/token"},
		{"BREW", "/token", 405, "/token"},
		{"POST", "/introspect", 401, "/introspect"},
		{"GET", "/introspect", 405, "/introspect"},
		{"POST", "/logout", 200, "/logout"},
		{"GET", "/logout", 405, "/logout"},
		{"GET", "/token/", 404, "unmatched"},
		{"BREW", "/nowhere", 404, "unmatched"},
	})
}

// Metrics TC5
func TestSeriesAreBounded(t *testing.T) {
	assertBounded(t, newHandler(newGateway(t, serveUsers(nil)).url, &fakeStore{}),
		func(i int) *http.Request {
			// Each from its own address, because one may not try this often.
			return from(fmt.Sprintf("198.51.100.%d", i), loginRequest(fmt.Sprintf("user%d", i), testPassword))
		},
		func(i int) *http.Request { return introspectRequest(fmt.Sprintf("Bearer token%d", i)) },
		func(i int) *http.Request { return postRequest(fmt.Sprintf("/path%d//x", i), "", "") },
		func(i int) *http.Request {
			request := postRequest("/token", "", "")
			request.Method = fmt.Sprintf("BREW%d", i)
			return request
		})
}

// Metrics TC18
func TestConcurrentHandlers(t *testing.T) {
	assertConcurrent(t, func() http.Handler { return newHandler("", &fakeStore{}) })
}

// Metrics TC4
func TestMetricsHoldNoSecrets(t *testing.T) {
	hash := hashPassword(t, "marker-password")
	gateway := newGateway(t, serveUsers(map[string]string{"markeruser": userJSON(7, "markeruser", hash)}))
	store := &fakeStore{}
	handler := newHandler(gateway.url, store)
	token := issuedToken(t, send(handler, loginRequest("markeruser", "marker-password")))
	send(handler, introspectRequest("Bearer "+token))
	send(handler, introspectRequest("Bearer marker-token"))
	send(handler, loginRequest("markeruser", "marker-wrong"))
	send(handler, loginRequest("markerunknown", "marker-password"))
	send(handler, postRequest("/token?q=marker-query", formType, "username=markeruser"))
	send(handler, postRequest("/marker-path", "", ""))
	store.saveErr, store.findErr = errors.New("marker-error"), errors.New("marker-error")
	send(handler, loginRequest("markeruser", "marker-password"))
	send(handler, introspectRequest("Bearer "+token))
	assertHidden(t, "marker", token, hash, testKey)
}

// Metrics TC12
func TestLoginResults(t *testing.T) {
	down := respond(http.StatusInternalServerError, "")
	alice := quickAlice(t)
	damaged := withExpiry(respond(http.StatusOK, `{"id":7,"username":"alice","password_hash":"damaged"}`))
	for _, test := range []struct {
		name            string
		gateway         http.HandlerFunc
		request         *http.Request
		saveErr         error
		status          int
		result, step    string
		passwordChecked bool
	}{
		{"success", alice, loginRequest("alice", testPassword), nil, 200, "success", "", true},
		{"unreadable", alice, postRequest("/token", formType, "a=%zz"), nil, 400, "unreadable", "", false},
		{"too large", alice, postRequest("/token", formType, "a="+strings.Repeat("a", 64<<10)), nil, 413,
			"unreadable", "", false},
		{"invalid", alice, loginRequest("alice", ""), nil, 422, "invalid", "", false},
		{"unknown user", alice, loginRequest("bob", testPassword), nil, 401, "unknown_user", "", true},
		{"impossible user", alice, loginRequest("../bob", testPassword), nil, 401, "unknown_user", "", true},
		{"wrong password", alice, loginRequest("alice", "secret2"), nil, 401, "wrong_password", "", true},
		{"password too long", alice, loginRequest("alice", strings.Repeat("a", 73)), nil, 401,
			"wrong_password", "", true},
		{"damaged hash", damaged, loginRequest("alice", testPassword), nil, 401, "unusable_hash", "", true},
		{"user-manager is down", withExpiry(down), loginRequest("alice", testPassword), nil, 500,
			"error", "find_user", false},
		{"config-store is down", withSettings(down, alice), loginRequest("alice", testPassword), nil, 500,
			"error", "read_settings", true},
		{"the token cannot be saved", alice, loginRequest("alice", testPassword), errors.New("full"), 500,
			"error", "save_token", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newHandler(newGateway(t, test.gateway).url, &fakeStore{saveErr: test.saveErr})
			before := scrape(t)
			if response := send(handler, test.request); response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			before.assertCounted(t, "auth_logins_total", map[string]float64{`result="` + test.result + `"`: 1})
			steps, checks := map[string]float64{}, map[string]float64{}
			if test.step != "" {
				steps[`step="`+test.step+`"`] = 1
			}
			if test.passwordChecked {
				checks[""] = 1
			}
			before.assertCounted(t, "auth_login_errors_total", steps)
			before.assertCounted(t, "auth_password_check_duration_seconds_count", checks)
		})
	}
}

// Metrics TC12: signing with HMAC does not fail for any key, so no login can reach this step.
func TestSignTokenErrorIsCounted(t *testing.T) {
	before := scrape(t)
	countLogin(fmt.Errorf("login: %w", loginError{"sign_token", errors.New("no key")}))
	before.assertCounted(t, "auth_logins_total", map[string]float64{`result="error"`: 1})
	before.assertCounted(t, "auth_login_errors_total", map[string]float64{`step="sign_token"`: 1})
}

// watchingStore looks at the metrics while the token is being saved.
type watchingStore struct {
	*fakeStore
	saving func()
}

func (s watchingStore) SaveToken(ctx context.Context, token, userID string, expire time.Duration) error {
	s.saving()
	return s.fakeStore.SaveToken(ctx, token, userID, expire)
}

// Metrics TC12
func TestSuccessIsCountedAfterSaving(t *testing.T) {
	before, saves := scrape(t), 0
	store := watchingStore{&fakeStore{}, func() {
		saves++
		before.assertCounted(t, "auth_logins_total", nil)
	}}
	issuedToken(t, send(newHandler(newGateway(t, quickAlice(t)).url, store), loginRequest("alice", testPassword)))
	if saves != 1 {
		t.Errorf("tokens saved = %d, want 1", saves)
	}
	before.assertCounted(t, "auth_logins_total", map[string]float64{`result="success"`: 1})
	if got := scrape(t).series["auth_token_lifetime_seconds"]; got != 3600 {
		t.Errorf("auth_token_lifetime_seconds = %v, want 3600", got)
	}
}

// Metrics TC12: only the metrics may tell the two apart.
func TestRejectedLoginsLookTheSame(t *testing.T) {
	handler := newHandler(newGateway(t, quickAlice(t)).url, &fakeStore{})
	wrong := send(handler, loginRequest("alice", "secret2"))
	unknown := send(handler, loginRequest("bob", testPassword))
	assertJSON(t, wrong, http.StatusUnauthorized, invalidCredentialsBody)
	if unknown.Code != wrong.Code || unknown.Body.String() != wrong.Body.String() ||
		!maps.EqualFunc(unknown.Header(), wrong.Header(), slices.Equal) {
		t.Errorf("unknown user: %d %v %s, wrong password: %d %v %s", unknown.Code, unknown.Header(),
			unknown.Body, wrong.Code, wrong.Header(), wrong.Body)
	}
}

// Metrics TC12
func TestIntrospectionResultsAreCounted(t *testing.T) {
	live := storeWith(map[string]string{pythonToken: "7", "garbage": "7", "no-user": ""})
	for _, test := range []struct {
		name, authorization string
		store               *fakeStore
		result              string
	}{
		{"active", "Bearer " + pythonToken, live, "active"},
		{"no header", "", live, "missing"},
		{"other scheme", "Basic abc", live, "missing"},
		{"unknown token", "Bearer unknown", live, "not_found"},
		{"token without a user", "Bearer no-user", live, "not_found"},
		{"bad signature", "Bearer garbage", live, "bad_signature"},
		{"cache error", "Bearer " + pythonToken, &fakeStore{findErr: errors.New("down")}, "error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := scrape(t)
			send(newHandler("", test.store), introspectRequest(test.authorization))
			before.assertCounted(t, "auth_introspections_total",
				map[string]float64{`result="` + test.result + `"`: 1})
		})
	}
}

// Metrics TC12
func TestCacheErrors(t *testing.T) {
	server := newFakeValkey(t)
	store := server.store(t)
	before := scrape(t)
	if err := store.SaveToken(shortContext(t), "live.b.c", "7", time.Hour); err != nil {
		t.Fatal(err)
	}
	for token, want := range map[string]error{"live.b.c": nil, "absent": errTokenNotFound} {
		if _, err := store.FindToken(shortContext(t), token); !errors.Is(err, want) {
			t.Fatalf("finding %s: %v, want %v", token, err, want)
		}
	}
	before.assertCounted(t, "cache_operation_errors_total", nil)
	before.assertCounted(t, "cache_operation_duration_seconds_count",
		map[string]float64{`operation="save_token"`: 1, `operation="find_token"`: 2})

	store = newValkeyStore("127.0.0.1", 1) // Nothing listens there.
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.FindToken(shortContext(t), "live.b.c"); err == nil {
		t.Error("FindToken reported success")
	}
	if err := store.SaveToken(shortContext(t), "live.b.c", "7", time.Hour); err == nil {
		t.Error("SaveToken reported success")
	}
	before.assertCounted(t, "cache_operation_errors_total",
		map[string]float64{`operation="save_token"`: 1, `operation="find_token"`: 1})
}

// describes stands for a registered collector with the same metrics, to unregister that one.
type describes []*prometheus.Desc

func (d describes) Describe(descriptions chan<- *prometheus.Desc) {
	for _, description := range d {
		descriptions <- description
	}
}

func (describes) Collect(chan<- prometheus.Metric) {}

// Metrics TC17
func TestCacheMetrics(t *testing.T) {
	server := newFakeValkey(t)
	store := server.store(t)
	if err := registerCacheMetrics(store); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		prometheus.Unregister(poolCollector{})
		prometheus.Unregister(describes{storedKeys})
	})
	got := scrape(t)
	if keys := got.series["cache_stored_keys"]; keys != 3 {
		t.Errorf("cache_stored_keys = %v, want 3", keys)
	}
	for _, name := range []string{
		`cache_pool_connections{state="idle"}`, `cache_pool_connections{state="in_use"}`,
		`cache_pool_requests_total{result="miss"}`, "cache_pool_stale_connections_total",
	} {
		if _, ok := got.series[name]; !ok {
			t.Errorf("%s is missing", name)
		}
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	broken := scrape(t)
	if _, ok := broken.series["cache_stored_keys"]; ok {
		t.Error("cache_stored_keys is published although Valkey cannot be read")
	}
	if _, ok := broken.series["auth_logins_total{result=\"success\"}"]; !ok {
		t.Error("the other metrics are missing")
	}
	// Asked for only now, when the failed scrape is over. The scrape that reads the counter fails too,
	// and its own failure may or may not be in the answer, because collectors run at the same time.
	const readErrors = `metrics_read_errors_total{source="cache"}`
	if added := scrape(t).series[readErrors] - got.series[readErrors]; added != 1 && added != 2 {
		t.Errorf("%s rose by %v, want 1, or 2 with the last scrape", readErrors, added)
	}
}
