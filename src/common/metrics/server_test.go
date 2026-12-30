package metrics

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"common/httpapi"
)

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// requestLabels are the labels of http_requests_total, in the order Prometheus is sent them.
func requestLabels(method, route string, status int) string {
	return `code="` + strconv.Itoa(status) + `",` + routeLabels(method, route)
}

func routeLabels(method, route string) string {
	return `method="` + method + `",route="` + route + `"`
}

// exchange sends one request over a real connection and returns when the handler has finished.
func exchange(t *testing.T, handler http.Handler, method, path, body string) (int, string, error) {
	t.Helper()
	server := httptest.NewServer(handler)
	defer server.Close()
	request, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	return response.StatusCode, string(content), err
}

// Metrics TC11
func TestRecordedStatus(t *testing.T) {
	const hello = "hello"
	for _, test := range []struct {
		name, method string
		handler      http.HandlerFunc
		status       int
		sent         float64
	}{
		{"nothing written", "GET", func(http.ResponseWriter, *http.Request) {}, 200, 0},
		{"only a body", "GET", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, hello) }, 200, 5},
		{"copied body", "GET", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.Copy(w, strings.NewReader(hello))
		}, 200, 5},
		{"HEAD", "HEAD", func(http.ResponseWriter, *http.Request) {}, 200, 0},
		{"401", "GET", respond(401, hello), 401, 5},
		{"404", "GET", respond(404, hello), 404, 5},
		{"405", "POST", respond(405, hello), 405, 5},
		{"422", "POST", respond(422, hello), 422, 5},
		{"500", "GET", respond(500, hello), 500, 5},
		{"early hints", "GET", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, hello)
		}, 200, 5},
		{"HEAD of a body", "HEAD", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "5")
		}, 200, 0},
		{"304", "GET", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "5")
			w.WriteHeader(http.StatusNotModified)
		}, 304, 0},
		{"full length", "GET", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "5")
			_, _ = io.WriteString(w, hello)
		}, 200, 5},
		{"flushed", "GET", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, hello)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("flushing failed: %v", err)
			}
		}, 200, 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.Handle("/status/{id}", test.handler)
			before := scrape(t)
			status, _, err := exchange(t, Instrument(mux), test.method, "/status/7", "")
			if err != nil || status != test.status {
				t.Fatalf("got %d, %v, want %d", status, err, test.status)
			}
			labels := routeLabels(test.method, "/status/{id}")
			before.assertCounted(t, "http_requests_total",
				map[string]float64{requestLabels(test.method, "/status/{id}", test.status): 1})
			before.assertCounted(t, "http_request_duration_seconds_count", map[string]float64{labels: 1})
			sent := map[string]float64{}
			if test.sent > 0 {
				sent[labels] = test.sent
			}
			before.assertCounted(t, "http_response_body_bytes_total", sent)
			before.assertCounted(t, "http_requests_aborted_total", nil)
			before.assertCounted(t, "http_requests_in_flight", nil)
		})
	}
}

// Metrics TC8, TC11
func TestShortResponseIsAborted(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/short", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = io.WriteString(w, "hello")
	})
	before := scrape(t)
	if status, body, err := exchange(t, Instrument(mux), "GET", "/short", ""); err == nil {
		t.Errorf("got %d %q without an error, want a broken-off body", status, body)
	}
	before.assertCounted(t, "http_requests_total", map[string]float64{requestLabels("GET", "/short", 200): 1})
	before.assertCounted(t, "http_requests_aborted_total", map[string]float64{routeLabels("GET", "/short"): 1})
	before.assertCounted(t, "http_requests_in_flight", nil)
}

// Metrics TC11
func TestPreflightIsNotCounted(t *testing.T) {
	policy := httpapi.CORSPolicy{Origins: []string{"https://one.example"}, Methods: "GET"}
	handler := httpapi.CORS(policy, Instrument(http.NotFoundHandler()))
	before := scrape(t)
	for _, origin := range []string{"https://one.example", "https://other.example"} {
		request := httptest.NewRequest(http.MethodOptions, "/", nil)
		request.Header.Set("Origin", origin)
		request.Header.Set("Access-Control-Request-Method", "GET")
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}
	before.assertCounted(t, "http_requests_total", nil)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodOptions, "/", nil))
	before.assertCounted(t, "http_requests_total",
		map[string]float64{requestLabels("OPTIONS", unmatchedRoute, 404): 1})
}

