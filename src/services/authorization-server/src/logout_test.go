package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const loggedOutBody = `{"status":"success"}`

func logoutRequest(authorization string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/logout", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	return request
}

// TC81, TC82
func TestLogoutEndsOnlyItsToken(t *testing.T) {
	handler := newProtectedHandler(quickUsers(t), &fakeStore{})
	var tokens []string
	for _, username := range []string{"alice", "alice", "bob"} {
		tokens = append(tokens, issuedToken(t, send(handler, loginRequest(username, testPassword))))
	}
	for _, token := range []string{tokens[0], tokens[0], "never.issued.x"} {
		assertJSON(t, send(handler, logoutRequest("Bearer "+token)), http.StatusOK, loggedOutBody)
	}
	for i, want := range []int{401, 200, 200} {
		if got := send(handler, introspectRequest("Bearer "+tokens[i])).Code; got != want {
			t.Errorf("introspecting token %d = %d, want %d", i+1, got, want)
		}
	}
}

// TC83
func TestLogoutWithoutToken(t *testing.T) {
	for _, header := range []string{"", "Basic abc", "Bearer", "Bearer   "} {
		t.Run(header, func(t *testing.T) {
			store := &fakeStore{}
			response := send(newHandler("", store), logoutRequest(header))
			assertJSON(t, response, http.StatusUnauthorized, `{"detail":"Not authenticated"}`)
			if got := response.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate = %q, want Bearer", got)
			}
			if len(store.deadlines) != 0 {
				t.Errorf("store calls = %d, want 0", len(store.deadlines))
			}
		})
	}
}

// TC84
func TestLogoutHeaderForms(t *testing.T) {
	for _, header := range []string{"bearer " + pythonToken, "Bearer   " + pythonToken + " "} {
		store := storeWith(map[string]string{pythonToken: "7"})
		assertJSON(t, send(newHandler("", store), logoutRequest(header)), http.StatusOK, loggedOutBody)
		if !slices.Equal(store.deleted, []string{pythonToken}) || len(store.live) != 0 {
			t.Errorf("%q: deleted = %q, want only the token", header, store.deleted)
		}
		if left := store.deadlines[0]; left <= 0 || left > requestTimeout {
			t.Errorf("time left = %v, want above 0 and at most %v", left, requestTimeout)
		}
	}
}

// TC85: assertJSON compares the whole body, so the cause cannot be in it.
func TestLogoutStoreFailure(t *testing.T) {
	store := &fakeStore{deleteErr: errors.New(storeFailure)}
	response := send(newHandler("", store), logoutRequest("Bearer "+pythonToken))
	assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
}

// TC87
func TestLogoutNeedsPost(t *testing.T) {
	for _, prefix := range []string{"", testRootPath} {
		store := storeWith(map[string]string{pythonToken: "7"})
		request := httptest.NewRequest(http.MethodGet, prefix+"/logout", nil)
		request.Header.Set("Authorization", "Bearer "+pythonToken)
		response := send(newHandler("", store), request)
		assertJSON(t, response, http.StatusMethodNotAllowed, `{"detail":"Method Not Allowed"}`)
		if got := response.Header().Get("Allow"); got != "POST" {
			t.Errorf("Allow = %q, want POST", got)
		}
		if len(store.live) != 1 {
			t.Error("the token was deleted")
		}
	}
}

// TC88. It replaces the default logger, so no test in this package may run in parallel.
func TestLogoutHidesTheToken(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	const token = "marker.logout.token"
	for _, test := range []struct {
		name, header string
		store        *fakeStore
		result       string
	}{
		{"success", "Bearer " + token, storeWith(map[string]string{token: "7"}), "success"},
		{"unknown", "Bearer " + token, &fakeStore{}, "success"},
		{"other scheme", "Basic " + token, &fakeStore{}, "missing"},
		{"failure", "Bearer " + token, &fakeStore{deleteErr: errors.New(storeFailure)}, "error"},
	} {
		before := scrape(t)
		response := send(newHandler("", test.store), logoutRequest(test.header))
		before.assertCounted(t, "auth_logouts_total", map[string]float64{`result="` + test.result + `"`: 1})
		output.WriteString(response.Body.String())
		if err := response.Header().Write(&output); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(output.String(), "level=ERROR") {
		t.Fatal("no log output was captured")
	}
	if strings.Contains(output.String(), token) {
		t.Errorf("the token is in the logs or responses: %s", &output)
	}
	assertHidden(t, token)
}
