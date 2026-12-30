package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"common/ratelimit"
	"common/servicekey"
)

const (
	testServiceKey = "test-service-key-of-32-characters"
	tooManyBody    = `{"status":"error","message":"Too many attempts. Try again later."}`
	busyBody       = `{"status":"error","message":"The server is busy. Try again in a moment."}`
	checksMetric   = "auth_password_check_duration_seconds_count"
)

// fakeUsers replaces user-manager. It maps usernames to password hashes and counts the lookups.
type fakeUsers struct {
	hashes map[string]string

	mu      sync.Mutex
	lookups int
}

func (f *fakeUsers) GetUser(_ context.Context, username string) (user, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups++
	hash, ok := f.hashes[username]
	if !ok {
		return user{}, errUserNotFound
	}
	return user{ID: 7, Username: username, PasswordHash: hash}, nil
}

// quickUsers knows alice and bob, whose hashes take little time to check.
func quickUsers(t *testing.T) *fakeUsers {
	t.Helper()
	hash := hashPassword(t, testPassword)
	return &fakeUsers{hashes: map[string]string{"alice": hash, "bob": hash}}
}

func newProtectedHandler(users userFinder, store tokenStore) http.Handler {
	return newAPI(configuration{hashingKey: testKey}, users, &deadlineSettings{}, store)
}

// newLimitedAPI gives access to the limits, so that a test can use them up without real logins.
func newLimitedAPI(users userFinder, store tokenStore) *api {
	return &api{
		config: configuration{hashingKey: testKey}, users: users, settings: &deadlineSettings{}, tokens: store,
		byAddress:      ratelimit.New(loginsPerAddress, loginWindow),
		byUsername:     ratelimit.New(loginsPerUser, loginWindow),
		known:          ratelimit.New(1, knownFor),
		passwordChecks: ratelimit.NewGate(maxPasswordChecks),
	}
}

func from(address string, request *http.Request) *http.Request {
	request.RemoteAddr = address + ":1234"
	return request
}

// address returns a different one for every number up to 65535.
func address(number int) string {
	return fmt.Sprintf("10.1.%d.%d", number/256, number%256)
}

// assertTooMany checks the whole answer to a login over a limit.
func assertTooMany(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	assertJSON(t, response, http.StatusTooManyRequests, tooManyBody)
	value := response.Header().Get("Retry-After")
	if seconds, err := strconv.Atoi(value); err != nil || seconds < 1 || seconds > 900 {
		t.Errorf("Retry-After = %q, want a whole number from 1 to 900", value)
	}
}

// fail sends wrong passwords for the username, 25 from each address.
func fail(t *testing.T, handler http.Handler, username string, times int) {
	t.Helper()
	for i := range times {
		response := send(handler, from(address(i/25), loginRequest(username, "wrong")))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d %s, want 401", i+1, response.Code, response.Body)
		}
	}
}

// useUp counts attempts without making them.
func useUp(t *testing.T, limiter *ratelimit.Limiter, key string, times int) {
	t.Helper()
	for range times {
		if _, ok := limiter.Take(key); !ok {
			t.Fatal("an attempt was refused too early")
		}
	}
}

// TC25
func TestOnlyTheUserLookupCarriesTheKey(t *testing.T) {
	var mu sync.Mutex
	keys := map[string][]string{}
	answer := quickAlice(t)
	gateway := newGateway(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys[r.URL.Path] = r.Header.Values(servicekey.Header)
		mu.Unlock()
		answer(w, r)
	})
	handler := newAPI(configuration{hashingKey: testKey},
		userClient{gatewayURL: gateway.url, serviceKey: testServiceKey},
		settingsClient{gatewayURL: gateway.url}, &fakeStore{})
	issuedToken(t, send(handler, loginRequest("alice", testPassword)))

	mu.Lock()
	defer mu.Unlock()
	want := map[string][]string{"/user-manager/user/alice": {testServiceKey}, systemSettingsPath: nil}
	if !maps.EqualFunc(keys, want, slices.Equal) {
		t.Errorf("keys by path = %q, want %q", keys, want)
	}
}

// TC26: a wrong service key is a fault of the installation, not of the user.
func TestRefusedServiceKeyIsAnInternalError(t *testing.T) {
	store := &fakeStore{}
	gateway := newGateway(t, withExpiry(respond(http.StatusUnauthorized, `{"error":"Unauthenticated"}`)))
	response := send(newHandler(gateway.url, store), loginRequest("alice", testPassword))
	assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
	assertNoWrite(t, store)
}