// Metrics TC8, TC11
func TestPanicIsAborted(t *testing.T) {
	for _, test := range []struct {
		name    string
		handler http.HandlerFunc
		status  int
	}{
		{"before the response", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, 500},
		{"during the response", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "hel")
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		}, 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.Handle("GET /broken", test.handler)
			before := scrape(t)
			if _, body, err := exchange(t, Instrument(mux), "GET", "/broken", ""); err == nil {
				t.Errorf("the client got the complete-looking body %q", body)
			}
			before.assertCounted(t, "http_requests_total",
				map[string]float64{requestLabels("GET", "/broken", test.status): 1})
			before.assertCounted(t, "http_requests_aborted_total",
				map[string]float64{routeLabels("GET", "/broken"): 1})
			before.assertCounted(t, "http_requests_in_flight", nil)
		})
	}
}

func TestRequestBytes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.CopyN(io.Discard, r.Body, 3)
	})
	before := scrape(t)
	if _, _, err := exchange(t, Instrument(mux), "POST", "/upload", "hello"); err != nil {
		t.Fatal(err)
	}
	// Only what the handler read.
	before.assertCounted(t, "http_request_body_bytes_total",
		map[string]float64{routeLabels("POST", "/upload"): 3})
}

func TestRequestInFlight(t *testing.T) {
	before := scrape(t)
	Instrument(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		before.assertCounted(t, "http_requests_in_flight", map[string]float64{"": 1})
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	before.assertCounted(t, "http_requests_in_flight", nil)
}

// Metrics TC5, TC6, TC7
func TestLabels(t *testing.T) {
	for pattern, want := range map[string]string{
		"": "unmatched", "/": "unmatched", "/{$}": "/", "GET /{$}": "/", "GET /user/{user}": "/user/{user}",
		"/user": "/user", "/file-vault/": "/file-vault/",
	} {
		if got := routeLabel(pattern); got != want {
			t.Errorf("route of %q = %q, want %q", pattern, got, want)
		}
	}
	for method, want := range map[string]string{
		"GET": "GET", "HEAD": "HEAD", "POST": "POST", "PUT": "PUT", "PATCH": "PATCH", "DELETE": "DELETE",
		"OPTIONS": "OPTIONS", "BREW": "other", "get": "other", "TRACE": "other", "": "other",
	} {
		if got := methodLabel(method); got != want {
			t.Errorf("label of method %q = %q, want %q", method, got, want)
		}
	}
}

// Metrics TC18
func TestConcurrentRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /concurrent", respond(200, "hello"))
	handlers := []http.Handler{Instrument(mux), Instrument(mux)}
	before := scrape(t)
	var group sync.WaitGroup
	for i := range 200 {
		group.Go(func() {
			handlers[i%2].ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/concurrent", nil))
		})
	}
	group.Wait()
	labels := routeLabels("GET", "/concurrent")
	before.assertCounted(t, "http_requests_total",
		map[string]float64{requestLabels("GET", "/concurrent", 200): 200})
	before.assertCounted(t, "http_request_duration_seconds_count", map[string]float64{labels: 200})
	before.assertCounted(t, "http_response_body_bytes_total", map[string]float64{labels: 1000})
	before.assertCounted(t, "http_requests_in_flight", nil)
}

func TestTransport(t *testing.T) {
	server := httptest.NewServer(respond(418, "hello"))
	defer server.Close()
	client := &http.Client{Transport: Transport("other-service")}
	before := scrape(t)
	get := func(address string) error {
		response, err := client.Get(address + "/marker?q=marker")
		if err == nil {
			err = response.Body.Close()
		}
		return err
	}
	if err := get(server.URL); err != nil {
		t.Fatal(err)
	}
	if err := get("http://127.0.0.1:1"); err == nil { // Nothing listens there.
		t.Fatal("a server that does not exist answered")
	}
	before.assertCounted(t, "http_client_requests_total", map[string]float64{
		`code="418",method="GET",upstream="other-service"`:   1,
		`code="error",method="GET",upstream="other-service"`: 1,
	})
	before.assertCounted(t, "http_client_request_duration_seconds_count",
		map[string]float64{`upstream="other-service"`: 2})
}
