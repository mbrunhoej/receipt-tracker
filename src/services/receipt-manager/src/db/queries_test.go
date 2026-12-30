package db

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// TC43
func TestToTime(t *testing.T) {
	t.Parallel()
	normal := time.Date(2026, time.March, 1, 10, 20, 30, 123456000, time.UTC)
	tests := []struct {
		name  string
		value pgtype.Timestamptz
		want  string // Empty means nil.
	}{
		{"null", pgtype.Timestamptz{}, ""},
		{
			"-infinity",
			pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true},
			"0001-01-01T00:00:00Z",
		},
		{
			"infinity",
			pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true},
			"9999-12-31T23:59:59.999999Z",
		},
		{"normal", pgtype.Timestamptz{Time: normal, Valid: true}, "2026-03-01T10:20:30.123456Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := ""
			if value := toTime(test.value); value != nil {
				got = value.Format(time.RFC3339Nano)
			}
			if got != test.want {
				t.Errorf("time = %q, want %q", got, test.want)
			}
		})
	}
}
