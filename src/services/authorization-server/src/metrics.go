package main

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/redis/go-redis/v9"

	"common/metrics"
)

var (
	logins = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "auth_logins_total",
		Help: "Attempts to sign in: success, unreadable, invalid, unknown_user, wrong_password, unusable_hash (the stored hash is damaged), rate_limited, busy or error.",
	}, []string{"result"}), "success", "unreadable", "invalid", "unknown_user", "wrong_password", "unusable_hash", "rate_limited", "busy", "error")
	loginErrors = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "auth_login_errors_total",
		Help: "Logins that failed through no fault of the user, by the step that failed: find_user, read_settings, sign_token or save_token.",
	}, []string{"step"}), "find_user", "read_settings", "sign_token", "save_token")
	passwordCheckDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "auth_password_check_duration_seconds",
		Help:    "Time spent on comparing a password with its bcrypt hash.",
		Buckets: []float64{.05, .1, .2, .3, .5, .75, 1, 2, 5},
	})
	tokenLifetime = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "auth_token_lifetime_seconds",
		Help: "Lifetime of the token issued last. 0 means forever, or that none was issued since the start.",
	})
	introspections = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "auth_introspections_total",
		Help: "Checks of a token: active, missing, not_found, bad_signature or error.",
	}, []string{"result"}), "active", "missing", "not_found", "bad_signature", "error")
	logouts = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "auth_logouts_total",
		Help: "Requests to sign out: success, missing (no token was sent) or error.",
	}, []string{"result"}), "success", "missing", "error")
	cacheDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "cache_operation_duration_seconds",
		Help:    "Time Valkey took to save, find or delete a token.",
		Buckets: []float64{.0001, .0005, .001, .0025, .005, .01, .025, .05, .1, .5, 1, 5, 10},
	}, []string{"operation"})
	cacheErrors = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_operation_errors_total",
		Help: "Operations on Valkey that failed. A token that is not there is not a failure.",
	}, []string{"operation"}), "save_token", "find_token", "delete_token")

	storedKeys = prometheus.NewDesc("cache_stored_keys",
		"Keys in Valkey, one for each token that is still valid. Every replica reports all of them.", nil, nil)
	cacheConnections = prometheus.NewDesc("cache_pool_connections",
		"Connections to Valkey, by state.", []string{"state"}, nil)
	cachePoolRequests = prometheus.NewDesc("cache_pool_requests_total",
		"Connections taken from the pool: hit if one was idle, miss if not, timeout if none came free.",
		[]string{"result"}, nil)
	cacheStaleConnections = prometheus.NewDesc("cache_pool_stale_connections_total",
		"Connections removed from the pool because they were no longer usable.", nil, nil)
)

// loginError remembers which step of a login failed. Its text is that of the cause.
type loginError struct {
	step string
	error
}

func (e loginError) Unwrap() error { return e.error }

func countLogin(err error) {
	var failed loginError
	switch {
	case err == nil:
		logins.WithLabelValues("success").Inc()
	case errors.Is(err, errUnknownUser):
		logins.WithLabelValues("unknown_user").Inc()
	case errors.Is(err, errUnusableHash):
		logins.WithLabelValues("unusable_hash").Inc()
	case errors.Is(err, errBusy):
		logins.WithLabelValues("busy").Inc()
	case errors.Is(err, errInvalidCredentials):
		logins.WithLabelValues("wrong_password").Inc()
	default:
		logins.WithLabelValues("error").Inc()
		if errors.As(err, &failed) {
			loginErrors.WithLabelValues(failed.step).Inc()
		}
	}
}

// measureCache is deferred with the time an operation started and a pointer to its error.
func measureCache(operation string, start time.Time, err *error) {
	cacheDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
	if *err != nil && !errors.Is(*err, errTokenNotFound) {
		cacheErrors.WithLabelValues(operation).Inc()
	}
}

// poolCollector reports the state of the connection pool. It does not contact Valkey.
type poolCollector struct{ client *redis.Client }

func (poolCollector) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- cacheConnections
	descriptions <- cachePoolRequests
	descriptions <- cacheStaleConnections
}

func (c poolCollector) Collect(collected chan<- prometheus.Metric) {
	stats := c.client.PoolStats()
	send := func(description *prometheus.Desc, kind prometheus.ValueType, value uint32, labels ...string) {
		collected <- prometheus.MustNewConstMetric(description, kind, float64(value), labels...)
	}
	// The two are not read at the same moment, so idle can be the larger one.
	send(cacheConnections, prometheus.GaugeValue, stats.TotalConns-min(stats.IdleConns, stats.TotalConns), "in_use")
	send(cacheConnections, prometheus.GaugeValue, stats.IdleConns, "idle")
	send(cachePoolRequests, prometheus.CounterValue, stats.Hits, "hit")
	send(cachePoolRequests, prometheus.CounterValue, stats.Misses, "miss")
	send(cachePoolRequests, prometheus.CounterValue, stats.Timeouts, "timeout")
	send(cacheStaleConnections, prometheus.CounterValue, stats.StaleConns)
}

func registerCacheMetrics(store *valkeyStore) error {
	if err := prometheus.Register(poolCollector{store.client}); err != nil {
		return err
	}
	return metrics.OnScrape("cache", func(ctx context.Context, emit metrics.Emit) error {
		count, err := store.client.DBSize(ctx).Result()
		if err != nil {
			return err
		}
		emit(storedKeys, float64(count))
		return nil
	}, storedKeys)
}
