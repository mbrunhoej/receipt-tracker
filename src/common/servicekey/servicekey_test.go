package servicekey

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef"

// TC36
func TestLoad(t *testing.T) {
	t.Setenv("SERVICE_KEY", testKey)
	if key, err := Load(); key != testKey || err != nil {
		t.Errorf("32 characters: %q, %v", key, err)
	}
	for _, value := range []string{"", testKey[:31]} {
		t.Setenv("SERVICE_KEY", value)
		assertNotLoaded(t, value)
	}
	if err := os.Unsetenv("SERVICE_KEY"); err != nil {
		t.Fatal(err)
	}
	assertNotLoaded(t, "")
}

func assertNotLoaded(t *testing.T, value string) {
	t.Helper()
	key, err := Load()
	if err == nil || key != "" {
		t.Fatalf("%q was accepted as %q", value, key)
	}
	if !strings.Contains(err.Error(), "SERVICE_KEY") || value != "" && strings.Contains(err.Error(), value) {
		t.Errorf("error = %q, want the variable's name and not its value", err)
	}
}

// TC15. It replaces the default logger, so no test in this package may run in parallel.
func TestRequire(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	writeError := func(w http.ResponseWriter, status int, message string) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, message)
	}
	for _, test := range []struct {
		name, key string
		header    []string
		allowed   bool
	}{
		{"right", testKey, []string{testKey}, true},
		{"missing", testKey, nil, false},
		{"empty", testKey, []string{""}, false},
		{"wrong", testKey, []string{strings.Repeat("x", 32)}, false},
		{"prefix", testKey, []string{testKey[:31]}, false},
		{"one more character", testKey, []string{testKey + "x"}, false},
		{"other case", testKey, []string{strings.ToUpper(testKey)}, false},
		{"nothing configured, missing", "", nil, false},
		{"nothing configured, empty", "", []string{""}, false},
		{"nothing configured, some key", "", []string{testKey}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			handler := Require(test.key, writeError, func(http.ResponseWriter, *http.Request) { called = true })
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			for _, value := range test.header {
				request.Header.Add(Header, value)
			}
			response := httptest.NewRecorder()
			handler(response, request)
			if called != test.allowed {
				t.Errorf("passed on = %t, want %t", called, test.allowed)
			}
			if !test.allowed && (response.Code != 401 || response.Body.String() != "Unauthenticated") {
				t.Errorf("answer = %d %s, want 401 Unauthenticated", response.Code, response.Body)
			}
		})
	}
	// TC37
	if logs.Len() == 0 {
		t.Error("nothing was logged")
	}
	if strings.Contains(strings.ToLower(logs.String()), testKey[:31]) {
		t.Errorf("the logs contain the key: %s", &logs)
	}
}
