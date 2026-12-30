package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"common/ratelimit"
	"common/servicekey"
	"user-manager/src/db"
)

const (
	unauthenticatedBody = `{"error":"Unauthenticated"}`
	tooManyBody         = `{"error":"Too many attempts. Try again later."}`
	hashesMetric        = "users_password_hash_duration_seconds_count"
)

// newLimitedAPI gives access to the limits, so that a test can use them up without the hashing.
func newLimitedAPI(store userStore, trustedProxies int) *api {
	return &api{
		config:    configuration{trustedProxies: trustedProxies},
		store:     store,
		limit:     unlimited(),
		byAddress: ratelimit.New(registrationsPerAddress, registrationWindow),
		hashes:    ratelimit.NewGate(maxHashes),
	}
}

func register(a *api, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	a.createUser(recorder, request)
	return recorder
}

func from(address string, request *http.Request) *http.Request {
	request.RemoteAddr = address + ":1234"
	return request
}

func assertRetryAfter(t *testing.T, response *httptest.ResponseRecorder, most time.Duration) {
	t.Helper()
	value := response.Header().Get("Retry-After")
	if seconds, err := strconv.Atoi(value); err != nil || seconds < 1 || seconds > int(most.Seconds()) {
		t.Errorf("Retry-After = %q, want a whole number from 1 to %v", value, most.Seconds())
	}
}

// TC15, TC16
func TestLookupNeedsTheServiceKey(t *testing.T) {
	t.Parallel()
	for name, key := range map[string][]string{
		"missing": nil, "empty": {""}, "wrong": {strings.Repeat("x", len(testServiceKey))},
		"prefix":             {testServiceKey[:len(testServiceKey)-1]},
		"one more character": {testServiceKey + "x"},
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			for _, path := range []string{
				"/user/alice", "/user/nobody", "/api/user-manager/user/alice", "/api/user-manager/user/nobody",
			} {
				t.Run(name+" "+method+path, func(t *testing.T) {
					t.Parallel()
					request := httptest.NewRequest(method, path, nil)
					for _, value := range key {
						request.Header.Add(servicekey.Header, value)
					}
					store := storeWithAlice()
					assertJSON(t, send(store, request), http.StatusUnauthorized, unauthenticatedBody)
					if len(store.deadlines) != 0 {
						t.Errorf("store calls = %d, want 0", len(store.deadlines))
					}
				})
			}
		}
	}
}

// TC19
func TestPasswordLengthThroughTheAPI(t *testing.T) {
	t.Parallel()
	tooShort := errorBody(t, passwordShort)
	for password, want := range map[string]string{
		"1234567": tooShort, "12345678": `{"result":"success"}`, strings.Repeat("å", 7): tooShort,
	} {
		status := http.StatusBadRequest
		if want != tooShort {
			status = http.StatusOK
		}
		assertJSON(t, send(&fakeStore{}, registration("alice", password)), status, want)
	}
}

// TC20. It counts metrics, so it must not run in parallel.
func TestRegistrationsAreLimited(t *testing.T) {
	store := &fakeStore{}
	handler := newTestAPI(store)
	post := func(address string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, from(address, registration("alice", testPassword)))
		return recorder
	}
	for i := range 10 {
		want := http.StatusOK
		if i%2 == 1 {
			store.err, want = db.ErrUserExists, http.StatusBadRequest
		}
		if response := post("203.0.113.5"); response.Code != want {
			t.Fatalf("registration %d = %d %s, want %d", i+1, response.Code, response.Body, want)
		}
		store.err = nil
	}

	before := scrape(t)
	response := post("203.0.113.5")
	assertJSON(t, response, http.StatusTooManyRequests, tooManyBody)
	assertRetryAfter(t, response, time.Hour)
	if len(store.inserted) != 10 {
		t.Errorf("inserts = %d, want 10", len(store.inserted))
	}
	before.assertCounted(t, hashesMetric, nil)
	before.assertCounted(t, "users_registrations_total", map[string]float64{`result="rate_limited"`: 1})

	assertJSON(t, post("198.51.100.7"), http.StatusOK, `{"result":"success"}`)
}

