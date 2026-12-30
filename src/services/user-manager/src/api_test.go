package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"common/servicekey"
	"user-manager/src/db"
)

const (
	testPassword   = "secret123"
	testServiceKey = "test-service-key-of-32-characters"
	testHash       = "$2b$12$abcdefghijklmnopqrstuv"
	formType       = "application/x-www-form-urlencoded"
	storeErrorText = "connection to postgres-internal refused"
)

var errStore = errors.New(storeErrorText)

// fakeStore replaces the database. Lookups are exact, as they are in Postgres.
type fakeStore struct {
	mu        sync.Mutex
	users     map[string]db.User
	count     int64
	err       error
	countErr  error // Apart from err, because a registration counts before it inserts.
	inserted  []db.User
	lookups   []string
	deadlines []time.Duration
}

func (s *fakeStore) record(ctx context.Context) {
	remaining := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		remaining = time.Until(deadline)
	}
	s.deadlines = append(s.deadlines, remaining)
}

func (s *fakeStore) CountUsers(ctx context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx)
	return s.count, s.countErr
}

func (s *fakeStore) InsertUser(ctx context.Context, username, passwordHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx)
	s.inserted = append(s.inserted, db.User{Username: username, PasswordHash: passwordHash})
	return s.err
}

func (s *fakeStore) GetUser(ctx context.Context, username string) (db.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx)
	s.lookups = append(s.lookups, username)
	if s.err != nil {
		return db.User{}, s.err
	}
	user, ok := s.users[username]
	if !ok {
		return db.User{}, db.ErrUserNotFound
	}
	return user, nil
}

// fakeLimit replaces config-store. It counts how often it is asked.
type fakeLimit struct {
	allowed int64
	asked   atomic.Int32
}

func (l *fakeLimit) MaxAccounts(context.Context) (int64, error) {
	l.asked.Add(1)
	return l.allowed, nil
}

// unlimited allows more accounts than any test has.
func unlimited() *fakeLimit { return &fakeLimit{allowed: 1 << 32} }

func send(store userStore, request *http.Request) *httptest.ResponseRecorder {
	config := configuration{rootPath: "/api/user-manager", version: "1.2.3", serviceKey: testServiceKey}
	recorder := httptest.NewRecorder()
	newAPI(config, store, unlimited()).ServeHTTP(recorder, request)
	return recorder
}

func postRequest(path, contentType, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	return request
}

func registration(username, password string) *http.Request {
	form := url.Values{"username": {username}, "password": {password}}
	return postRequest("/user", formType, form.Encode())
}

func multipartBody(t *testing.T, username, password string) (contentType, body string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, field := range [][2]string{{"username", username}, {"password", password}} {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return writer.FormDataContentType(), buffer.String()
}

func get(path string) *http.Request {
	return httptest.NewRequest(http.MethodGet, path, nil)
}

// lookup is a request from another service, which has the key.
func lookup(path string) *http.Request {
	request := get(path)
	request.Header.Set(servicekey.Header, testServiceKey)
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

func errorBody(t *testing.T, message string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"error": message})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func assertNotStored(t *testing.T, store *fakeStore) {
	t.Helper()
	if len(store.inserted) != 0 {
		t.Errorf("a user was stored: %q", store.inserted[0].Username)
	}
}

// assertStored checks for exactly one insert, whose hash verifies against the password.
func assertStored(t *testing.T, store *fakeStore, username, password string) {
	t.Helper()
	if len(store.inserted) != 1 {
		t.Fatalf("inserts = %d, want 1", len(store.inserted))
	}
	user := store.inserted[0]
	if user.Username != username {
		t.Errorf("stored username = %q, want %q", user.Username, username)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		t.Errorf("the stored hash does not verify: %v", err)
	}
}

func TestCreateUser(t *testing.T) {
	t.Parallel()
	multipartType, multipartForm := multipartBody(t, "alice", testPassword)
	special := `a;b&c=%+é`
	bytes72 := strings.Repeat("é", 36)
	tests := []struct {
		name     string
		request  *http.Request
		username string
		password string
	}{
		// TC1
		{"urlencoded", registration("alice", testPassword), "alice", testPassword},
		// TC20
		{"mixed case", registration("Alice", testPassword), "Alice", testPassword},
		// TC2
		{"multipart", postRequest("/user", multipartType, multipartForm), "alice", testPassword},
		// TC3
		{"special characters", registration("alice", special), "alice", special},
		// TC13
		{"72 byte password", registration("alice", bytes72), "alice", bytes72},
		// TC23
		{
			"root path",
			postRequest("/api/user-manager/user", formType, "username=alice&password=secret123"),
			"alice", testPassword,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			assertJSON(t, send(store, test.request), http.StatusOK, `{"result":"success"}`)
			assertStored(t, store, test.username, test.password)
		})
	}
}

