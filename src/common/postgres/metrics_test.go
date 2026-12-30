package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	ctx := tracer{}.TraceQueryStart(Named(t.Context(), "traced"), nil, pgx.TraceQueryStartData{SQL: "marker"})
	tracer{}.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{})
	tracer{}.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: &pgconn.PgError{Code: "23505"}})
	ctx = tracer{}.TraceAcquireStart(t.Context(), nil, pgxpool.TraceAcquireStartData{})
	tracer{}.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{})
	tracer{}.TraceAcquireEnd(ctx, nil, pgxpool.TraceAcquireEndData{Err: context.DeadlineExceeded})
	for _, test := range []struct {
		got, want float64
		name      string
	}{
		{total(t, "db_query_duration_seconds", "traced"), 2, "query durations"},
		{total(t, "db_query_errors_total", "traced", "constraint"), 1, "query errors"},
		{total(t, "db_pool_acquire_duration_seconds"), 2, "acquire durations"},
		{total(t, "db_pool_acquire_errors_total", "timeout"), 1, "acquire errors"},
	} {
		if test.got != test.want {
			t.Errorf("%s = %v, want %v", test.name, test.got, test.want)
		}
	}
}
