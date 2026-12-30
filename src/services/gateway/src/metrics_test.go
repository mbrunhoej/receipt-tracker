package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The cases are numbered per feature. Those of the metrics are marked "Metrics TC".

const (
	jsonNotFound = `{"detail":"Not Found"}`
	// nowhere has no listener. The port of a closed test server could be reused by another test.
	nowhere = "127.0.0.1:1"
)

// Metrics TC1, TC2
func TestMetricsAreNotPublic(t *testing.T) {
	files := newUpstream(t, reply(404, jsonType, jsonNotFound))
	gateway := startHandler(t, newAPI(configuration{
		rootPath: "/api/gateway", services: map[string]string{"file-vault": files.address()},
	}))
	for _, header := range []http.Header{nil, {"Authorization": {"Bearer tok-1"}}} {
		for path, want := range map[string]string{
			"/metrics":                     jsonNotFound,
			"/api/gateway/metrics":         jsonNotFound,
			"/gateway/metrics":             `{"detail":"Service not found"}`,
			"/api/gateway/gateway/metrics": `{"detail":"Service not found"}`,
		} {
			assertJSON(t, send(t, http.MethodGet, gateway+path, header, nil), 404, want)
		}
	}
	files.assertUntouched(t)
	assertJSON(t, get(t, gateway+"/file-vault/metrics?a=b"), 404, jsonNotFound)
	if got := files.last(t, 1); got.method != http.MethodGet || got.uri != "/metrics?a=b" {
		t.Errorf("file-vault received %s %s, want GET /metrics?a=b", got.method, got.uri)
	}
}

// Metrics TC6, TC7
func TestRouteLabels(t *testing.T) {
	files := newUpstream(t, reply(200, jsonType, "{}"))
	handler := newAPI(configuration{
		rootPath: "/api/gateway", services: map[string]string{"file-vault": files.address()},
	})
	for _, test := range []struct {
		method, path string
		status       int
		label, route string
	}{
		{"GET", "/", 200, "GET", "/"},
		{"POST", "/", 405, "POST", "/"},
		{"BREW", "/", 405, "other", "/"},
		{"GET", "/file-vault/file", 200, "GET", "/file-vault/"},
		{"BREW", "/file-vault/file", 200, "other", "/file-vault/"},
		{"GET", "/nowhere", 404, "GET", "unmatched"},
		{"BREW", "/no-service/x", 404, "other", "unmatched"},
	} {
		for _, prefix := range []string{"", "/api/gateway"} {
			before, recorder := scrape(t), httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(test.method, prefix+test.path, nil))
			if recorder.Code != test.status {
				t.Errorf("%s %s = %d, want %d", test.method, prefix+test.path, recorder.Code, test.status)
			}
			before.assertCounted(t, "http_requests_total", map[string]float64{
				fmt.Sprintf(`code="%d",method="%s",route="%s"`, test.status, test.label, test.route): 1})
		}
	}
}

// Metrics TC5
func TestSeriesAreBounded(t *testing.T) {
	files := newUpstream(t, reply(200, jsonType, "{}"))
	handler := newAPI(configuration{services: map[string]string{"file-vault": files.address()}})
	count := func() int {
		count := 0
		for series := range scrape(t).series {
			if !strings.HasPrefix(series, "go_") && !strings.HasPrefix(series, "process_") {
				count++
			}
		}
		return count
	}
	for _, kind := range []struct{ method, path string }{
		{"GET", "/unknown%d/x"}, {"GET", "/path%d"}, {"GET", "/file-vault/path%d?q=%[1]d"}, {"BREW%d", "/file-vault/x"},
	} {
		request := func(i int) {
			method := strings.ReplaceAll(kind.method, "%d", fmt.Sprint(i))
			path := kind.path
			if strings.Contains(path, "%") {
				path = fmt.Sprintf(path, i)
			}
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
		}
		request(100)
		before, counted := scrape(t), count()
		for i := range 50 {
			request(101 + i)
		}
		if after := count(); after != counted {
			t.Errorf("%s %s added %d series", kind.method, kind.path, after-counted)
		}
		if kind.path == "/unknown%d/x" {
			before.assertCounted(t, "gateway_rejected_requests_total",
				map[string]float64{`reason="unknown_service"`: 50})
			before.assertCounted(t, "http_requests_total",
				map[string]float64{`code="404",method="GET",route="unmatched"`: 50})
		}
	}
}