// TC1
func TestCreateUserHash(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	send(store, registration("alice", testPassword))
	assertStored(t, store, "alice", testPassword)
	hash := []byte(store.inserted[0].PasswordHash)
	if err := bcrypt.CompareHashAndPassword(hash, []byte("secret2")); err == nil {
		t.Error("the hash verifies against another password")
	}
	if cost, err := bcrypt.Cost(hash); err != nil || cost != 12 {
		t.Errorf("cost = %d, %v, want 12", cost, err)
	}
}

func TestCreateUserMissingFields(t *testing.T) {
	t.Parallel()
	const username = `{"type":"missing","loc":["body","username"],"msg":"Field required","input":null}`
	const password = `{"type":"missing","loc":["body","password"],"msg":"Field required","input":null}`
	const both = username + "," + password
	tests := []struct {
		name    string
		request *http.Request
		want    string
	}{
		// TC4
		{"no password", postRequest("/user", formType, "username=alice"), password},
		{"no username", postRequest("/user", formType, "password=secret1"), username},
		// TC5
		{"empty values", postRequest("/user", formType, "username=&password="), both},
		// TC6
		{
			"JSON body",
			postRequest("/user", "application/json", `{"username":"alice","password":"secret1"}`),
			both,
		},
		{"empty body without Content-Type", postRequest("/user", "", ""), both},
		// TC7
		{"query string", postRequest("/user?username=alice&password=secret1", "", ""), both},
		{
			"query string with form type",
			postRequest("/user?username=alice&password=secret1", formType, ""),
			both,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, test.request)
			assertJSON(t, response, http.StatusUnprocessableEntity, `{"detail":[`+test.want+`]}`)
			assertNotStored(t, store)
		})
	}
}

func TestCreateUserInvalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, username, password, want string
	}{
		// TC8
		{"underscore", "bad_name", testPassword, "400: Username must be alpha numeric."},
		{"space inside", "al ice", testPassword, "400: Username must be alpha numeric."},
		{"only a space", " ", testPassword, "400: Username must be alpha numeric."},
		{"digit", "1", testPassword, "400: Username must start with a letter."},
		{
			"one letter", "a", testPassword,
			"400: Username must have a lenght of at least 2 digits.",
		},
		{
			"15 letters", strings.Repeat("a", 15), testPassword,
			"400: Username must have a lenght of maximum 14 digits.",
		},
		// TC12
		{
			"short password", "alice", "12345",
			"400: Password must have a lenght of at least 8 digits.",
		},
		// TC14
		{"both invalid", "bad_name", "a b", "400: Username must be alpha numeric."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, registration(test.username, test.password))
			assertJSON(t, response, http.StatusBadRequest, errorBody(t, test.want))
			assertNotStored(t, store)
		})
	}
}

// TC13
func TestCreateUserPasswordOver72Bytes(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	response := send(store, registration("alice", strings.Repeat("é", 37)))
	if response.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", response.Code)
	}
	body, ok := decode(t, response.Body.String()).(map[string]any)
	if message, isText := body["error"].(string); !ok || !isText || message == "" {
		t.Errorf("body has no error message: %s", response.Body)
	}
	assertNotStored(t, store)
}

