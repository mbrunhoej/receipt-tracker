package metrics

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// DurationBuckets suit requests from a few milliseconds to an upload of a minute.
var DurationBuckets = []float64{.0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60}

// unmatchedRoute stands for every path a service does not have.
const unmatchedRoute = "unmatched"

var (
	requests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Requests answered, by route pattern. CORS preflights are not included.",
	}, []string{"method", "route", "code"})
	requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "Time from the request's headers to the end of the response.",
		Buckets: DurationBuckets,
	}, []string{"method", "route"})
	requestsInFlight = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "Requests being handled now.",
	})
	requestBytes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_request_body_bytes_total",
		Help: "Bytes of request bodies that were read.",
	}, []string{"method", "route"})
	responseBytes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_response_body_bytes_total",
		Help: "Bytes of response bodies that were sent.",
	}, []string{"method", "route"})
	requestsAborted = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_aborted_total",
		Help: "Requests whose connection was broken off instead of being answered in full.",
	}, []string{"method", "route"})
)

// Instrument measures requests. It must be directly around the http.ServeMux, or around a handler
// that sets r.Pattern itself: middleware in between can pass on a copy of the request, and then the
// pattern is not seen here.
func Instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestsInFlight.Inc()
		recorder := &recorder{ResponseWriter: w}
		var body *countingBody
		if r.Body != nil && r.Body != http.NoBody {
			body = &countingBody{ReadCloser: r.Body}
			r.Body = body
		}
		finished := false
		// Deferred, because httputil.ReverseProxy panics when a response breaks off. The panic goes on
		// to the server, which then closes the connection.
		defer func() {
			requestsInFlight.Dec()
			method, route := methodLabel(r.Method), routeLabel(r.Pattern)
			requests.WithLabelValues(method, route, strconv.Itoa(recorder.code(finished))).Inc()
			requestDuration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
			responseBytes.WithLabelValues(method, route).Add(float64(recorder.bytes))
			if body != nil {
				requestBytes.WithLabelValues(method, route).Add(float64(body.bytes.Load()))
			}
			if !finished || recorder.short(r.Method) {
				requestsAborted.WithLabelValues(method, route).Inc()
			}
		}()
		next.ServeHTTP(recorder, r)
		finished = true
	})
}

// methodLabel keeps a client from making up new label values.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return method
	}
	return "other"
}

// routeLabel turns a ServeMux pattern into the path it stands for.
func routeLabel(pattern string) string {
	if _, path, found := strings.Cut(pattern, " "); found {
		pattern = path
	}
	switch pattern {
	case "", "/":
		return unmatchedRoute
	}
	return strings.TrimSuffix(pattern, "{$}")
}

// recorder remembers the status and size of a response.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

// Unwrap lets http.ResponseController reach the server's own writer, to flush for example.
func (r *recorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *recorder) WriteHeader(status int) {
	// Informational responses come before the real one.
	if r.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(content []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(content)
	r.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the server's faster way of copying a body.
func (r *recorder) ReadFrom(source io.Reader) (int64, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := io.Copy(r.ResponseWriter, source)
	r.bytes += n
	return n, err
}

// short says whether less was sent than the Content-Length promised. The server closes the connection
// then.
func (r *recorder) short(method string) bool {
	if method == http.MethodHead || r.status == http.StatusNotModified {
		return false // These have a Content-Length without a body.
	}
	promised, err := strconv.ParseInt(r.Header().Get("Content-Length"), 10, 64)
	return err == nil && r.bytes < promised
}

func (r *recorder) code(finished bool) int {
	switch {
	case r.status != 0:
		return r.status
	case finished:
		return http.StatusOK // What the server sends when a handler writes nothing.
	default:
		return http.StatusInternalServerError
	}
}

// countingBody is atomic because a proxy can still be reading the body when the handler returns.
type countingBody struct {
	io.ReadCloser
	bytes atomic.Int64
}

func (b *countingBody) Read(content []byte) (int, error) {
	n, err := b.ReadCloser.Read(content)
	b.bytes.Add(int64(n))
	return n, err
}
