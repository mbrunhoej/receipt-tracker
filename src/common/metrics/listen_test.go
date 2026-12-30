package metrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// freePort returns a port that nothing listens on.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// Metrics TC16
func TestListen(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	port := freePort(t)
	// Another program can take the port before Listen does.
	for attempt := 1; ; attempt++ {
		err := Listen(ctx, port)
		if err == nil {
			break
		}
		if attempt == 5 {
			t.Fatal(err)
		}
		port = freePort(t)
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/metrics", 200}, {"POST", "/metrics", 405}, {"GET", "/", 404},
		{"GET", "/metrics/", 404}, {"GET", "/debug/pprof/", 404},
	} {
		request, err := http.NewRequest(test.method, fmt.Sprintf("http://127.0.0.1:%d%s", port, test.path), nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != test.status {
			t.Errorf("%s %s = %d, %v, want %d", test.method, test.path, response.StatusCode, err, test.status)
		}
		for _, want := range []string{"# HELP go_goroutines ", "# TYPE go_goroutines gauge", "\ngo_goroutines "} {
			if got := strings.Contains(string(body), want); got != (test.status == 200) {
				t.Errorf("%s %s contains %q: %t", test.method, test.path, want, got)
			}
		}
	}

	if err := Listen(t.Context(), port); err == nil {
		t.Error("a port that is taken was accepted")
	}

	cancel()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err == nil {
			listener.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the port is still taken after the context ended: %v", err)
		}
	}
}

// Metrics TC17
func TestOnScrape(t *testing.T) {
	errRead := errors.New("connection to postgres-internal refused")
	for name, fail := range map[string]func(ctx context.Context) error{
		"failing": func(context.Context) error { return errRead },
		"hanging": func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
	} {
		t.Run(name, func(t *testing.T) {
			first := prometheus.NewDesc("test_"+name+"_first", "First.", []string{"type"}, nil)
			second := prometheus.NewDesc("test_"+name+"_second", "Second.", nil, nil)
			broken := false
			err := OnScrape(name, func(ctx context.Context, emit Emit) error {
				emit(first, 3, "a")
				if broken {
					return fail(ctx)
				}
				emit(second, 4)
				return nil
			}, first, second)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				prometheus.Unregister(&scrapeCollector{gauges: []*prometheus.Desc{first, second}})
			})
			errorsKey := `metrics_read_errors_total{source="` + name + `"}`
			working := scrape(t)
			if working.series[`test_`+name+`_first{type="a"}`] != 3 || working.series["test_"+name+"_second"] != 4 {
				t.Errorf("the values that were read are missing: %s", working.text)
			}
			if _, ok := working.series[errorsKey]; !ok {
				t.Errorf("%s is missing before the first error", errorsKey)
			}

			broken = true
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				got := scrape(t)
				if took := time.Since(start); took > 4*time.Second {
					t.Errorf("the scrape took %v, want at most 4 s", took)
				}
				if strings.Contains(got.text, "test_"+name) {
					t.Error("values of the broken source were published")
				}
				if _, ok := got.series["go_goroutines"]; !ok {
					t.Error("the other metrics are missing")
				}
				if strings.Contains(got.text, "postgres-internal") {
					t.Error("the scrape shows the cause")
				}
			})
			// Read with a scrape that succeeds: one that fails may or may not include its own error.
			broken = false
			working.assertCounted(t, "metrics_read_errors_total", map[string]float64{`source="` + name + `"`: 1})
		})
	}
}

func TestHandlerLimitsScrapes(t *testing.T) {
	gauge := prometheus.NewDesc("test_slow", "Slow.", nil, nil)
	entered, release := make(chan struct{}, maxScrapes), make(chan struct{})
	collector := &scrapeCollector{source: "slow", gauges: []*prometheus.Desc{gauge},
		read: func(context.Context, Emit) error {
			entered <- struct{}{}
			<-release
			return nil
		}}
	prometheus.MustRegister(collector)
	t.Cleanup(func() { prometheus.Unregister(collector) })
	handler, codes := Handler(), make(chan int, maxScrapes)
	get := func() int {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
		return recorder.Code
	}
	for range maxScrapes {
		go func() { codes <- get() }()
	}
	for range maxScrapes {
		<-entered
	}
	if code := get(); code != http.StatusServiceUnavailable {
		t.Errorf("one scrape too many = %d, want 503", code)
	}
	close(release)
	for range maxScrapes {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("scrape = %d, want 200", code)
		}
	}
}
