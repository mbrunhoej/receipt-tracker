package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"common/authentication"
	"config-store/src/db"
)

const (
	formType       = "application/x-www-form-urlencoded"
	storeErrorText = "connection to postgres-internal refused"
)

var errStore = errors.New(storeErrorText)

// fakeStore replaces the database. Like it, it keeps the settings of each owner apart.
type fakeStore struct {
	mu        sync.Mutex
	system    db.Settings
	users     map[string]db.Settings
	err       error           // Returned by every call.
	systemErr error           // Returned only when the system settings are read.
	deadlines []time.Duration // One for every call.
}

func (s *fakeStore) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.deadlines)
}

func (s *fakeStore) setSystem(settings db.Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.system = settings
}

func (s *fakeStore) SystemSettings(ctx context.Context) (db.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadlines = append(s.deadlines, timeLeft(ctx))
	if err := errors.Join(s.err, s.systemErr); err != nil {
		return nil, err
	}
	return maps.Clone(s.system), nil
}

func (s *fakeStore) UserSettings(ctx context.Context, ownerID string) (db.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadlines = append(s.deadlines, timeLeft(ctx))
	if s.err != nil {
		return nil, s.err
	}
	return maps.Clone(s.users[ownerID]), nil
}

// SaveUserSettings keeps the owner's other settings, as the database does.
func (s *fakeStore) SaveUserSettings(
	ctx context.Context, ownerID string, settings db.Settings,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadlines = append(s.deadlines, timeLeft(ctx))
	if s.err != nil {
		return s.err
	}
	if s.users == nil {
		s.users = map[string]db.Settings{}
	}
	if s.users[ownerID] == nil {
		s.users[ownerID] = db.Settings{}
	}
	maps.Copy(s.users[ownerID], settings)
	return nil
}

func months(complaint, warranty int) db.Settings {
	return db.Settings{complaintKey: strconv.Itoa(complaint), warrantyKey: strconv.Itoa(warranty)}
}

// system returns every system setting. The storage quota is always 500 and the number of accounts 20.
func system(complaint, warranty int, tokenExpire int64) db.Settings {
	settings := months(complaint, warranty)
	settings[tokenKey] = strconv.FormatInt(tokenExpire, 10)
	settings[quotaKey], settings[accountsKey] = "500", "20"
	return settings
}

// newStore returns a store with the system settings 12, 24 and 3600, and none of any user.
func newStore() *fakeStore {
	return &fakeStore{system: system(12, 24, 3600)}
}

// acceptAll replaces the token check and says every token belongs to user 7.
type acceptAll struct{}

func (acceptAll) ValidateToken(context.Context, string) (string, error) {
	return "7", nil
}

func newTestAPI(store settingsStore, tokens authentication.TokenValidator) http.Handler {
	return newAPI(configuration{rootPath: "/api/config-store", version: "1.2.3"}, store, tokens)
}

func serve(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func sendWith(
	store settingsStore, tokens authentication.TokenValidator, request *http.Request,
) *httptest.ResponseRecorder {
	return serve(newTestAPI(store, tokens), request)
}

// send sends the request as user 7.
func send(store settingsStore, request *http.Request) *httptest.ResponseRecorder {
	return sendWith(store, acceptAll{}, authorized(request))
}

func withAuthorization(request *http.Request, value string) *http.Request {
	request.Header.Set("Authorization", value)
	return request
}

func authorized(request *http.Request) *http.Request {
	return withAuthorization(request, "Bearer tok-1")
}

func get(path string) *http.Request {
	return httptest.NewRequest(http.MethodGet, path, nil)
}

func formRequest(method, path, contentType, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	return request
}

func multipartBody(t *testing.T, fields [][2]string) (contentType, body string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return writer.FormDataContentType(), buffer.String()
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	options := &slog.HandlerOptions{Level: slog.LevelDebug}
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, options)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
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

// assertError checks for a JSON body with a non-empty error.
func assertError(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Errorf("status = %d, want %d", response.Code, status)
	}
	body, _ := decode(t, response.Body.String()).(map[string]any)
	if message, _ := body["error"].(string); message == "" {
		t.Errorf("body has no error message: %s", response.Body)
	}
}

func assertStoreUnused(t *testing.T, store *fakeStore) {
	t.Helper()
	if calls := store.calls(); calls != 0 {
		t.Errorf("store calls = %d, want 0", calls)
	}
}

func assertSystem(
	t *testing.T, response *httptest.ResponseRecorder, complaint, warranty int, tokenExpire int64,
) {
	t.Helper()
	assertJSON(t, response, http.StatusOK, fmt.Sprintf(
		`{"status":"success","rightOfComplaintMonths":%d,"warrantyMonths":%d,"tokenExpireSeconds":%d,"storageQuotaMib":500,"maxAccounts":20}`,
		complaint, warranty, tokenExpire))
}

