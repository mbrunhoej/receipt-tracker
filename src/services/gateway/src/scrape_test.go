package main

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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