// TC27
func TestLoginsPerAddressAreLimited(t *testing.T) {
	users, store := quickUsers(t), &fakeStore{}
	handler := newProtectedHandler(users, store)
	for i := range 30 {
		password, want := testPassword, http.StatusOK
		if i%2 == 1 {
			password, want = "wrong", http.StatusUnauthorized
		}
		response := send(handler, from("203.0.113.5", loginRequest("alice", password)))
		if response.Code != want {
			t.Fatalf("login %d = %d, want %d", i+1, response.Code, want)
		}
	}

	before, lookups, saved := scrape(t), users.lookups, len(store.saved)
	assertTooMany(t, send(handler, from("203.0.113.5", loginRequest("alice", testPassword))))
	if users.lookups != lookups || len(store.saved) != saved {
		t.Errorf("the refused login made %d lookups and %d tokens",
			users.lookups-lookups, len(store.saved)-saved)
	}
	before.assertCounted(t, checksMetric, nil)
	before.assertCounted(t, "auth_logins_total", map[string]float64{`result="rate_limited"`: 1})

	issuedToken(t, send(handler, from("198.51.100.7", loginRequest("alice", testPassword))))
}

// TC23, TC27: the address is the one the proxy added, whatever the client put before it.
func TestForgedAddressDoesNotHelpLogin(t *testing.T) {
	a := newLimitedAPI(quickUsers(t), &fakeStore{})
	a.config.trustedProxies = 1
	useUp(t, a.byAddress, "203.0.113.5", loginsPerAddress)
	forwarded := func(value string) *httptest.ResponseRecorder {
		request := from("10.0.0.9", loginRequest("alice", testPassword))
		request.Header.Set("X-Forwarded-For", value)
		return send(http.HandlerFunc(a.login), request)
	}
	for i := range 3 {
		assertTooMany(t, forwarded(fmt.Sprintf("6.6.6.%d, 203.0.113.5", i)))
	}
	issuedToken(t, forwarded("203.0.113.5, 198.51.100.7"))
}

// TC27: a form without the needed fields costs nothing, so it does not count.
func TestInvalidFormsAreNotLimited(t *testing.T) {
	handler := newProtectedHandler(quickUsers(t), &fakeStore{})
	for range 40 {
		if response := send(handler, loginRequest("alice", "")); response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", response.Code)
		}
	}
	issuedToken(t, send(handler, loginRequest("alice", testPassword)))
}

// TC28
func TestFailuresPerUsernameAreLimited(t *testing.T) {
	users, store := quickUsers(t), &fakeStore{}
	handler := newProtectedHandler(users, store)
	fail(t, handler, "alice", 100)
	lookups := users.lookups
	assertTooMany(t, send(handler, from("203.0.113.5", loginRequest("alice", testPassword))))
	if users.lookups != lookups {
		t.Error("the refused login was looked up")
	}
	assertNoWrite(t, store)
	issuedToken(t, send(handler, from("203.0.113.5", loginRequest("bob", testPassword))))
}

// TC29. The first 99 failures are only counted, because each check for an unknown user is slow.
func TestUnknownUsernamesAreLimitedAlike(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // The clock stands still, so Retry-After is the same.
		a := newLimitedAPI(quickUsers(t), &fakeStore{})
		handler := http.HandlerFunc(a.login)
		var answers []*httptest.ResponseRecorder
		for _, username := range []string{"alice", "nobody"} {
			useUp(t, a.byUsername, username, 99)
			response := send(handler, loginRequest(username, "wrong"))
			assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
			response = send(handler, loginRequest(username, testPassword))
			assertTooMany(t, response)
			answers = append(answers, response)
		}
		if answers[0].Body.String() != answers[1].Body.String() ||
			!maps.EqualFunc(answers[0].Header(), answers[1].Header(), slices.Equal) {
			t.Errorf("known: %v %s, unknown: %v %s", answers[0].Header(), answers[0].Body,
				answers[1].Header(), answers[1].Body)
		}
	})
}

// TC30
func TestSuccessDoesNotClearTheFailures(t *testing.T) {
	handler := newProtectedHandler(quickUsers(t), &fakeStore{})
	fail(t, handler, "alice", 99)
	issuedToken(t, send(handler, from("203.0.113.5", loginRequest("alice", testPassword))))
	// From another address, because the one that signed in is known now and has its own rules.
	response := send(handler, from("198.51.100.7", loginRequest("alice", "wrong")))
	assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
	assertTooMany(t, send(handler, from("198.51.100.7", loginRequest("alice", "wrong"))))
}

// A failure that is not the user's must not lock them out, but does count for the address.
func TestServerErrorsCountOnlyForTheAddress(t *testing.T) {
	store := &fakeStore{saveErr: errors.New(storeFailure)}
	a := newLimitedAPI(quickUsers(t), store)
	handler := http.HandlerFunc(a.login)
	useUp(t, a.byUsername, "alice", 99)
	for range 30 {
		response := send(handler, from("203.0.113.5", loginRequest("alice", testPassword)))
		assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
	}
	assertTooMany(t, send(handler, from("203.0.113.5", loginRequest("alice", testPassword))))
	store.saveErr = nil
	issuedToken(t, send(handler, from("198.51.100.7", loginRequest("alice", testPassword))))
}