// Metrics TC4
func TestMetricsHoldNoData(t *testing.T) {
	ok := newUpstream(t, reply(200, jsonType, `{"password_hash":"marker-response"}`))
	failing := newUpstream(t, reply(500, jsonType, `{"error":"marker-response"}`))
	gateway := startGateway(t, map[string]string{
		"ok": ok.address(), "failing": failing.address(), "down": nowhere,
	})
	for _, service := range []string{"ok", "failing", "down", "marker-service"} {
		send(t, http.MethodPost, gateway+"/"+service+"/user/marker-user?q=marker-query", http.Header{
			"Authorization": {"Bearer marker-token"}, "Cookie": {"marker-cookie"},
		}, []byte("password=marker-password"))
	}
	text := scrape(t).text
	for _, marker := range []string{"marker", nowhere, ok.address()} {
		if strings.Contains(text, marker) {
			t.Errorf("a metric contains %q", marker)
		}
	}
}

// Metrics TC15
func TestUpstreamResults(t *testing.T) {
	release := make(chan struct{})
	wait := func(http.ResponseWriter, *http.Request) { <-release }
	entered := make(chan struct{}, 1)
	ok, failing := newUpstream(t, reply(200, "", "")), newUpstream(t, reply(500, "", ""))
	slow := newUpstream(t, wait)
	left := newUpstream(t, func(w http.ResponseWriter, r *http.Request) { entered <- struct{}{}; wait(w, r) })
	// Runs before the upstreams are closed, which waits for their handlers.
	t.Cleanup(func() { close(release) })
	handler := newAPI(configuration{services: map[string]string{
		"svc-ok": ok.address(), "svc-failing": failing.address(), "svc-down": nowhere,
		"svc-slow": slow.address(), "svc-left": left.address(),
	}})
	transport := handler.(*api).proxy.Transport.(*http.Transport)
	started := scrape(t)
	for _, name := range []string{"svc-ok", "svc-failing", "svc-down", "svc-slow", "svc-left"} {
		if got := started.series[`gateway_configured_upstream{upstream="`+name+`"}`]; got != 1 {
			t.Errorf("gateway_configured_upstream of %s = %v, want 1", name, got)
		}
		for _, reason := range []string{"timeout", "unreachable", "canceled"} {
			series := `gateway_upstream_errors_total{reason="` + reason + `",upstream="` + name + `"}`
			if _, exists := started.series[series]; !exists {
				t.Errorf("%s is missing before the first error", series)
			}
		}
	}

	responses := func(name, code string) map[string]float64 {
		return map[string]float64{`code="` + code + `",upstream="` + name + `"`: 1}
	}
	failures := func(name, reason string) map[string]float64 {
		return map[string]float64{`reason="` + reason + `",upstream="` + name + `"`: 1}
	}
	for _, test := range []struct {
		service           string
		status            int
		responses, errors map[string]float64
	}{
		{"svc-ok", 200, responses("svc-ok", "200"), nil},
		{"svc-failing", 500, responses("svc-failing", "500"), nil},
		{"svc-down", 502, nil, failures("svc-down", "unreachable")},
		{"svc-slow", 504, nil, failures("svc-slow", "timeout")},
		{"svc-left", 502, nil, failures("svc-left", "canceled")},
	} {
		t.Run(test.service, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			// Short only for this one, so that a slow machine does not make the others time out.
			transport.ResponseHeaderTimeout = 30 * time.Second
			switch test.service {
			case "svc-slow":
				transport.ResponseHeaderTimeout = 100 * time.Millisecond
			case "svc-left":
				go func() { <-entered; cancel() }()
			}
			before, recorder := scrape(t), httptest.NewRecorder()
			request := httptest.NewRequest("GET", "/"+test.service+"/x", nil).WithContext(ctx)
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.status {
				t.Errorf("status = %d, want %d", recorder.Code, test.status)
			}
			before.assertCounted(t, "gateway_upstream_responses_total", test.responses)
			before.assertCounted(t, "gateway_upstream_errors_total", test.errors)
			before.assertCounted(t, "gateway_upstream_requests_in_flight", nil)
			before.assertCounted(t, "gateway_upstream_aborted_responses_total", nil)
			durations := map[string]float64{}
			if test.responses != nil {
				durations[`upstream="`+test.service+`"`] = 1
			}
			before.assertCounted(t, "gateway_upstream_response_duration_seconds_count", durations)
		})
	}
}

