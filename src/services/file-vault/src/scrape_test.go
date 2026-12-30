package main

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"common/metrics"
)

// The metrics belong to the whole process, so a test that counts must not call t.Parallel. Parallel
// tests start only after all others have finished.

// scraped is what Prometheus was sent, with the value of each series by its name and labels.
type scraped struct {
	text   string
	series map[string]float64
}

func scrape(t *testing.T) scraped {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("scrape status = %d, want 200: %s", recorder.Code, recorder.Body)
	}
	result := scraped{recorder.Body.String(), map[string]float64{}}
	for line := range strings.Lines(result.text) {
		line = strings.TrimSpace(line)
		space := strings.LastIndexByte(line, ' ')
		if strings.HasPrefix(line, "#") || space < 0 {
			continue
		}
		value, err := strconv.ParseFloat(line[space+1:], 64)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		result.series[line[:space]] = value
	}
	return result
}

// assertCounted checks which series of a metric changed since this scrape, and by how much. The
// keys of want are the labels.
func (before scraped) assertCounted(t *testing.T, metric string, want map[string]float64) {
	t.Helper()
	got := map[string]float64{}
	for series, value := range scrape(t).series {
		name, labels, _ := strings.Cut(series, "{")
		if change := value - before.series[series]; name == metric && change != 0 {
			got[strings.TrimSuffix(labels, "}")] = change
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("%s changed by %v, want %v", metric, got, want)
	}
}

// own returns how many series there are without those about the process.
func (s scraped) own() int {
	count := 0
	for series := range s.series {
		if !strings.HasPrefix(series, "go_") && !strings.HasPrefix(series, "process_") {
			count++
		}
	}
	return count
}

// routed is a request and the labels it must be counted with.
type routed struct {
	method, path string
	status       int
	route        string
}

// assertRouted sends each request with and without the root path. Metrics TC6, TC7.
func assertRouted(t *testing.T, handler http.Handler, rootPath string, requests []routed) {
	t.Helper()
	for _, want := range requests {
		for _, prefix := range []string{"", rootPath} {
			before := scrape(t)
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(want.method, prefix+want.path, nil)
			request.Header.Set("Authorization", "Bearer 3")
			handler.ServeHTTP(recorder, request)
			if recorder.Code != want.status {
				t.Errorf("%s %s = %d, want %d", want.method, prefix+want.path, recorder.Code, want.status)
			}
			method := want.method
			if method == "BREW" {
				method = "other"
			}
			labels := `method="` + method + `",route="` + want.route + `"`
			before.assertCounted(t, "http_requests_total",
				map[string]float64{`code="` + strconv.Itoa(want.status) + `",` + labels: 1})
			before.assertCounted(t, "http_request_duration_seconds_count", map[string]float64{labels: 1})
		}
	}
}

// assertNoMetricsRoute checks that the API answers for /metrics as for any unknown path. Metrics TC1.
func assertNoMetricsRoute(t *testing.T, handler http.Handler, rootPath string) {
	t.Helper()
	for _, authorization := range []string{"", "Bearer 3"} {
		for _, prefix := range []string{"", rootPath} {
			get := func(path string) *httptest.ResponseRecorder {
				request := httptest.NewRequest(http.MethodGet, prefix+path, nil)
				if authorization != "" {
					request.Header.Set("Authorization", authorization)
				}
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, request)
				return recorder
			}
			got, unknown := get("/metrics"), get("/no-such-path")
			if got.Code != http.StatusNotFound || got.Body.String() != unknown.Body.String() ||
				!maps.EqualFunc(got.Header(), unknown.Header(), slices.Equal) {
				t.Errorf("GET %s/metrics = %d %v %s, want the answer for an unknown path: %s",
					prefix, got.Code, got.Header(), got.Body, unknown.Body)
			}
		}
	}
}

// assertBounded sends each kind of request with 50 different values. Only the first may add
// series. Metrics TC5.
func assertBounded(t *testing.T, handler http.Handler, kinds ...func(i int) *http.Request) {
	t.Helper()
	for kind, request := range kinds {
		handler.ServeHTTP(httptest.NewRecorder(), request(100))
		before := scrape(t).own()
		for i := range 50 {
			handler.ServeHTTP(httptest.NewRecorder(), request(101+i))
		}
		if after := scrape(t).own(); after != before {
			t.Errorf("requests of kind %d added %d series", kind, after-before)
		}
	}
}

// assertHidden checks that none of the markers is in a scrape. Metrics TC4.
func assertHidden(t *testing.T, markers ...string) {
	t.Helper()
	text := strings.ToLower(scrape(t).text)
	for _, marker := range markers {
		if strings.Contains(text, strings.ToLower(marker)) {
			t.Errorf("a metric contains %q", marker)
		}
	}
}

// assertConcurrent sends requests to two handlers at once. Metrics TC18.
func assertConcurrent(t *testing.T, newHandler func() http.Handler) {
	t.Helper()
	handlers := []http.Handler{newHandler(), newHandler()}
	before := scrape(t)
	var group sync.WaitGroup
	for i := range 100 {
		for _, path := range []string{"/", "/no-such-path"} {
			group.Go(func() {
				handlers[i%2].ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
			})
		}
	}
	group.Wait()
	before.assertCounted(t, "http_requests_total", map[string]float64{
		`code="200",method="GET",route="/"`:         100,
		`code="404",method="GET",route="unmatched"`: 100,
	})
	before.assertCounted(t, "http_requests_in_flight", nil)
}