// TC3
func TestSystemSettingsNeedNoToken(t *testing.T) {
	t.Parallel()
	for name, authorization := range map[string]string{"no token": "", "rejected token": "Bearer tok-1"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusUnauthorized, "")
			request := get("/system")
			if authorization != "" {
				request.Header.Set("Authorization", authorization)
			}
			store := &fakeStore{system: system(7, 31, 60)}
			assertSystem(t, sendThrough(store, gateway.URL, request), 7, 31, 60)
			if got := gateway.received(); len(got) != 0 {
				t.Errorf("introspection was called: %q", got)
			}
		})
	}
}

// TC39
func TestStorageQuotaIsASystemSetting(t *testing.T) {
	t.Parallel()
	settings := system(12, 24, 3600)
	settings[quotaKey] = "7"
	for path, want := range map[string]any{"/system": float64(7), "/settings": nil} {
		response := send(&fakeStore{system: settings}, get(path))
		body, ok := decode(t, response.Body.String()).(map[string]any)
		if !ok || response.Code != http.StatusOK {
			t.Fatalf("%s = %d %s, want 200 and an object", path, response.Code, response.Body)
		}
		if got := body["storageQuotaMib"]; got != want {
			t.Errorf("%s: storageQuotaMib = %v, want %v", path, got, want)
		}
	}
}

// TC80
func TestAccountLimitIsASystemSetting(t *testing.T) {
	t.Parallel()
	settings := system(12, 24, 3600)
	settings[accountsKey] = "7"
	for path, want := range map[string]any{"/system": float64(7), "/settings": nil} {
		response := send(&fakeStore{system: settings}, get(path))
		body, ok := decode(t, response.Body.String()).(map[string]any)
		if !ok || response.Code != http.StatusOK {
			t.Fatalf("%s = %d %s, want 200 and an object", path, response.Code, response.Body)
		}
		if got := body["maxAccounts"]; got != want {
			t.Errorf("%s: maxAccounts = %v, want %v", path, got, want)
		}
	}
}

// TC4
func TestSystemSettingsAreReadEachTime(t *testing.T) {
	t.Parallel()
	store := newStore()
	handler := newTestAPI(store, acceptAll{})
	assertSystem(t, serve(handler, get("/system")), 12, 24, 3600)
	store.setSystem(system(0, 0, 0))
	assertSystem(t, serve(handler, get("/system")), 0, 0, 0)
	store.setSystem(system(1200, 1200, 4294967295))
	assertSystem(t, serve(handler, get("/system")), 1200, 1200, 4294967295)
}

// TC5: assertJSON compares the whole body, so the stored value cannot be in it.
func TestInvalidStoredSystemSettings(t *testing.T) {
	t.Parallel()
	for key, tooLarge := range map[string]string{
		complaintKey: "1201", warrantyKey: "1201", tokenKey: "4294967296", quotaKey: "4294967296",
		accountsKey: "4294967296",
	} {
		missing := system(12, 24, 3600)
		delete(missing, key)
		stored := map[string]db.Settings{"missing": missing}
		for _, value := range []string{"", "abc", tooLarge} {
			settings := system(12, 24, 3600)
			settings[key] = value
			stored["value "+value] = settings
		}
		for name, settings := range stored {
			t.Run(key+" "+name, func(t *testing.T) {
				t.Parallel()
				response := send(&fakeStore{system: settings}, get("/system"))
				assertJSON(t, response, http.StatusInternalServerError, internalFailure)
			})
		}
	}
}

// TC6
func TestSystemSettingsMethods(t *testing.T) {
	t.Parallel()
	form := settingsForm("6", "60") + "&tokenExpireSeconds=60"
	for _, method := range []string{http.MethodPut, http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			response := send(store, formRequest(method, "/system", formType, form))
			assertJSON(t, response, http.StatusMethodNotAllowed, `{"detail":"Method Not Allowed"}`)
			if got := response.Header().Get("Allow"); got != "GET, HEAD" {
				t.Errorf("Allow = %q, want GET, HEAD", got)
			}
			assertStoreUnused(t, store)
		})
	}
	t.Run(http.MethodHead, func(t *testing.T) {
		t.Parallel()
		response := sendWith(newStore(), acceptAll{}, httptest.NewRequest(http.MethodHead, "/system", nil))
		if response.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", response.Code)
		}
	})
}

// storeRequests returns a valid request for every route that uses the store.
func storeRequests() map[string]*http.Request {
	requests := protectedRequests()
	requests["get system"] = get("/system")
	return requests
}

