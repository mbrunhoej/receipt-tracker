package db

import (
	"context"

	"common/postgres"
)

// DeadlineCount says how many receipts have a deadline in each state.
type DeadlineCount struct {
	None, Active, EndingSoon, Expired int64
}

// Statistics describes the receipts of all users together.
type Statistics struct {
	Receipts, Owners, WithFiles, AttachedFiles int64
	RightOfComplaint, Warranty                 DeadlineCount
}

// Statistics is only for the metrics: unlike every other query, it covers all owners. The states
// follow deadlines.ts in the web UI: the date is the last valid day, and the last 30 days count as
// ending soon.
func (s *Store) Statistics(ctx context.Context) (Statistics, error) {
	var result Statistics
	complaint, warranty := &result.RightOfComplaint, &result.Warranty
	err := s.pool.QueryRow(postgres.Named(ctx, "statistics"),
		`WITH deadlines AS (
			SELECT owner_id,
				"rightOfComplaintExpiration" AT TIME ZONE 'UTC' AS complaint,
				"warrantyExpiration" AT TIME ZONE 'UTC' AS warranty,
				date_trunc('day', now() AT TIME ZONE 'UTC') AS today
			FROM receipts
		)
		SELECT count(*), count(DISTINCT owner_id),
			(SELECT count(DISTINCT receipt_id) FROM receipt_files),
			(SELECT count(*) FROM receipt_files),
			count(*) FILTER (WHERE complaint IS NULL),
			count(*) FILTER (WHERE complaint >= today + interval '31 days'),
			count(*) FILTER (WHERE complaint >= today AND complaint < today + interval '31 days'),
			count(*) FILTER (WHERE complaint < today),
			count(*) FILTER (WHERE warranty IS NULL),
			count(*) FILTER (WHERE warranty >= today + interval '31 days'),
			count(*) FILTER (WHERE warranty >= today AND warranty < today + interval '31 days'),
			count(*) FILTER (WHERE warranty < today)
		FROM deadlines`).
		Scan(&result.Receipts, &result.Owners, &result.WithFiles, &result.AttachedFiles,
			&complaint.None, &complaint.Active, &complaint.EndingSoon, &complaint.Expired,
			&warranty.None, &warranty.Active, &warranty.EndingSoon, &warranty.Expired)
	return result, err
}