// Metrics TC8
func TestResponseThatBreaksOff(t *testing.T) {
	half := bytes.Repeat([]byte("x"), 1<<20)
	broken := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(2*len(half)))
		_, _ = w.Write(half)
		panic(http.ErrAbortHandler)
	})
	server := httptest.NewServer(newAPI(configuration{services: map[string]string{"broken": broken.address()}}))
	defer server.Close()
	before := scrape(t)
	response, err := server.Client().Get(server.URL + "/broken/file")
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err == nil {
		t.Errorf("the client got a complete-looking body of %d bytes", len(content))
	}
	server.Close() // Waits for the handler.
	const upstream = `upstream="broken"`
	before.assertCounted(t, "http_requests_total",
		map[string]float64{`code="200",method="GET",route="/broken/"`: 1})
	before.assertCounted(t, "http_requests_aborted_total", map[string]float64{`method="GET",route="/broken/"`: 1})
	before.assertCounted(t, "gateway_upstream_responses_total", map[string]float64{`code="200",` + upstream: 1})
	before.assertCounted(t, "gateway_upstream_aborted_responses_total", map[string]float64{upstream: 1})
	before.assertCounted(t, "gateway_upstream_errors_total", nil)
	before.assertCounted(t, "http_requests_in_flight", nil)
	before.assertCounted(t, "gateway_upstream_requests_in_flight", nil)
}

// within fails the test if the channel is not closed soon.
func within(t *testing.T, what string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s took more than 10 s", what)
	}
}

// Metrics TC9
func TestResponseIsStreamed(t *testing.T) {
	release := make(chan struct{})
	open := sync.OnceFunc(func() { close(release) })
	events := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: 1\n")
		_ = http.NewResponseController(w).Flush()
		<-release
		_, _ = io.WriteString(w, "data: 2\n")
	})
	gateway := startGateway(t, map[string]string{"events": events.address()})
	t.Cleanup(open) // Runs first: closing the servers waits for their handlers.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, gateway+"/events/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	lines := bufio.NewReader(response.Body)
	if line, err := lines.ReadString('\n'); err != nil || line != "data: 1\n" {
		t.Fatalf("first chunk = %q, %v, want it while the upstream waits", line, err)
	}
	open()
	if line, err := lines.ReadString('\n'); err != nil || line != "data: 2\n" {
		t.Errorf("second chunk = %q, %v", line, err)
	}
}

// Metrics TC9
func TestUploadIsStreamed(t *testing.T) {
	started := make(chan struct{})
	var received atomic.Int64
	files := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		first, _ := io.CopyN(io.Discard, r.Body, 1<<20)
		close(started)
		rest, _ := io.Copy(io.Discard, r.Body)
		received.Store(first + rest)
	}))
	defer files.Close()
	gateway := startGateway(t, map[string]string{"files": files.Listener.Addr().String()})
	body, writer := io.Pipe()
	defer writer.Close()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		response, err := http.Post(gateway+"/files/file", "application/octet-stream", body)
		if err != nil {
			t.Errorf("the upload failed: %v", err)
			return
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Errorf("status = %d, want 200", response.StatusCode)
		}
	}()
	half := make([]byte, 2<<20)
	go func() { _, _ = writer.Write(half) }()
	within(t, "the start of the upload", started)
	if _, err := writer.Write(half); err != nil {
		t.Errorf("sending the rest: %v", err)
	}
	writer.Close()
	within(t, "the whole upload", finished)
	if got := received.Load(); got != 4<<20 {
		t.Errorf("the upstream received %d bytes, want %d", got, 4<<20)
	}
}

// Metrics TC18
func TestConcurrentHandlers(t *testing.T) {
	files := newUpstream(t, reply(200, "", ""))
	config := configuration{services: map[string]string{"both": files.address()}}
	handlers := []http.Handler{newAPI(config), newAPI(config)}
	before := scrape(t)
	var group sync.WaitGroup
	for i := range 100 {
		group.Go(func() {
			handlers[i%2].ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/both/x", nil))
		})
	}
	group.Wait()
	before.assertCounted(t, "http_requests_total", map[string]float64{`code="200",method="GET",route="/both/"`: 100})
	before.assertCounted(t, "gateway_upstream_responses_total", map[string]float64{`code="200",upstream="both"`: 100})
	before.assertCounted(t, "gateway_upstream_requests_in_flight", nil)
}

func TestRejectedRequests(t *testing.T) {
	handler := newAPI(configuration{services: map[string]string{"any": nowhere}})
	for path, reason := range map[string]string{"/x": "no_service", "/unknown/x": "unknown_service"} {
		before := scrape(t)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		before.assertCounted(t, "gateway_rejected_requests_total", map[string]float64{`reason="` + reason + `"`: 1})
		before.assertCounted(t, "gateway_upstream_errors_total", nil)
	}
}
