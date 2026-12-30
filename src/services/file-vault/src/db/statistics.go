package db

import (
	"context"

	"github.com/jackc/pgx/v5"

	"common/postgres"
)

// TypeStatistics describes the files of one type.
type TypeStatistics struct {
	Type         string
	Files, Bytes int64
}

// Statistics describes the files of all users together.
type Statistics struct {
	Types                     []TypeStatistics
	Owners, LargestOwnerBytes int64
}

// Statistics is only for the metrics: unlike every other query, it covers all owners.
func (s *Store) Statistics(ctx context.Context) (Statistics, error) {
	var result Statistics
	err := s.pool.QueryRow(postgres.Named(ctx, "owner_statistics"),
		`SELECT count(*), coalesce(max(bytes), 0)::bigint
		FROM (SELECT sum(size) AS bytes FROM files GROUP BY owner_id) AS owners`).
		Scan(&result.Owners, &result.LargestOwnerBytes)
	if err != nil {
		return Statistics{}, err
	}
	// Query reports its error through the rows, so CollectRows returns it.
	rows, _ := s.pool.Query(postgres.Named(ctx, "type_statistics"),
		`SELECT coalesce(type, ''), count(*), coalesce(sum(size), 0)::bigint FROM files GROUP BY 1`)
	result.Types, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TypeStatistics])
	return result, err
}
