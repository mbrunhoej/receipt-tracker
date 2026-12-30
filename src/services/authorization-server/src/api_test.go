package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	formType      = "application/x-www-form-urlencoded"
	testKey       = "test-signing-key"
	testPassword  = "secret1"
	storeFailure  = "dial tcp secret-cache:6379"
	upstreamError = "secret-upstream-detail"

	// testHash and pythonToken were made by the Python version of this service.
	testHash    = "$2b$12$1pvz2NYRNj.BepPW8wgHTeb.AS.IyJC8UFEPQKKQ1Jg9AcwAbhks."
	pythonToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpZCI6NywidXNlcm5hbWUiOiJhbGljZSIsInBhc3N3b3JkX2hhc2giOiIkMmIkMTIkMXB2ejJOWVJOai5CZXBQVzh3Z0hUZWIuQVMuSXlKQzhVRkVQUUtLUTFKZzlBY3dBYmhrcy4ifQ.jI_H6BIMrrj0ob5qKRCS7aWt7wU0qaKOeAQ9lBPirTo"

	invalidCredentialsBody = `{"status":"error","message":"Invalid credentials."}`
	internalErrorBody      = `{"status":"error","message":"Internal server error."}`
	tokenNotFoundBody      = `{"active":false,"message":"Token not found."}`
	aliceActiveBody        = `{"active":true,"id":"7"}`
)

type savedToken struct {
	token  string
	userID string
	expire time.Duration
}

// fakeStore replaces Valkey. It keeps the tokens it is given, so a login can be introspected.
type fakeStore struct {
	mu        sync.Mutex
	live      map[string]string
	saved     []savedToken
	lookups   []string
	deleted   []string
	deadlines []time.Duration
	saveErr   error
	findErr   error
	deleteErr error
}

func storeWith(tokens map[string]string) *fakeStore {
	return &fakeStore{live: tokens}
}

func (s *fakeStore) record(ctx context.Context) {
	remaining := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		remaining = time.Until(deadline)
	}
	s.deadlines = append(s.deadlines, remaining)
}

func (s *fakeStore) SaveToken(ctx context.Context, token, userID string, expire time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx)
	s.saved = append(s.saved, savedToken{token, userID, expire})
	if s.saveErr != nil {
		return s.saveErr
	}
	if s.live == nil {
		s.live = map[string]string{}
	}
	s.live[token] = userID
	return nil
}

func (s *fakeStore) FindToken(ctx context.Context, token string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx)
	s.lookups = append(s.lookups, token)
	if s.findErr != nil {
		return "", s.findErr
	}
	userID, ok := s.live[token]
	if !ok {
		return "", errTokenNotFound
	}
	return userID, nil
}

func (s *fakeStore) DeleteToken(ctx context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx)
	s.deleted = append(s.deleted, token)
	if s.deleteErr == nil {
		delete(s.live, token)
	}
	return s.deleteErr
}

// fakeGateway replaces the gateway and the services behind it.
type fakeGateway struct {
	url      string
	mu       sync.Mutex
	requests []string
}

func newGateway(t *testing.T, handler http.HandlerFunc) *fakeGateway {
	t.Helper()
	gateway := &fakeGateway{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gateway.mu.Lock()
		gateway.requests = append(gateway.requests, r.Method+" "+r.RequestURI)
		gateway.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	gateway.url = server.URL
	return gateway
}

func (g *fakeGateway) seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.requests)
}

func userJSON(id int64, username, hash string) string {
	return fmt.Sprintf(`{"id":%d,"username":%q,"password_hash":%q}`, id, username, hash)
}

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

const systemSettingsPath = "/config-store/system"

func settingsJSON(tokenExpire string) string {
	return `{"status":"success","rightOfComplaintMonths":12,"warrantyMonths":24,"tokenExpireSeconds":` +
		tokenExpire + `}`
}

// withSettings lets the first handler answer for config-store and the other for user-manager.
func withSettings(settings, users http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == systemSettingsPath {
			settings(w, r)
			return
		}
		users(w, r)
	}
}

// withExpiry adds a config-store that lets tokens expire after an hour.
func withExpiry(users http.HandlerFunc) http.HandlerFunc {
	return withSettings(respond(http.StatusOK, settingsJSON("3600")), users)
}