// Shared behaviour: assertJSON compares the whole body, so the store's error cannot be in it.
func TestStoreErrors(t *testing.T) {
	t.Parallel()
	for name, request := range storeRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			store.err = errStore
			assertJSON(t, send(store, request), http.StatusInternalServerError, internalFailure)
		})
	}
	// The second of the two reads fails.
	t.Run("get settings without system settings", func(t *testing.T) {
		t.Parallel()
		store := newStore()
		store.systemErr = errStore
		response := send(store, get("/settings"))
		assertJSON(t, response, http.StatusInternalServerError, internalFailure)
	})
}

// Shared behaviour
func TestStoreCallsHaveDeadline(t *testing.T) {
	t.Parallel()
	for name, request := range storeRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			send(store, request)
			most := 1
			if name == "get settings" { // Those of the user and of the system.
				most = 2
			}
			if calls := len(store.deadlines); calls < 1 || calls > most {
				t.Fatalf("store calls = %d, want 1 to %d", calls, most)
			}
			for _, left := range store.deadlines {
				if left <= 0 || left > requestTimeout {
					t.Errorf("time left = %v, want between 0 and %v", left, requestTimeout)
				}
			}
		})
	}
}

// Shared behaviour
func TestRoot(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusUnauthorized, "")
	store := &fakeStore{err: errStore}
	want := `{"version":"1.2.3","root_path":"/api/config-store"}`
	assertJSON(t, sendThrough(store, gateway.URL, get("/")), http.StatusOK, want)
	assertStoreUnused(t, store)
	if got := gateway.received(); len(got) != 0 {
		t.Errorf("introspection was called: %q", got)
	}
}

// Shared behaviour
func TestRootPath(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"", "/api/config-store"} {
		t.Run("prefix "+prefix, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			want := `{"version":"1.2.3","root_path":"/api/config-store"}`
			assertJSON(t, send(store, get(prefix+"/")), http.StatusOK, want)
			assertSystem(t, send(store, get(prefix+"/system")), 12, 24, 3600)
			assertSettings(t, send(store, get(prefix+"/settings")), 12, 24)
			put := putRequest(prefix+"/settings", formType, settingsForm("6", "60"))
			assertSettings(t, send(store, put), 6, 60)
			assertSettings(t, send(store, get(prefix+"/settings")), 6, 60)
		})
	}
}

// Shared behaviour
func TestUnknownRoutes(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/nope", "/settings/", "/system/"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			assertJSON(t, send(store, get(path)), http.StatusNotFound, `{"detail":"Not Found"}`)
			assertStoreUnused(t, store)
		})
	}
}

// ST13, and the shared behaviour for a disallowed origin
func TestSettingsPreflight(t *testing.T) {
	t.Parallel()
	const allowed = "https://receipt-tracker.lan"
	for _, test := range []struct {
		name, origin             string
		status                   int
		allowOrigin, credentials string
	}{
		{"allowed", allowed, http.StatusOK, allowed, "true"},
		{"disallowed", "https://evil.example", http.StatusBadRequest, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(http.MethodOptions, "/settings", nil)
			request.Header.Set("Origin", test.origin)
			request.Header.Set("Access-Control-Request-Method", http.MethodPut)
			request.Header.Set("Access-Control-Request-Headers", "authorization")
			gateway := newGateway(t, http.StatusUnauthorized, "")
			store := newStore()
			response := sendThrough(store, gateway.URL, request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			assertStoreUnused(t, store)
			header := response.Header()
			if got := header.Get("Access-Control-Allow-Origin"); got != test.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, test.allowOrigin)
			}
			if got := header.Get("Access-Control-Allow-Credentials"); got != test.credentials {
				t.Errorf("Access-Control-Allow-Credentials = %q, want %q", got, test.credentials)
			}
			if test.status != http.StatusOK {
				return
			}
			list := header.Get("Access-Control-Allow-Methods")
			methods := strings.Split(strings.ReplaceAll(list, " ", ""), ",")
			for _, method := range []string{http.MethodPut, http.MethodGet} {
				if !slices.Contains(methods, method) {
					t.Errorf("Access-Control-Allow-Methods = %q, want %s in it", list, method)
				}
			}
			if slices.Contains(methods, http.MethodPost) {
				t.Errorf("Access-Control-Allow-Methods = %q, want no POST in it", list)
			}
			if got := header.Get("Access-Control-Allow-Headers"); !strings.Contains(got, "authorization") {
				t.Errorf("Access-Control-Allow-Headers = %q, want authorization in it", got)
			}
		})
	}
}
