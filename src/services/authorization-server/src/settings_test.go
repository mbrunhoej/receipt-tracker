package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"
)

// dropConnection makes the client's request fail without an answer.
func dropConnection(http.ResponseWriter, *http.Request) {
	panic(http.ErrAbortHandler)
}

// TC9, TC13
func TestLoginExpiryLimits(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"0": 0, "4294967295": 4294967295 * time.Second,
	} {
		t.Run(value, func(t *testing.T) {
			settings := respond(http.StatusOK, settingsJSON(value))
			gateway, store := newGateway(t, withSettings(settings, serveAlice())), &fakeStore{}
			token := issuedToken(t, send(newHandler(gateway.url, store), loginRequest("alice", testPassword)))
			if want := []savedToken{{token, "7", want}}; !slices.Equal(store.saved, want) {
				t.Errorf("stored = %+v, want %+v", store.saved, want)
			}
		})
	}
}

// TC10
func TestLoginExpiryChangesWithoutRestart(t *testing.T) {
	answers := make(chan string, 2)
	answers <- "3600"
	answers <- "60"
	settings := func(w http.ResponseWriter, r *http.Request) {
		select {
		case answer := <-answers:
			respond(http.StatusOK, settingsJSON(answer))(w, r)
		default:
			respond(http.StatusInternalServerError, "")(w, r)
		}
	}
	store := &fakeStore{}
	handler := newHandler(newGateway(t, withSettings(settings, serveAlice())).url, store)
	for range 2 {
		issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	}
	var got []time.Duration
	for _, saved := range store.saved {
		got = append(got, saved.expire)
	}
	if want := []time.Duration{time.Hour, time.Minute}; !slices.Equal(got, want) {
		t.Errorf("stored expiries = %v, want %v", got, want)
	}
}

// TC11
func TestLoginSettingsFailure(t *testing.T) {
	for name, settings := range map[string]http.HandlerFunc{
		"status 500":         respond(http.StatusInternalServerError, settingsJSON("3600")),
		"status 404":         respond(http.StatusNotFound, settingsJSON("3600")),
		"invalid JSON":       respond(http.StatusOK, upstreamError),
		"empty object":       respond(http.StatusOK, `{}`),
		"null body":          respond(http.StatusOK, `null`),
		"null":               respond(http.StatusOK, settingsJSON(`null`)),
		"string":             respond(http.StatusOK, settingsJSON(`"3600"`)),
		"negative":           respond(http.StatusOK, settingsJSON(`-1`)),
		"fraction":           respond(http.StatusOK, settingsJSON(`1.5`)),
		"too large":          respond(http.StatusOK, settingsJSON(`4294967296`)),
		"dropped connection": dropConnection,
	} {
		t.Run(name, func(t *testing.T) {
			gateway, store := newGateway(t, withSettings(settings, serveAlice())), &fakeStore{}
			response := send(newHandler(gateway.url, store), loginRequest("alice", testPassword))
			assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
			assertNoWrite(t, store)
			if seen := gateway.seen(); !slices.Contains(seen, "GET "+systemSettingsPath) {
				t.Errorf("gateway requests = %q, want one for the settings", seen)
			}
		})
	}
}

// TC12
func TestRejectedLoginNeedsNoSettings(t *testing.T) {
	for name, request := range map[string]*http.Request{
		"wrong password": loginRequest("alice", "secret2"),
		"unknown user":   loginRequest("bob", testPassword),
	} {
		t.Run(name, func(t *testing.T) {
			gateway, store := newGateway(t, withSettings(dropConnection, serveAlice())), &fakeStore{}
			response := send(newHandler(gateway.url, store), request)
			assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
			assertNoWrite(t, store)
			if seen := gateway.seen(); slices.Contains(seen, "GET "+systemSettingsPath) {
				t.Errorf("the settings were requested: %q", seen)
			}
		})
	}
}

// deadlineSettings records how much time each read of the settings is given.
type deadlineSettings struct {
	deadlines []time.Duration
}

func (s *deadlineSettings) TokenExpire(ctx context.Context) (time.Duration, error) {
	remaining := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		remaining = time.Until(deadline)
	}
	s.deadlines = append(s.deadlines, remaining)
	return time.Hour, nil
}

// TC14
func TestSettingsRequestHasDeadline(t *testing.T) {
	settings := &deadlineSettings{}
	users := userClient{gatewayURL: newGateway(t, serveAlice()).url}
	handler := newAPI(configuration{hashingKey: testKey}, users, settings, &fakeStore{})
	issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	if len(settings.deadlines) != 1 {
		t.Fatalf("reads = %d, want 1", len(settings.deadlines))
	}
	if remaining := settings.deadlines[0]; remaining <= 0 || remaining > requestTimeout {
		t.Errorf("time left = %v, want above 0 and at most %v", remaining, requestTimeout)
	}
}

// TC14: the HTTP request itself ends with the deadline.
func TestTokenExpireStopsWithItsContext(t *testing.T) {
	release := make(chan struct{})
	gateway := newGateway(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	// Runs before the server closes, which waits for its handlers.
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := settingsClient{gatewayURL: gateway.url}.TokenExpire(ctx)
		finished <- err
	}()
	select {
	case err := <-finished:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want %v", err, context.DeadlineExceeded)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request outlived its context")
	}
}