// serveUsers answers for the usernames in the map and with 404 for all others.
func serveUsers(users map[string]string) http.HandlerFunc {
	return withExpiry(func(w http.ResponseWriter, r *http.Request) {
		body, ok := users[strings.TrimPrefix(r.URL.Path, "/user-manager/user/")]
		if !ok {
			respond(http.StatusNotFound, `{"error":"User not found."}`)(w, r)
			return
		}
		respond(http.StatusOK, body)(w, r)
	})
}

func serveAlice() http.HandlerFunc {
	return serveUsers(map[string]string{"alice": userJSON(7, "alice", testHash)})
}

func newHandler(gatewayURL string, store tokenStore) http.Handler {
	config := configuration{
		rootPath:   "/api/authorization-server",
		version:    "1.2.3",
		hashingKey: testKey,
		gatewayURL: gatewayURL,
	}
	return newAPI(
		config, userClient{gatewayURL: gatewayURL}, settingsClient{gatewayURL: gatewayURL}, store,
	)
}

func send(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func postRequest(path, contentType, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	return request
}

func loginRequest(username, password string) *http.Request {
	form := url.Values{"username": {username}, "password": {password}}
	return postRequest("/token", formType, form.Encode())
}

func introspectRequest(authorization string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/introspect", nil)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	return request
}

func decode(t *testing.T, body string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatalf("body is not JSON: %v: %q", err, body)
	}
	return value
}

func assertJSON(t *testing.T, response *httptest.ResponseRecorder, status int, want string) {
	t.Helper()
	if response.Code != status {
		t.Errorf("status = %d, want %d", response.Code, status)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := decode(t, response.Body.String()); !reflect.DeepEqual(got, decode(t, want)) {
		t.Errorf("body = %s, want %s", response.Body, want)
	}
}

// issuedToken checks that a login succeeded and returns its token.
func issuedToken(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200: %s", response.Code, response.Body)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["access_token"] == "" {
		t.Fatalf("no access_token in %s", response.Body)
	}
	if body["token_type"] != "bearer" {
		t.Errorf("token_type = %q, want bearer", body["token_type"])
	}
	return body["access_token"]
}

func assertNoWrite(t *testing.T, store *fakeStore) {
	t.Helper()
	if len(store.saved) != 0 {
		t.Errorf("tokens were stored: %+v", store.saved)
	}
}

func assertNoGatewayRequest(t *testing.T, gateway *fakeGateway) {
	t.Helper()
	if seen := gateway.seen(); len(seen) != 0 {
		t.Errorf("the gateway was called: %q", seen)
	}
}

func hashPassword(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(hash)
}

// TC1
func TestLogin(t *testing.T) {
	gateway, store := newGateway(t, serveAlice()), &fakeStore{}
	response := send(
		newHandler(gateway.url, store),
		postRequest("/token", formType, "username=alice&password=secret1"),
	)
	token := issuedToken(t, response)

	requests := []string{"GET /user-manager/user/alice", "GET /config-store/system"}
	if got := gateway.seen(); !slices.Equal(got, requests) {
		t.Errorf("gateway requests = %q, want %q", got, requests)
	}
	want := []savedToken{{token, "7", 3600 * time.Second}}
	if !slices.Equal(store.saved, want) {
		t.Errorf("stored = %+v, want %+v", store.saved, want)
	}
}

// TC21. The expiry differs from the default, so a hard-coded one would be noticed.
func TestLoginUsesConfiguredExpiry(t *testing.T) {
	gateway := newGateway(t, withSettings(respond(http.StatusOK, settingsJSON("60")), serveAlice()))
	store := &fakeStore{}
	token := issuedToken(t, send(newHandler(gateway.url, store), loginRequest("alice", testPassword)))
	want := []savedToken{{token, "7", 60 * time.Second}}
	if !slices.Equal(store.saved, want) {
		t.Errorf("stored = %+v, want %+v", store.saved, want)
	}
}

// TC3
func TestLoginThenIntrospect(t *testing.T) {
	handler := newHandler(newGateway(t, serveAlice()).url, &fakeStore{})
	token := issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	assertJSON(t, send(handler, introspectRequest("Bearer "+token)), http.StatusOK, aliceActiveBody)
}

