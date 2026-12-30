package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

// known has signed in as alice, and stranger has not.
const known, stranger = "203.0.113.5", "198.51.100.7"

// loginAPI sends logins straight to the handler, and gives access to the limits.
type loginAPI struct {
	*api
	store *fakeStore
}

// newKnownAPI returns an API in which known has just signed in as alice.
func newKnownAPI(t *testing.T) loginAPI {
	t.Helper()
	store := &fakeStore{}
	a := loginAPI{newLimitedAPI(quickUsers(t), store), store}
	a.assert(t, known, "alice", testPassword, http.StatusOK)
	return a
}

func (a loginAPI) try(address, username, password string) *httptest.ResponseRecorder {
	return send(http.HandlerFunc(a.login), from(address, loginRequest(username, password)))
}

func (a loginAPI) assert(t *testing.T, address, username, password string, want int) {
	t.Helper()
	response := a.try(address, username, password)
	if want == http.StatusTooManyRequests {
		assertTooMany(t, response)
	} else if response.Code != want {
		t.Errorf("%s as %s = %d %s, want %d", address, username, response.Code, response.Body, want)
	}
}

// TC89, TC90. It goes through newAPI and makes every failure, to test the real limits.
func TestKnownAddressIsNotLockedOut(t *testing.T) {
	handler := newProtectedHandler(quickUsers(t), &fakeStore{})
	login := func(address string) *httptest.ResponseRecorder {
		return send(handler, from(address, loginRequest("alice", testPassword)))
	}
	issuedToken(t, login(known))
	fail(t, handler, "alice", 100)
	assertTooMany(t, login(stranger))
	for range 5 {
		issuedToken(t, login(known))
	}
	assertTooMany(t, login(stranger))
}

// TC91
func TestKnownAddressDoesNotUseUpFailures(t *testing.T) {
	a := newKnownAPI(t)
	useUp(t, a.byUsername, "alice", 99)
	for range 5 {
		a.assert(t, known, "alice", "wrong", http.StatusUnauthorized)
	}
	a.assert(t, stranger, "alice", "wrong", http.StatusUnauthorized)
	a.assert(t, stranger, "alice", "wrong", http.StatusTooManyRequests)
}

// TC92
func TestAddressIsKnownForOneUsername(t *testing.T) {
	a := newKnownAPI(t)
	useUp(t, a.byUsername, "bob", 100)
	a.assert(t, known, "bob", testPassword, http.StatusTooManyRequests)
}

// TC93
func TestKnownAddressHasItsOwnLimit(t *testing.T) {
	a := newKnownAPI(t)
	for range 29 {
		a.assert(t, known, "alice", testPassword, http.StatusOK)
	}
	a.assert(t, known, "alice", testPassword, http.StatusTooManyRequests)
}

// TC94
func TestFailedLoginDoesNotMakeKnown(t *testing.T) {
	t.Run("wrong password", func(t *testing.T) {
		a := newKnownAPI(t)
		useUp(t, a.byUsername, "alice", 99)
		a.assert(t, stranger, "alice", "wrong", http.StatusUnauthorized)
		a.assert(t, stranger, "alice", testPassword, http.StatusTooManyRequests)
	})
	t.Run("token not saved", func(t *testing.T) {
		a := newKnownAPI(t)
		useUp(t, a.byUsername, "alice", 99)
		a.store.saveErr = errors.New(storeFailure)
		a.assert(t, stranger, "alice", testPassword, http.StatusInternalServerError)
		a.store.saveErr = nil
		a.assert(t, "192.0.2.77", "alice", "wrong", http.StatusUnauthorized) // The 100th failure.
		a.assert(t, stranger, "alice", testPassword, http.StatusTooManyRequests)
	})
}

// TC95
func TestKnownAddressIsForgotten(t *testing.T) {
	for _, test := range []struct {
		name string
		wait time.Duration
		want int
	}{
		{"just before 30 days", 30*24*time.Hour - 1, http.StatusOK},
		{"at 30 days", 30 * 24 * time.Hour, http.StatusTooManyRequests},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newKnownAPI(t)
				time.Sleep(test.wait)
				useUp(t, a.byUsername, "alice", 100)
				a.assert(t, known, "alice", testPassword, test.want)
			})
		})
	}
}

// TC96
func TestEveryLoginKeepsTheAddressKnown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newKnownAPI(t)
		time.Sleep(20 * 24 * time.Hour)
		a.assert(t, known, "alice", testPassword, http.StatusOK)
		time.Sleep(20 * 24 * time.Hour)
		useUp(t, a.byUsername, "alice", 100)
		a.assert(t, known, "alice", testPassword, http.StatusOK)
	})
}

// TC97
func TestKnownAddressCannotBeForged(t *testing.T) {
	a := newKnownAPI(t)
	a.config.trustedProxies = 1
	useUp(t, a.byUsername, "alice", 100)
	login := func(forwardedFor string) *httptest.ResponseRecorder {
		request := from("10.0.0.9", loginRequest("alice", testPassword))
		request.Header.Set("X-Forwarded-For", forwardedFor)
		return send(http.HandlerFunc(a.login), request)
	}
	assertTooMany(t, login(known+", "+stranger))
	issuedToken(t, login(stranger+", "+known))
}

// TC98. That the number of pairs stays bounded is tested with the limiter, in common.
func TestNewestAddressIsKnownWhenFull(t *testing.T) {
	a := loginAPI{newLimitedAPI(quickUsers(t), &fakeStore{}), nil}
	for i := range 100_000 {
		a.known.Restart(strconv.Itoa(i))
	}
	a.assert(t, known, "alice", testPassword, http.StatusOK)
	useUp(t, a.byUsername, "alice", 100)
	a.assert(t, known, "alice", testPassword, http.StatusOK)
}
