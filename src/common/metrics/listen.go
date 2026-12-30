// Package metrics measures a service and publishes the result for Prometheus.
//
// Metrics are package variables made with promauto, so that a handler can be built more than once
// in one process. The names of labels must not be service, endpoint, job, instance, namespace, pod
// or container, which Prometheus sets itself. The values must come from a short, fixed list: never
// an id, a name, a path or anything else a client chooses.
package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// maxScrapes is how many requests are answered at once. A scrape can query the database.
const maxScrapes = 3

// Handler serves GET /metrics, and nothing else.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{
		// One metric that cannot be read must not hide the others.
		ErrorHandling:       promhttp.ContinueOnError,
		MaxRequestsInFlight: maxScrapes,
	}))
	return mux
}

// Listen serves the metrics on a port of their own until the context ends. The port must not be
// reachable from outside, because there is no authentication. It returns once the port is open.
func Listen(ctx context.Context, port int) error {
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("opening the metrics port: %w", err)
	}
	server := &http.Server{
		Handler:           Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	context.AfterFunc(ctx, func() { _ = server.Close() })
	go func() {
		if err := server.Serve(listener); err != nil && ctx.Err() == nil {
			slog.Error("Serving the metrics failed", "error", err)
		}
	}()
	slog.Info("Serving metrics", "port", port)
	return nil
}

// StartAtZero publishes a counter with one label for each of its values before anything has been
// counted. Prometheus could otherwise not see the first event, because it only compares values.
func StartAtZero(counter *prometheus.CounterVec, values ...string) *prometheus.CounterVec {
	for _, value := range values {
		counter.WithLabelValues(value)
	}
	return counter
}