// TC4
func TestLoginInvalidCredentials(t *testing.T) {
	bodies := map[string]bool{}
	for _, test := range []struct{ name, username, password string }{
		{"wrong password", "alice", "secret2"},
		{"wrong case", "alice", "Secret1"},
		{"unknown user", "bob", testPassword},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStore{}
			handler := newHandler(newGateway(t, serveAlice()).url, store)
			response := send(handler, loginRequest(test.username, test.password))
			assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
			assertNoWrite(t, store)
			bodies[response.Body.String()] = true
		})
	}
	if len(bodies) != 1 {
		t.Errorf("the bodies differ: %v", bodies)
	}
}

// TC5
func TestLoginInvalidForm(t *testing.T) {
	missing := func(fields ...string) string {
		var details []string
		for _, field := range fields {
			details = append(details, fmt.Sprintf(
				`{"type":"missing","loc":["body",%q],"msg":"Field required","input":null}`, field,
			))
		}
		return `{"detail":[` + strings.Join(details, ",") + `]}`
	}
	tests := []struct {
		name, path, contentType, body, want string
	}{
		{"password absent", "/token", formType, "username=alice", missing("password")},
		{"password blank", "/token", formType, "username=alice&password=", missing("password")},
		{"username absent", "/token", formType, "password=secret1", missing("username")},
		{"username blank", "/token", formType, "username=&password=secret1", missing("username")},
		{"empty body", "/token", formType, "", missing("username", "password")},
		{"no content type", "/token", "", "", missing("username", "password")},
		{
			"query string only", "/token?username=alice&password=secret1", formType, "",
			missing("username", "password"),
		},
		{
			"JSON body", "/token", "application/json", `{"username":"alice","password":"secret1"}`,
			missing("username", "password"),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gateway, store := newGateway(t, serveAlice()), &fakeStore{}
			response := send(
				newHandler(gateway.url, store), postRequest(test.path, test.contentType, test.body),
			)
			assertJSON(t, response, http.StatusUnprocessableEntity, test.want)
			assertNoGatewayRequest(t, gateway)
			assertNoWrite(t, store)
		})
	}
}