// TC21
func TestInvalidRegistrationsAreNotLimited(t *testing.T) {
	t.Parallel()
	handler := newTestAPI(&fakeStore{})
	for i := range 20 {
		request := []*http.Request{
			registration("bad_name", testPassword), registration("alice", "short"), registration("alice", ""),
			postRequest("/user", formType, "a=%zz"),
		}[i%4]
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest && recorder.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid registration %d = %d", i+1, recorder.Code)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, registration("alice", testPassword))
	assertJSON(t, recorder, http.StatusOK, `{"result":"success"}`)
}

// useUp takes every registration of an address.
func useUp(t *testing.T, a *api, address string) {
	t.Helper()
	for range registrationsPerAddress {
		if _, ok := a.byAddress.Take(address); !ok {
			t.Fatal("an attempt was refused too early")
		}
	}
}

// TC22
func TestRegistrationIsAllowedAfterAnHour(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		a := newLimitedAPI(&fakeStore{}, 0)
		useUp(t, a, "203.0.113.5")
		time.Sleep(time.Hour - 1)
		response := register(a, from("203.0.113.5", registration("alice", testPassword)))
		assertJSON(t, response, http.StatusTooManyRequests, tooManyBody)
		time.Sleep(1)
		response = register(a, from("203.0.113.5", registration("alice", testPassword)))
		assertJSON(t, response, http.StatusOK, `{"result":"success"}`)
	})
}

// TC23
func TestForgedAddressDoesNotHelp(t *testing.T) {
	t.Parallel()
	a := newLimitedAPI(&fakeStore{}, 1)
	useUp(t, a, "203.0.113.5")
	forwarded := func(value string) *httptest.ResponseRecorder {
		request := from("10.0.0.9", registration("alice", testPassword))
		request.Header.Set("X-Forwarded-For", value)
		return register(a, request)
	}
	for i := range 3 {
		response := forwarded(fmt.Sprintf("6.6.6.%d, 203.0.113.5", i))
		assertJSON(t, response, http.StatusTooManyRequests, tooManyBody)
	}
	assertJSON(t, forwarded("203.0.113.5, 198.51.100.7"), http.StatusOK, `{"result":"success"}`)
}

// TC24
func TestRegistrationWhenBusy(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{}
		a := newLimitedAPI(store, 0)
		for range maxHashes {
			if err := a.hashes.Enter(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		response := register(a, registration("alice", testPassword))
		assertJSON(t, response, http.StatusServiceUnavailable,
			`{"error":"The server is busy. Try again in a moment."}`)
		assertRetryAfter(t, response, time.Minute)
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("waited %v, want 3s", waited)
		}
		assertNotStored(t, store)

		a.hashes.Leave()
		assertJSON(t, register(a, registration("alice", testPassword)), http.StatusOK, `{"result":"success"}`)
		assertStored(t, store, "alice", testPassword)
	})
}

// TC37. It replaces the default logger, so it must not run in parallel.
func TestServiceKeyStaysHidden(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	broken := storeWithAlice()
	broken.err, broken.countErr = errStore, errStore
	for _, store := range []*fakeStore{storeWithAlice(), broken} {
		for _, path := range []string{"/user/alice", "/user/nobody", "/", "/nowhere"} {
			for _, key := range []string{testServiceKey, testServiceKey + "x"} {
				request := get(path)
				request.Header.Set(servicekey.Header, key)
				response := send(store, request)
				output.WriteString(response.Body.String())
				if err := response.Header().Write(&output); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if !strings.Contains(output.String(), "level=WARN") {
		t.Fatal("no log output was captured")
	}
	if strings.Contains(output.String(), testServiceKey) {
		t.Errorf("the key is in the logs or responses: %s", &output)
	}
	assertHidden(t, testServiceKey)
}
