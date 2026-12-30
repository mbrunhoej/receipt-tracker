package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

func TestErrorReason(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err  error
		want string
	}{
		{context.Canceled, "canceled"},
		{fmt.Errorf("query: %w", context.Canceled), "canceled"},
		{fmt.Errorf("query: %w", context.DeadlineExceeded), "timeout"},
		{fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505"}), "constraint"},
		{&pgconn.PgError{Code: "42P01"}, "database"},
		{&pgconn.PgError{}, "database"},
		{io.ErrUnexpectedEOF, "connection"},
		{errors.New("dial tcp: refused"), "connection"},
	} {
		if got := errorReason(test.err); got != test.want {
			t.Errorf("reason of %v = %q, want %q", test.err, got, test.want)
		}
	}
}

func TestQueryName(t *testing.T) {
	t.Parallel()
	if got := queryName(t.Context()); got != "other" {
		t.Errorf("name of an unnamed query = %q, want other", got)
	}
	if got := queryName(Named(t.Context(), "get_user")); got != "get_user" {
		t.Errorf("name = %q, want get_user", got)
	}
}

// total adds up the counts of a metric whose labels all have the given values.
func total(t *testing.T, metric string, values ...string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for _, family := range families {
		if family.GetName() != metric {
			continue
		}
		for _, series := range family.GetMetric() {
			matches := len(series.GetLabel()) == len(values)
			for i := 0; matches && i < len(values); i++ {
				matches = series.GetLabel()[i].GetValue() == values[i]
			}
			if matches {
				sum += series.GetCounter().GetValue() + float64(series.GetHistogram().GetSampleCount())
			}
		}
	}
	return sum
}

// Not parallel, because the metrics belong to the whole process.
func TestTracerCounts(t *testing.T) {
	counts := func() [4]float64 {
		return [4]float64{
			total(t, "db_query_duration_seconds", "traced"),
			total(t, "db_query_errors_total", "traced", "constraint"),
			total(t, "db_pool_acquire_duration_seconds"),
			total(t, "db_pool_acquire_errors_total", "timeout"),
		}
	}
	before := counts()
	ctx := tracer{}.TraceQueryStart(Named(t.Context(), "traced"), nil, pgx.TraceQueryStartData{SQL: "marker"})
	tracer{}.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{})
	tracer{}.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: &pgconn.PgError{Code: "23505"}})
	ctx = tracer{}.TraceAcquireStart(t.Context(), nil, pgxpool.TraceAcquireStartData{})
	tracer{}.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{})
	tracer{}.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{Err: context.DeadlineExceeded})
	after := counts()
	for i, name := range []string{"query durations", "query errors", "acquire durations", "acquire errors"} {
		if got, want := after[i]-before[i], [4]float64{2, 1, 2, 1}[i]; got != want {
			t.Errorf("%s rose by %v, want %v", name, got, want)
		}
	}
}

// Metrics TC17. The pool connects only when it is used, so this needs no database.
func TestPoolMetrics(t *testing.T) {
	pool, err := connect(t.Context(), Config{Name: "none", Address: "127.0.0.1", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	registry := prometheus.NewPedanticRegistry()
	if err := registry.Register(poolCollector{pool}); err != nil {
		t.Fatal(err)
	}
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	series := map[string]int{}
	for _, family := range families {
		series[family.GetName()] = len(family.GetMetric())
		if family.GetName() == "db_pool_max_connections" {
			if limit := family.GetMetric()[0].GetGauge().GetValue(); limit != maxConnections {
				t.Errorf("db_pool_max_connections = %v, want %d", limit, maxConnections)
			}
		}
	}
	want := map[string]int{
		"db_pool_connections": 3, "db_pool_max_connections": 1, "db_pool_acquires_total": 1,
		"db_pool_empty_acquires_total": 1, "db_pool_connections_opened_total": 1,
		"db_pool_connections_closed_total": 2,
	}
	if !maps.Equal(series, want) {
		t.Errorf("series = %v, want %v", series, want)
	}
}
