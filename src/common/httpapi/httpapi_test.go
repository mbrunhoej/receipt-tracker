package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestStripRootPath(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ rootPath, path, want string }{
		{"/api/x", "/api/x/user", "/user"},
		{"/api/x/", "/api/x/user", "/user"},
		{"/api/x", "/user", "/user"},
		{"/api/x", "/api/xy/user", "/api/xy/user"},
		{"", "/user", "/user"},
		{"/", "/user", "/user"},
	} {
		var got string
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Path })
		StripRootPath(test.rootPath, next).
			ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, test.path, nil))
		if got != test.want {
			t.Errorf("root path %q: %q became %q, want %q", test.rootPath, test.path, got, test.want)
		}
	}
}

func TestWithTimeout(t *testing.T) {
	t.Parallel()
	called := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		called = true
		deadline, ok := r.Context().Deadline()
		if left := time.Until(deadline); !ok || left <= 0 || left > time.Minute {
			t.Errorf("time left = %v, want above 0 and at most a minute", left)
		}
	})
	WithTimeout(time.Minute, next).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !called {
		t.Error("the handler was not called")
	}
}

func TestCORS(t *testing.T) {
	t.Parallel()
	const first, second = "https://one.example", "https://two.example"
	policy := CORSPolicy{Origins: []string{first, second}, Methods: "GET, POST"}
	for _, test := range []struct {
		name, method, origin, requestMethod string
		status                              int
		allowOrigin, allowMethods           string
		passedOn                            bool
	}{
		{"first origin", "GET", first, "", http.StatusTeapot, first, "", true},
		{"second origin", "GET", second, "", http.StatusTeapot, second, "", true},
		{"other origin", "GET", "https://evil.example", "", http.StatusTeapot, "", "", true},
		{"origin with a suffix", "GET", first + ".evil.example", "", http.StatusTeapot, "", "", true},
		{"null origin", "GET", "null", "", http.StatusTeapot, "", "", true},
		{"no origin", "GET", "", "", http.StatusTeapot, "", "", true},
		{"preflight", "OPTIONS", first, "POST", http.StatusOK, first, "GET, POST", false},
		{"other preflight", "OPTIONS", "https://evil.example", "POST", http.StatusBadRequest, "", "", false},
		{"plain OPTIONS", "OPTIONS", first, "", http.StatusTeapot, first, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			passedOn := false
			handler := CORS(policy, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				passedOn = true
				w.WriteHeader(http.StatusTeapot)
			}))
			request := httptest.NewRequest(test.method, "/", nil)
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if test.requestMethod != "" {
				request.Header.Set("Access-Control-Request-Method", test.requestMethod)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			credentials := ""
			if test.allowOrigin != "" {
				credentials = "true"
			}
			if response.Code != test.status || passedOn != test.passedOn {
				t.Errorf("status = %d, passed on = %v", response.Code, passedOn)
			}
			for name, want := range map[string]string{
				"Access-Control-Allow-Origin":      test.allowOrigin,
				"Access-Control-Allow-Credentials": credentials,
				"Access-Control-Allow-Methods":     test.allowMethods,
				"Vary":                             "Origin",
			} {
				if got := response.Header().Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestParseForm(t *testing.T) {
	t.Parallel()
	const urlencoded = "application/x-www-form-urlencoded"
	const multipart = "multipart/form-data; boundary=b"
	for _, test := range []struct {
		name, contentType, body string
		status                  int
	}{
		{"urlencoded", urlencoded, "name=Kettle", 0},
		{"multipart", multipart,
			"--b\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nKettle\r\n--b--\r\n", 0},
		{"malformed escape", urlencoded, "name=%zz", http.StatusBadRequest},
		{"cut off multipart", multipart,
			"--b\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nKet", http.StatusBadRequest},
		{"oversized", urlencoded, "name=" + strings.Repeat("a", 200), http.StatusRequestEntityTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(http.MethodPost, "/?name=query", strings.NewReader(test.body))
			request.Header.Set("Content-Type", test.contentType)
			problem := ParseForm(httptest.NewRecorder(), request, 100)
			if test.status != 0 {
				if problem == nil || problem.Status != test.status || problem.Message == "" {
					t.Errorf("problem = %+v, want status %d", problem, test.status)
				}
				return
			}
			if problem != nil {
				t.Fatalf("problem = %+v", problem)
			}
			if got := request.PostForm["name"]; len(got) != 1 || got[0] != "Kettle" {
				t.Errorf("PostForm name = %q, want only the body's value", got)
			}
		})
	}
}

func TestLastValue(t *testing.T) {
	t.Parallel()
	values := url.Values{"one": {"a"}, "two": {"a", "b"}}
	for name, want := range map[string]string{"none": "", "one": "a", "two": "b"} {
		if got := LastValue(values, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestResponses(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		write       func(w http.ResponseWriter)
		status      int
		allow, body string
	}{
		{"not found", func(w http.ResponseWriter) { NotFound(w, nil) },
			http.StatusNotFound, "", `{"detail":"Not Found"}`},
		{"method not allowed", func(w http.ResponseWriter) { MethodNotAllowed("GET, HEAD")(w, nil) },
			http.StatusMethodNotAllowed, "GET, HEAD", `{"detail":"Method Not Allowed"}`},
		{"missing field", func(w http.ResponseWriter) { WriteInvalid(w, MissingField("body", "name")) },
			http.StatusUnprocessableEntity, "",
			`{"detail":[{"type":"missing","loc":["body","name"],"msg":"Field required","input":null}]}`},
	} {
		response := httptest.NewRecorder()
		test.write(response)
		if response.Code != test.status || strings.TrimSpace(response.Body.String()) != test.body {
			t.Errorf("%s: %d %s", test.name, response.Code, response.Body)
		}
		if got := response.Header().Get("Allow"); got != test.allow {
			t.Errorf("%s: Allow = %q, want %q", test.name, got, test.allow)
		}
		if got := response.Header().Get("Content-Type"); got != "application/json" {
			t.Errorf("%s: Content-Type = %q", test.name, got)
		}
	}
}
