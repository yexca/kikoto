package ranking

import (
	"context"
	"fmt"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	maxFullRetentionDays  = 365
	maxDailyRetentionDays = 10 * 365
)

// DefaultRetention is the retention of a server that configured none.
var DefaultRetention = Retention{FullDays: 30, DailyDays: 365}

// Retention keeps ranking history in tiers. Every changed snapshot stays for
// the full retention; after it, one snapshot per day in Japan stays for the
// daily retention, the one in effect at the end of that day. A variant's
// latest snapshot, the snapshots of a finished annual list, and any snapshot
// an account last displayed are always kept.
type Retention struct {
	FullDays int `json:"fullDays"`
	// DailyDays 0 keeps the daily snapshots forever.
	DailyDays int `json:"dailyDays"`
}

// Validate returns why the retention cannot be configured, if it cannot.
func (retention Retention) Validate() error {
	if retention.FullDays < 1 || retention.FullDays > maxFullRetentionDays {
		return fmt.Errorf("fullDays must be between 1 and %d", maxFullRetentionDays)
	}
	if retention.DailyDays != 0 && (retention.DailyDays < retention.FullDays || retention.DailyDays > maxDailyRetentionDays) {
		return fmt.Errorf("dailyDays must be 0 or between fullDays and %d", maxDailyRetentionDays)
	}
	return nil
}

// FullHistoryFrom is the earliest time whose every changed snapshot is kept.
func (retention Retention) FullHistoryFrom(now time.Time) time.Time {
	return now.UTC().AddDate(0, 0, -retention.FullDays)
}

// removableSnapshotsSQL selects the snapshots the retention removes. A
// snapshot's age is when the next snapshot of its variant replaced it, so a
// snapshot still in effect is never old.
const removableSnapshotsSQL = `
	WITH ordered AS (
		SELECT snapshot.id, snapshot.ranking_variant_id, snapshot.pulled_at,
			LEAD(snapshot.pulled_at) OVER (
				PARTITION BY snapshot.ranking_variant_id ORDER BY snapshot.pulled_at, snapshot.id
			) AS replaced_at
		FROM ranking_snapshot AS snapshot
	)
	SELECT ordered.id FROM ordered
	INNER JOIN ranking_variant AS variant ON variant.id = ordered.ranking_variant_id
	INNER JOIN ranking_list AS list ON list.id = variant.ranking_list_id
	WHERE ordered.replaced_at IS NOT NULL
		AND ordered.replaced_at < ?
		AND list.final_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM user_ranking_state AS state WHERE state.seen_snapshot_id = ordered.id)
		AND (
			date(ordered.pulled_at, '+9 hours') = date(ordered.replaced_at, '+9 hours')
			OR (? AND ordered.replaced_at < ?)
		)
`

func (retention Retention) removalArgs(now time.Time) []any {
	dailyCutoff := now.UTC()
	if retention.DailyDays > 0 {
		dailyCutoff = dailyCutoff.AddDate(0, 0, -retention.DailyDays)
	}
	return []any{sqlutil.Timestamp(retention.FullHistoryFrom(now)), retention.DailyDays > 0, sqlutil.Timestamp(dailyCutoff)}
}

// CountOldSnapshots counts the snapshots RemoveOldSnapshots would remove.
func (s *Store) CountOldSnapshots(ctx context.Context, retention Retention, now time.Time) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+removableSnapshotsSQL+")", retention.removalArgs(now)...).Scan(&count)
	return count, err
}

// RemoveOldSnapshots removes the snapshots the retention no longer keeps, then
// the entries that no kept snapshot of their variant holds, so the history
// that remains keeps its titles and circles.
func (s *Store) RemoveOldSnapshots(ctx context.Context, retention Retention, now time.Time) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, "DELETE FROM ranking_snapshot WHERE id IN ("+removableSnapshotsSQL+")", retention.removalArgs(now)...)
	if err != nil {
		return 0, err
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM ranking_entry
		WHERE NOT EXISTS (
			SELECT 1 FROM ranking_snapshot_item AS item
			INNER JOIN ranking_snapshot AS snapshot ON snapshot.id = item.snapshot_id
			WHERE snapshot.ranking_variant_id = ranking_entry.ranking_variant_id AND item.primary_code = ranking_entry.primary_code
		)
	`); err != nil {
		return 0, err
	}
	return int(removed), tx.Commit()
}