// TC15
func TestCreateUserDuplicate(t *testing.T) {
	t.Parallel()
	response := send(&fakeStore{err: db.ErrUserExists}, registration("alice", testPassword))
	assertJSON(t, response, http.StatusBadRequest, `{"error":"400: Username already exists."}`)
	if strings.Contains(response.Body.String(), "$2") {
		t.Errorf("the body contains a bcrypt hash: %s", response.Body)
	}
}

func TestStoreErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		request *http.Request
	}{
		// TC16: deliberately different from the Python version.
		{"insert", registration("alice", testPassword)},
		// TC22
		{"count", get("/")},
		// TC29
		{"lookup", lookup("/user/alice")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{err: errStore}
			if test.name == "count" {
				store = &fakeStore{countErr: errStore}
			}
			response := send(store, test.request)
			want := `{"error":"Internal server error."}`
			assertJSON(t, response, http.StatusInternalServerError, want)
			if strings.Contains(response.Body.String(), storeErrorText) {
				t.Errorf("the body contains the store's error: %s", response.Body)
			}
		})
	}
}

func TestGetUser(t *testing.T) {
	t.Parallel()
	alice := db.User{ID: 7, Username: "alice", PasswordHash: testHash}
	const found = `{"id":7,"username":"alice","password_hash":"` + testHash + `"}`
	tests := []struct {
		name, path string
		stored     db.User
		lookup     string
		status     int
		want       string
	}{
		// TC17
		{"found", "/user/alice", alice, "alice", http.StatusOK, found},
		// TC18
		{
			"unknown", "/user/nobody", alice, "nobody", http.StatusNotFound,
			`{"error":"User nobody not found."}`,
		},
		// TC19
		{
			"escaped", "/user/%C3%A5sa", db.User{ID: 8, Username: "åsa", PasswordHash: "h"}, "åsa",
			http.StatusOK, `{"id":8,"username":"åsa","password_hash":"h"}`,
		},
		// TC20
		{
			"mixed case", "/user/Alice", db.User{ID: 9, Username: "Alice", PasswordHash: "h"}, "Alice",
			http.StatusOK, `{"id":9,"username":"Alice","password_hash":"h"}`,
		},
		{
			"other case", "/user/alice", db.User{ID: 9, Username: "Alice"}, "alice",
			http.StatusNotFound, `{"error":"User alice not found."}`,
		},
		// TC23
		{"root path", "/api/user-manager/user/alice", alice, "alice", http.StatusOK, found},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{users: map[string]db.User{test.stored.Username: test.stored}}
			assertJSON(t, send(store, lookup(test.path)), test.status, test.want)
			if !reflect.DeepEqual(store.lookups, []string{test.lookup}) {
				t.Errorf("lookups = %q, want only %q", store.lookups, test.lookup)
			}
		})
	}
}

// TC21, and TC18 of the public API
func TestRoot(t *testing.T) {
	t.Parallel()
	want := `{"version":"1.2.3","root_path":"/api/user-manager"}`
	assertJSON(t, send(&fakeStore{count: 3}, get("/")), http.StatusOK, want)
}

// TC24
func TestUnknownRoutes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		request *http.Request
		status  int
		detail  string
		allow   string
	}{
		{"unknown path", get("/nothing"), http.StatusNotFound, "Not Found", ""},
		{"GET /user", get("/user"), http.StatusMethodNotAllowed, "Method Not Allowed", "POST"},
		{
			"trailing slash", postRequest("/user/", formType, "username=alice&password=secret1"),
			http.StatusNotFound, "Not Found", "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, test.request)
			assertJSON(t, response, test.status, `{"detail":"`+test.detail+`"}`)
			if got := response.Header().Get("Allow"); got != test.allow {
				t.Errorf("Allow = %q, want %q", got, test.allow)
			}
			assertNotStored(t, store)
		})
	}
}