// TC31
func TestConcurrentGuessesCannotSlipPast(t *testing.T) {
	handler := newProtectedHandler(quickUsers(t), &fakeStore{})
	fail(t, handler, "alice", 99)
	before := scrape(t)
	codes := make(chan int, 50)
	var group sync.WaitGroup
	for i := range cap(codes) {
		group.Go(func() {
			codes <- send(handler, from(address(1000+i), loginRequest("alice", "wrong"))).Code
		})
	}
	group.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if want := map[int]int{401: 1, 429: 49}; !maps.Equal(counts, want) {
		t.Errorf("answers by status = %v, want %v", counts, want)
	}
	before.assertCounted(t, checksMetric, map[string]float64{"": 1})
}

// TC32
func TestLoginIsAllowedAfterTheWindow(t *testing.T) {
	for _, limited := range []string{"address", "username"} {
		t.Run(limited, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newLimitedAPI(quickUsers(t), &fakeStore{})
				if limited == "address" {
					useUp(t, a.byAddress, "203.0.113.5", 30)
				} else {
					useUp(t, a.byUsername, "alice", 100)
				}
				login := func() *httptest.ResponseRecorder {
					return send(http.HandlerFunc(a.login),
						from("203.0.113.5", loginRequest("alice", testPassword)))
				}
				time.Sleep(15*time.Minute - 1)
				assertTooMany(t, login())
				time.Sleep(1)
				issuedToken(t, login())
			})
		})
	}
}

// TC33: the time an answer takes must not tell whether the user exists.
func TestEveryRejectedLoginChecksOnePassword(t *testing.T) {
	if cost, err := bcrypt.Cost([]byte(decoyHash)); err != nil || cost != 12 {
		t.Errorf("cost of the decoy = %d, %v, want 12", cost, err)
	}
	err := bcrypt.CompareHashAndPassword([]byte(decoyHash), []byte(testPassword))
	if !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		t.Errorf("comparing with the decoy: %v, want %v", err, bcrypt.ErrMismatchedHashAndPassword)
	}

	long := strings.Repeat("a", 73)
	gateway := newGateway(t, serveUsers(map[string]string{
		"alice": userJSON(7, "alice", hashPassword(t, long[:72])),
	}))
	for _, test := range []struct{ name, username, password string }{
		{"unknown user", "nobody", testPassword},
		{"impossible user", "../bob", testPassword},
		{"73 bytes, known user", "alice", long},
		{"73 bytes, unknown user", "nobody", long},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStore{}
			before := scrape(t)
			response := send(newHandler(gateway.url, store), loginRequest(test.username, test.password))
			assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
			before.assertCounted(t, checksMetric, map[string]float64{"": 1})
			assertNoWrite(t, store)
		})
	}
}

// TC34
func TestLoginWhenBusy(t *testing.T) {
	for _, username := range []string{"alice", "nobody"} {
		t.Run(username, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &fakeStore{}
				a := newLimitedAPI(quickUsers(t), store)
				useUp(t, a.byUsername, username, 99)
				for range maxPasswordChecks {
					if err := a.passwordChecks.Enter(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				handler := http.HandlerFunc(a.login)
				start := time.Now()
				// Twice, because this must not count against the username, which has one attempt left.
				for range 2 {
					response := send(handler, loginRequest(username, testPassword))
					assertJSON(t, response, http.StatusServiceUnavailable, busyBody)
					if got := response.Header().Get("Retry-After"); got != "3" {
						t.Errorf("Retry-After = %q, want 3", got)
					}
				}
				if waited := time.Since(start); waited != 6*time.Second {
					t.Errorf("two logins waited %v, want 6s", waited)
				}
				assertNoWrite(t, store)

				a.passwordChecks.Leave()
				response := send(handler, loginRequest(username, testPassword))
				if username == "alice" {
					issuedToken(t, response)
				} else {
					assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
				}
			})
		})
	}
}

// TC35: new passwords must be longer, but the old ones still work.
func TestShortPasswordStillLogsIn(t *testing.T) {
	users := &fakeUsers{hashes: map[string]string{"alice": hashPassword(t, "secret")}}
	issuedToken(t, send(newProtectedHandler(users, &fakeStore{}), loginRequest("alice", "secret")))
}

// TC37. It replaces the default logger, so no test in this package may run in parallel.
func TestServiceKeyStaysHidden(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	for name, gatewayURL := range map[string]string{
		"works":       newGateway(t, quickAlice(t)).url,
		"refused":     newGateway(t, respond(http.StatusUnauthorized, "")).url,
		"unreachable": "http://127.0.0.1:1",
	} {
		handler := newAPI(configuration{hashingKey: testKey, serviceKey: testServiceKey},
			userClient{gatewayURL: gatewayURL, serviceKey: testServiceKey},
			settingsClient{gatewayURL: gatewayURL}, &fakeStore{})
		response := send(handler, loginRequest("alice", testPassword))
		if (response.Code == http.StatusOK) != (name == "works") {
			t.Errorf("%s: status = %d", name, response.Code)
		}
		output.WriteString(response.Body.String())
		if err := response.Header().Write(&output); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(output.String(), "level=ERROR") {
		t.Fatal("no log output was captured")
	}
	if strings.Contains(output.String(), testServiceKey) {
		t.Errorf("the key is in the logs or responses: %s", &output)
	}
	assertHidden(t, testServiceKey)
}
