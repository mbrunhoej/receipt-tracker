package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	clientRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_client_requests_total",
		Help: "Requests to other services. The code is error when there was no response.",
	}, []string{"upstream", "method", "code"})
	clientDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_client_request_duration_seconds",
		Help:    "Time until another service sent its response headers, or the request failed.",
		Buckets: DurationBuckets,
	}, []string{"upstream"})
)

// Transport measures the requests a client sends to the named service.
func Transport(upstream string) http.RoundTripper {
	return transport{upstream}
}

type transport struct{ upstream string }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	start := time.Now()
	response, err := http.DefaultTransport.RoundTrip(r)
	clientDuration.WithLabelValues(t.upstream).Observe(time.Since(start).Seconds())
	code := "error"
	if err == nil {
		code = strconv.Itoa(response.StatusCode)
	}
	clientRequests.WithLabelValues(t.upstream, methodLabel(r.Method), code).Inc()
	return response, err
}
