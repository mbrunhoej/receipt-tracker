package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"common/metrics"
)

// The upstream is always a name from the services file, never what a client asked for.
var (
	upstreamResponses = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_upstream_responses_total",
		Help: "Responses of the services behind the gateway.",
	}, []string{"upstream", "code"})
	upstreamErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_upstream_errors_total",
		Help: "Requests a service did not answer: timeout, unreachable, or canceled if the caller gave up first.",
	}, []string{"upstream", "reason"})
	upstreamDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gateway_upstream_response_duration_seconds",
		Help:    "Time until a service sent its response headers, the upload of the request included.",
		Buckets: metrics.DurationBuckets,
	}, []string{"upstream"})
	upstreamInFlight = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gateway_upstream_requests_in_flight",
		Help: "Requests being forwarded now.",
	}, []string{"upstream"})
	upstreamAborted = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_upstream_aborted_responses_total",
		Help: "Responses that broke off after they had started.",
	}, []string{"upstream"})
	rejected = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_rejected_requests_total",
		Help: "Requests that were not forwarded: no_service, unknown_service or invalid_path.",
	}, []string{"reason"}), "no_service", "unknown_service", "invalid_path")
	configuredUpstream = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gateway_configured_upstream",
		Help: "1 for each service in the services file.",
	}, []string{"upstream"})
)

// showUpstreams makes the metrics of every service start at 0, so that the first error is seen.
func showUpstreams(services map[string]string) {
	for name := range services {
		configuredUpstream.WithLabelValues(name).Set(1)
		upstreamInFlight.WithLabelValues(name)
		upstreamAborted.WithLabelValues(name)
		for _, reason := range []string{"timeout", "unreachable", "canceled"} {
			upstreamErrors.WithLabelValues(name, reason)
		}
	}
}

func countResponse(response *http.Response) {
	forwarded := response.Request.Context().Value(forwardingKey{}).(*forwarding)
	upstreamDuration.WithLabelValues(forwarded.service).Observe(time.Since(forwarded.start).Seconds())
	upstreamResponses.WithLabelValues(forwarded.service, strconv.Itoa(response.StatusCode)).Inc()
}

func countError(r *http.Request, err error) {
	reason := "unreachable"
	switch {
	case errors.Is(err, context.Canceled):
		reason = "canceled"
	case isTimeout(err):
		reason = "timeout"
	}
	upstreamErrors.WithLabelValues(r.Context().Value(forwardingKey{}).(*forwarding).service, reason).Inc()
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
