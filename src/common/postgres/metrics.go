package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	queryDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "db_query_duration_seconds",
		Help:    "Time from sending a query until its last row was read, failed queries included.",
		Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
	}, []string{"query"})
	queryErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "db_query_errors_total",
		Help: "Queries that failed: constraint, database, timeout, canceled or connection.",
	}, []string{"query", "reason"})
	acquireDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "db_pool_acquire_duration_seconds",
		Help:    "Time a query waited for a connection from the pool.",
		Buckets: []float64{.0001, .0005, .001, .005, .01, .05, .1, .5, 1, 5, 10},
	})
	acquireErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "db_pool_acquire_errors_total",
		Help: "Queries that got no connection. They are not in db_query_errors_total.",
	}, []string{"reason"})
)

type (
	queryNameKey    struct{}
	queryStartKey   struct{}
	acquireStartKey struct{}
)

// Named gives the queries made with the context a name in the metrics. It must be a constant.
func Named(ctx context.Context, query string) context.Context {
	return context.WithValue(ctx, queryNameKey{}, query)
}

func queryName(ctx context.Context) string {
	if name, ok := ctx.Value(queryNameKey{}).(string); ok {
		return name
	}
	return "other"
}

// tracer is called by pgx. It never looks at the SQL or its arguments.
type tracer struct{}

func (tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryStartKey{}, time.Now())
}

func (tracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	name := queryName(ctx)
	if start, ok := ctx.Value(queryStartKey{}).(time.Time); ok {
		queryDuration.WithLabelValues(name).Observe(time.Since(start).Seconds())
	}
	if data.Err != nil {
		queryErrors.WithLabelValues(name, errorReason(data.Err)).Inc()
	}
}

func (tracer) TraceAcquireStart(
	ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData,
) context.Context {
	return context.WithValue(ctx, acquireStartKey{}, time.Now())
}

func (tracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	if start, ok := ctx.Value(acquireStartKey{}).(time.Time); ok {
		acquireDuration.Observe(time.Since(start).Seconds())
	}
	if data.Err != nil {
		acquireErrors.WithLabelValues(errorReason(data.Err)).Inc()
	}
}

func errorReason(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &pgErr):
		// Class 23 is a broken constraint, such as a username that is taken.
		if strings.HasPrefix(pgErr.Code, "23") {
			return "constraint"
		}
		return "database"
	default:
		return "connection"
	}
}

var (
	poolConnections = prometheus.NewDesc("db_pool_connections",
		"Connections to the database: in use, idle, or being opened.", []string{"state"}, nil)
	poolMaxConnections = prometheus.NewDesc("db_pool_max_connections",
		"The most connections the pool opens.", nil, nil)
	poolAcquires = prometheus.NewDesc("db_pool_acquires_total",
		"Connections taken from the pool.", nil, nil)
	poolWaits = prometheus.NewDesc("db_pool_empty_acquires_total",
		"Connections that had to be waited for, because none was idle.", nil, nil)
	poolOpened = prometheus.NewDesc("db_pool_connections_opened_total",
		"Connections that were opened.", nil, nil)
	poolClosed = prometheus.NewDesc("db_pool_connections_closed_total",
		"Connections the pool closed because of their age or because they were idle.", []string{"reason"}, nil)
)

// poolCollector reports the state of the connection pool. It makes no query.
type poolCollector struct{ pool *pgxpool.Pool }

func (poolCollector) Describe(descriptions chan<- *prometheus.Desc) {
	for _, description := range []*prometheus.Desc{
		poolConnections, poolMaxConnections, poolAcquires, poolWaits, poolOpened, poolClosed,
	} {
		descriptions <- description
	}
}

func (c poolCollector) Collect(metrics chan<- prometheus.Metric) {
	stat := c.pool.Stat()
	send := func(description *prometheus.Desc, kind prometheus.ValueType, value float64, labels ...string) {
		metrics <- prometheus.MustNewConstMetric(description, kind, value, labels...)
	}
	send(poolConnections, prometheus.GaugeValue, float64(stat.AcquiredConns()), "in_use")
	send(poolConnections, prometheus.GaugeValue, float64(stat.IdleConns()), "idle")
	send(poolConnections, prometheus.GaugeValue, float64(stat.ConstructingConns()), "opening")
	send(poolMaxConnections, prometheus.GaugeValue, float64(stat.MaxConns()))
	send(poolAcquires, prometheus.CounterValue, float64(stat.AcquireCount()))
	send(poolWaits, prometheus.CounterValue, float64(stat.EmptyAcquireCount()))
	send(poolOpened, prometheus.CounterValue, float64(stat.NewConnsCount()))
	send(poolClosed, prometheus.CounterValue, float64(stat.MaxLifetimeDestroyCount()), "lifetime")
	send(poolClosed, prometheus.CounterValue, float64(stat.MaxIdleDestroyCount()), "idle")
}