// TC5
func TestLoginInvalidGrantType(t *testing.T) {
	gateway, store := newGateway(t, serveAlice()), &fakeStore{}
	response := send(
		newHandler(gateway.url, store),
		postRequest("/token", formType, "grant_type=foo&username=alice&password=secret1"),
	)
	if response.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", response.Code)
	}
	var body struct {
		Detail []struct {
			Type string   `json:"type"`
			Loc  []string `json:"loc"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Detail) != 1 || body.Detail[0].Type != "string_pattern_mismatch" ||
		!slices.Equal(body.Detail[0].Loc, []string{"body", "grant_type"}) {
		t.Errorf("body = %s", response.Body)
	}
	assertNoGatewayRequest(t, gateway)
	assertNoWrite(t, store)
}

// TC6
func TestLoginOtherForms(t *testing.T) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, field := range [][2]string{{"username", "alice"}, {"password", testPassword}} {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, contentType, body string }{
		{"multipart", writer.FormDataContentType(), buffer.String()},
		{
			"extra OAuth2 fields", formType,
			"grant_type=password&scope=x&username=alice&password=secret1",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newHandler(newGateway(t, serveAlice()).url, &fakeStore{})
			issuedToken(t, send(handler, postRequest("/token", test.contentType, test.body)))
		})
	}
}

// TC7
func TestLoginUnreadableBody(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"malformed escape", "username=al%zz&password=secret1", http.StatusBadRequest},
		{
			"oversized", "username=alice&password=" + strings.Repeat("a", maxBodyBytes+1),
			http.StatusRequestEntityTooLarge,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			gateway, store := newGateway(t, serveAlice()), &fakeStore{}
			response := send(newHandler(gateway.url, store), postRequest("/token", formType, test.body))
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			decode(t, response.Body.String())
			assertNoGatewayRequest(t, gateway)
			assertNoWrite(t, store)
		})
	}
}

// TC8
func TestLoginUsernameCannotChangeThePath(t *testing.T) {
	for _, username := range []string{
		"../receipt-manager/x", "a/b", "..", "alice?x=1", "alice#x", "alice%2Fx", "al ice",
	} {
		t.Run(username, func(t *testing.T) {
			gateway := newGateway(t, respond(http.StatusOK, userJSON(7, "alice", testHash)))
			store := &fakeStore{}
			response := send(newHandler(gateway.url, store), loginRequest(username, testPassword))
			assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
			assertNoGatewayRequest(t, gateway)
			assertNoWrite(t, store)
		})
	}
}

// TC8, control
func TestLoginUnicodeUsername(t *testing.T) {
	gateway := newGateway(t, withExpiry(respond(http.StatusOK, userJSON(9, "Zoë", testHash))))
	issuedToken(t, send(newHandler(gateway.url, &fakeStore{}), loginRequest("Zoë", testPassword)))
	want := []string{"GET /user-manager/user/Zo%C3%AB", "GET /config-store/system"}
	if got := gateway.seen(); !slices.Equal(got, want) {
		t.Errorf("gateway requests = %q, want %q", got, want)
	}
}

// TC9
func TestLoginPasswordLength(t *testing.T) {
	longest := strings.Repeat("a", 72)
	gateway := newGateway(t, serveUsers(map[string]string{
		"alice": userJSON(7, "alice", hashPassword(t, longest)),
	}))
	store := &fakeStore{}
	response := send(newHandler(gateway.url, store), loginRequest("alice", longest+"a"))
	assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
	assertNoWrite(t, store)

	issuedToken(t, send(newHandler(gateway.url, store), loginRequest("alice", longest)))
}

// TC10
func TestLoginGatewayFailure(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"status 500", http.StatusInternalServerError, upstreamError},
		{"invalid JSON", http.StatusOK, upstreamError},
		{"no password hash", http.StatusOK, `{"id":7,"username":"alice"}`},
		{"empty password hash", http.StatusOK, userJSON(7, "alice", "")},
		{"no id", http.StatusOK, fmt.Sprintf(`{"username":"alice","password_hash":%q}`, testHash)},
		{"zero id", http.StatusOK, userJSON(0, "alice", testHash)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &fakeStore{}
			gateway := newGateway(t, withExpiry(respond(test.status, test.body)))
			response := send(newHandler(gateway.url, store), loginRequest("alice", testPassword))
			assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
			assertNoWrite(t, store)
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		server.Close()
		store := &fakeStore{}
		response := send(newHandler(server.URL, store), loginRequest("alice", testPassword))
		assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
		assertNoWrite(t, store)
	})
}

// TC10
func TestLoginMalformedHash(t *testing.T) {
	store := &fakeStore{}
	gateway := newGateway(t, respond(http.StatusOK, userJSON(7, "alice", "not-a-hash")))
	response := send(newHandler(gateway.url, store), loginRequest("alice", testPassword))
	assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
	assertNoWrite(t, store)
}

// TC11
func TestLoginStoreFailure(t *testing.T) {
	store := &fakeStore{saveErr: errors.New(storeFailure)}
	response := send(newHandler(newGateway(t, serveAlice()).url, store), loginRequest("alice", testPassword))
	assertJSON(t, response, http.StatusInternalServerError, internalErrorBody)
	if len(store.saved) != 1 {
		t.Errorf("store writes = %d, want 1", len(store.saved))
	}
}

// TC12
func TestIntrospectPythonToken(t *testing.T) {
	handler := newHandler("", storeWith(map[string]string{pythonToken: "7"}))
	response := send(handler, introspectRequest("Bearer "+pythonToken))
	assertJSON(t, response, http.StatusOK, aliceActiveBody)
	if got := strings.TrimSpace(response.Body.String()); got != aliceActiveBody {
		t.Errorf("raw body = %s, want %s", got, aliceActiveBody)
	}
}

// TC13
func TestIntrospectUnknownToken(t *testing.T) {
	for name, live := range map[string]map[string]string{
		"absent":      {},
		"empty value": {pythonToken: ""},
	} {
		t.Run(name, func(t *testing.T) {
			response := send(newHandler("", storeWith(live)), introspectRequest("Bearer "+pythonToken))
			assertJSON(t, response, http.StatusUnauthorized, tokenNotFoundBody)
		})
	}
}

// TC15
func TestIntrospectAuthorizationHeader(t *testing.T) {
	for _, header := range []string{"", "Basic x", pythonToken} {
		t.Run("rejected "+header, func(t *testing.T) {
			store := storeWith(map[string]string{pythonToken: "7"})
			response := send(newHandler("", store), introspectRequest(header))
			assertJSON(t, response, http.StatusUnauthorized, `{"detail":"Not authenticated"}`)
			if got := response.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate = %q, want Bearer", got)
			}
			if len(store.lookups) != 0 {
				t.Errorf("the store was asked for %q", store.lookups)
			}
		})
	}
	for _, header := range []string{"bearer " + pythonToken, "Bearer   " + pythonToken} {
		t.Run("accepted "+header, func(t *testing.T) {
			handler := newHandler("", storeWith(map[string]string{pythonToken: "7"}))
			assertJSON(t, send(handler, introspectRequest(header)), http.StatusOK, aliceActiveBody)
		})
	}
	t.Run("no token", func(t *testing.T) {
		handler := newHandler("", storeWith(map[string]string{pythonToken: "7"}))
		if response := send(handler, introspectRequest("Bearer")); response.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", response.Code)
		}
	})
}

// TC16
func TestIntrospectStoreFailure(t *testing.T) {
	store := &fakeStore{findErr: errors.New(storeFailure)}
	response := send(newHandler("", store), introspectRequest("Bearer "+pythonToken))
	if response.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", response.Code)
	}
	body, ok := decode(t, response.Body.String()).(map[string]any)
	if !ok {
		t.Fatalf("body is not an object: %s", response.Body)
	}
	if body["active"] == true {
		t.Errorf("the token was reported active: %s", response.Body)
	}
	if strings.Contains(response.Body.String(), "secret-cache") {
		t.Errorf("the body reveals the store error: %s", response.Body)
	}
}

// TC17
func TestTokensBelongToTheirUser(t *testing.T) {
	gateway := newGateway(t, serveUsers(map[string]string{
		"alice": userJSON(7, "alice", testHash),
		"bob":   userJSON(8, "bob", hashPassword(t, "secret2")),
	}))
	store := &fakeStore{}
	handler := newHandler(gateway.url, store)
	first := issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	second := issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	bob := issuedToken(t, send(handler, loginRequest("bob", "secret2")))

	if first == second {
		t.Error("two logins gave the same token")
	}
	for token, want := range map[string]string{
		first: aliceActiveBody, second: aliceActiveBody, bob: `{"active":true,"id":"8"}`,
	} {
		assertJSON(t, send(handler, introspectRequest("Bearer "+token)), http.StatusOK, want)
	}

	aliceParts, bobParts := strings.Split(first, "."), strings.Split(bob, ".")
	swapped := strings.Join([]string{aliceParts[0], bobParts[1], aliceParts[2]}, ".")
	store.live[swapped] = "8"
	assertRejected(t, send(handler, introspectRequest("Bearer "+swapped)))
}

// TC18
func TestRoutes(t *testing.T) {
	store := storeWith(map[string]string{pythonToken: "7"})
	handler := newHandler(newGateway(t, serveAlice()).url, store)
	for _, prefix := range []string{"", "/api/authorization-server"} {
		t.Run("prefix "+prefix, func(t *testing.T) {
			response := send(handler, httptest.NewRequest(http.MethodGet, prefix+"/", nil))
			assertJSON(
				t, response, http.StatusOK,
				`{"version":"1.2.3","root_path":"/api/authorization-server"}`,
			)
			issuedToken(t, send(
				handler, postRequest(prefix+"/token", formType, "username=alice&password=secret1"),
			))
			request := httptest.NewRequest(http.MethodPost, prefix+"/introspect", nil)
			request.Header.Set("Authorization", "Bearer "+pythonToken)
			assertJSON(t, send(handler, request), http.StatusOK, aliceActiveBody)

			for _, path := range []string{"/token", "/introspect", "/logout"} {
				response := send(handler, httptest.NewRequest(http.MethodGet, prefix+path, nil))
				if response.Code != http.StatusMethodNotAllowed {
					t.Errorf("GET %s = %d, want 405", path, response.Code)
				}
				if allow := response.Header().Get("Allow"); !strings.Contains(allow, http.MethodPost) {
					t.Errorf("GET %s: Allow = %q, want POST in it", path, allow)
				}
			}
			for _, request := range []*http.Request{
				httptest.NewRequest(http.MethodGet, prefix+"/x", nil),
				postRequest(prefix+"/token/", formType, "username=alice&password=secret1"),
			} {
				response := send(handler, request)
				if response.Code != http.StatusNotFound {
					t.Errorf("%s %s = %d, want 404", request.Method, request.URL, response.Code)
				}
				if location := response.Header().Get("Location"); location != "" {
					t.Errorf("%s redirects to %q", request.URL, location)
				}
			}
			response = send(handler, httptest.NewRequest(http.MethodOptions, prefix+"/token", nil))
			if response.Code != http.StatusNoContent {
				t.Errorf("OPTIONS /token = %d, want 204", response.Code)
			}
		})
	}
}

func preflight(origin string) *http.Request {
	request := httptest.NewRequest(http.MethodOptions, "/token", nil)
	request.Header.Set("Origin", origin)
	request.Header.Set("Access-Control-Request-Method", http.MethodPost)
	request.Header.Set("Access-Control-Request-Headers", "authorization")
	return request
}

// TC19
func TestCORSAllowedOrigin(t *testing.T) {
	handler := newHandler(newGateway(t, serveAlice()).url, &fakeStore{})
	for _, origin := range []string{"https://receipt-tracker.lan", "http://localhost:8003"} {
		t.Run(origin, func(t *testing.T) {
			response := send(handler, preflight(origin))
			if response.Code != http.StatusOK {
				t.Errorf("preflight = %d, want 200", response.Code)
			}
			header := response.Header()
			if got := header.Get("Access-Control-Allow-Origin"); got != origin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, origin)
			}
			if got := header.Get("Access-Control-Allow-Credentials"); got != "true" {
				t.Errorf("Access-Control-Allow-Credentials = %q, want true", got)
			}
			if got := header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, http.MethodPost) {
				t.Errorf("Access-Control-Allow-Methods = %q, want POST in it", got)
			}
			got := strings.ToLower(header.Get("Access-Control-Allow-Headers"))
			if !strings.Contains(got, "authorization") {
				t.Errorf("Access-Control-Allow-Headers = %q, want authorization in it", got)
			}

			for password, status := range map[string]int{
				testPassword: http.StatusOK, "wrong": http.StatusUnauthorized,
			} {
				request := loginRequest("alice", password)
				request.Header.Set("Origin", origin)
				response := send(handler, request)
				if response.Code != status {
					t.Errorf("login = %d, want %d", response.Code, status)
				}
				if got := response.Header().Get("Access-Control-Allow-Origin"); got != origin {
					t.Errorf("status %d: Access-Control-Allow-Origin = %q, want %q", status, got, origin)
				}
			}
		})
	}
}

// TC19
func TestCORSOtherOrigin(t *testing.T) {
	handler := newHandler(newGateway(t, serveAlice()).url, &fakeStore{})
	response := send(handler, preflight("http://evil.example"))
	if response.Code != http.StatusBadRequest {
		t.Errorf("preflight = %d, want 400", response.Code)
	}
	request := loginRequest("alice", testPassword)
	request.Header.Set("Origin", "http://evil.example")
	for _, response := range []*httptest.ResponseRecorder{response, send(handler, request)} {
		if got, ok := response.Header()["Access-Control-Allow-Origin"]; ok {
			t.Errorf("Access-Control-Allow-Origin = %q, want none", got)
		}
	}
}

// TC20. It replaces the default logger, so no test in this package may run in parallel.
func TestLogsHoldNoSecrets(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	const wrongPassword, unknownUserPassword = "wrong-password-1", "wrong-password-2"
	forged := pythonToken[:strings.LastIndex(pythonToken, ".")+1] + "Zm9yZ2VkLXNpZ25hdHVyZQ"
	store := storeWith(map[string]string{pythonToken: "7", forged: "7"})
	gatewayURL := newGateway(t, serveAlice()).url
	handler := newHandler(gatewayURL, store)
	failingStore := &fakeStore{saveErr: errors.New(storeFailure), findErr: errors.New(storeFailure)}
	failing := newHandler(gatewayURL, failingStore)
	broken := func(status int, body string) http.Handler {
		return newHandler(newGateway(t, withExpiry(respond(status, body))).url, &fakeStore{})
	}
	noSettings := newHandler(newGateway(t, withSettings(
		respond(http.StatusInternalServerError, upstreamError), serveAlice())).url, &fakeStore{})

	issued := issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	steps := []struct {
		name    string
		handler http.Handler
		request *http.Request
		status  int
	}{
		{"wrong password", handler, loginRequest("alice", wrongPassword), 401},
		{"unknown user", handler, loginRequest("bob", unknownUserPassword), 401},
		{"gateway error", broken(500, testHash), loginRequest("alice", testPassword), 500},
		{"gateway sends no JSON", broken(200, testHash), loginRequest("alice", testPassword), 500},
		{
			"gateway sends a wrong type", broken(200, fmt.Sprintf(`{"id":%q}`, testHash)),
			loginRequest("alice", testPassword), 500,
		},
		{
			"malformed hash", broken(200, userJSON(7, "alice", testHash[:20])),
			loginRequest("alice", testPassword), 401,
		},
		{"config-store error", noSettings, loginRequest("alice", testPassword), 500},
		{"store write failure", failing, loginRequest("alice", testPassword), 500},
		{"live token", handler, introspectRequest("Bearer " + issued), 200},
		{"live Python token", handler, introspectRequest("Bearer " + pythonToken), 200},
		{"forged token", handler, introspectRequest("Bearer " + forged), 401},
		{"unknown token", handler, introspectRequest("Bearer " + issued + "x"), 401},
		{"store read failure", failing, introspectRequest("Bearer " + pythonToken), 500},
	}
	for _, step := range steps {
		if response := send(step.handler, step.request); response.Code != step.status {
			t.Errorf("%s: status = %d, want %d", step.name, response.Code, step.status)
		}
	}

	output := logs.String()
	if output == "" {
		t.Fatal("nothing was logged")
	}
	secrets := []string{testPassword, wrongPassword, unknownUserPassword, testHash, "$2", testKey}
	tokens := []string{issued, pythonToken, forged}
	for _, saved := range failingStore.saved {
		tokens = append(tokens, saved.token)
	}
	if len(tokens) != 4 {
		t.Fatalf("got %d tokens to look for, want 4", len(tokens))
	}
	for _, token := range tokens {
		secrets = append(secrets, token, token[strings.LastIndex(token, ".")+1:])
	}
	for _, secret := range secrets {
		if strings.Contains(output, secret) {
			t.Errorf("the logs contain %q:\n%s", secret, output)
		}
	}
}

// deadlineFinder records how much time each lookup is given. It knows no users.
type deadlineFinder struct {
	deadlines []time.Duration
}

func (f *deadlineFinder) GetUser(ctx context.Context, _ string) (user, error) {
	remaining := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		remaining = time.Until(deadline)
	}
	f.deadlines = append(f.deadlines, remaining)
	return user{}, errUserNotFound
}

// TC22
func TestUserLookupHasDeadline(t *testing.T) {
	users := &deadlineFinder{}
	handler := newAPI(configuration{hashingKey: testKey}, users, settingsClient{}, &fakeStore{})
	response := send(handler, loginRequest("alice", testPassword))
	assertJSON(t, response, http.StatusUnauthorized, invalidCredentialsBody)
	if len(users.deadlines) != 1 {
		t.Fatalf("lookups = %d, want 1", len(users.deadlines))
	}
	if remaining := users.deadlines[0]; remaining <= 0 || remaining > requestTimeout {
		t.Errorf("time left = %v, want above 0 and at most %v", remaining, requestTimeout)
	}
}

// TC22
func TestStoreCallsHaveDeadline(t *testing.T) {
	store := &fakeStore{}
	handler := newHandler(newGateway(t, serveAlice()).url, store)
	token := issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	send(handler, introspectRequest("Bearer "+token))
	if len(store.deadlines) != 2 {
		t.Fatalf("store calls = %d, want 2", len(store.deadlines))
	}
	for _, remaining := range store.deadlines {
		if remaining <= 0 || remaining > requestTimeout {
			t.Errorf("time left = %v, want above 0 and at most %v", remaining, requestTimeout)
		}
	}
}