// TC25
func TestPreflight(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, origin             string
		status                   int
		allowOrigin, credentials string
	}{
		{"allowed", "http://api.receipt-tracker.lan", 200, "http://api.receipt-tracker.lan", "true"},
		{"disallowed", "http://evil.example", 400, "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(http.MethodOptions, "/user", nil)
			request.Header.Set("Origin", test.origin)
			request.Header.Set("Access-Control-Request-Method", http.MethodPost)
			response := send(&fakeStore{}, request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			header := response.Header()
			if got := header.Get("Access-Control-Allow-Origin"); got != test.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, test.allowOrigin)
			}
			if got := header.Get("Access-Control-Allow-Credentials"); got != test.credentials {
				t.Errorf("Access-Control-Allow-Credentials = %q, want %q", got, test.credentials)
			}
			methods := header.Get("Access-Control-Allow-Methods")
			if test.status == 200 && !strings.Contains(methods, http.MethodPost) {
				t.Errorf("Access-Control-Allow-Methods = %q, want POST in it", methods)
			}
		})
	}
}

// TC26
func TestSimpleRequestOrigin(t *testing.T) {
	t.Parallel()
	const allowed = "http://api.receipt-tracker.lan"
	tests := []struct {
		name, origin string
		request      *http.Request
		status       int
		want         string
	}{
		{"allowed", allowed, get("/"), http.StatusOK, allowed},
		{"allowed on a 400", allowed, registration("bad_name", testPassword), http.StatusBadRequest, allowed},
		{"other", "http://evil.example", get("/"), http.StatusOK, ""},
		{"none", "", get("/"), http.StatusOK, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if test.origin != "" {
				test.request.Header.Set("Origin", test.origin)
			}
			response := send(&fakeStore{}, test.request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			if got := response.Header().Get("Access-Control-Allow-Origin"); got != test.want {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, test.want)
			}
		})
	}
}

// TC30
func TestCreateUserUnreadableBody(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("a", 64<<10+1)
	multipartType, multipartForm := multipartBody(t, "alice", large)
	tests := []struct {
		name    string
		request *http.Request
		status  int
	}{
		{
			"malformed urlencoded",
			postRequest("/user", formType, "username=ab%zz&password=secret1"),
			http.StatusBadRequest,
		},
		{"large urlencoded", registration("alice", large), http.StatusRequestEntityTooLarge},
		{
			"large multipart",
			postRequest("/user", multipartType, multipartForm),
			http.StatusRequestEntityTooLarge,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, test.request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d, body %s", response.Code, test.status, response.Body)
			}
			assertNotStored(t, store)
		})
	}
}

// TC31
func TestStoreCallsHaveDeadline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		request *http.Request
		calls   int
	}{
		{"insert", registration("alice", testPassword), 2}, // It counts the accounts first.
		{"count", get("/"), 1},
		{"lookup", lookup("/user/alice"), 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			send(store, test.request)
			if len(store.deadlines) != test.calls {
				t.Fatalf("store calls = %d, want %d", len(store.deadlines), test.calls)
			}
			for _, left := range store.deadlines {
				if left <= 0 || left > requestTimeout {
					t.Errorf("time left = %v, want between 0 and %v", left, requestTimeout)
				}
			}
		})
	}
}

// TC33: replaces the default logger, so it must not run in parallel.
func TestLogsHaveNoCredentials(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	options := &slog.HandlerOptions{Level: slog.LevelDebug}
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, options)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	rejected := "rejected password"
	secrets := []string{testPassword, testHash, "$2", rejected}
	for _, storeErr := range []error{nil, db.ErrUserExists, errStore} {
		store := &fakeStore{
			users: map[string]db.User{"alice": {ID: 7, Username: "alice", PasswordHash: testHash}},
			err:   storeErr,
		}
		send(store, registration("alice", testPassword))
		send(store, lookup("/user/alice"))
		if len(store.inserted) != 1 {
			t.Fatalf("inserts = %d, want 1", len(store.inserted))
		}
		secrets = append(secrets, store.inserted[0].PasswordHash)
	}
	send(&fakeStore{}, registration("bad_name", testPassword))
	send(&fakeStore{}, registration("alice", rejected))

	if !strings.Contains(logs.String(), "User created") {
		t.Fatal("no log output was captured")
	}
	for _, secret := range secrets {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the logs contain %q", secret)
		}
	}
}
