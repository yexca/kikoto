package workflow

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/yexca/kikoto/backend/internal/storage"
)

// ReviewOptions chooses the runs a viewer dismisses from Needs attention.
type ReviewOptions struct {
	ViewerUserID int64
	CanViewAll   bool
	// RunIDs narrows the review to these runs; nil reviews every run the
	// viewer can dismiss.
	RunIDs []int64
}

// ReviewResult reports a review and what still needs the viewer's attention
// after it. A run may count both as candidates and as metadata.
type ReviewResult struct {
	Reviewed            int64 `json:"reviewed"`
	Remaining           int64 `json:"remaining"`
	RemainingCandidates int64 `json:"remainingCandidates"`
	RemainingMetadata   int64 `json:"remainingMetadata"`
}

// dismissibleRunCondition selects the runs that need the viewer's attention
// and that their review ends: neither a pending candidate nor a retryable
// metadata failure is dismissed.
func dismissibleRunCondition(viewerUserID int64, seen string) string {
	return `(` + attentionRunCondition(viewerUserID, seen) + ` AND NOT ` + pendingCandidateSQL + ` AND ` + pendingFailedMetadataSQL + ` = 0)`
}

// ReviewRuns marks the chosen runs reviewed for the viewer. Runs that cannot
// be dismissed, or that no longer need attention, stay as they are and count
// as remaining when they still need it.
func (s *Store) ReviewRuns(ctx context.Context, options ReviewOptions) (ReviewResult, error) {
	tx, err := storage.BeginTxWithBusyRetry(ctx, s.db)
	if err != nil {
		return ReviewResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	from := " FROM workflow_run AS run WHERE " + visibleRunSQL("run", options.ViewerUserID, options.CanViewAll)
	seen := visibleRunSQL("other", options.ViewerUserID, options.CanViewAll)
	chosen, chosenArgs := "", []any{}
	if options.RunIDs != nil {
		ids, err := json.Marshal(options.RunIDs)
		if err != nil {
			return ReviewResult{}, err
		}
		chosen, chosenArgs = " AND run.id IN (SELECT value FROM json_each(?))", append(chosenArgs, string(ids))
	}
	runIDs, err := queryRunIDs(ctx, tx, "SELECT run.id"+from+chosen+" AND "+dismissibleRunCondition(options.ViewerUserID, seen), chosenArgs)
	if err != nil {
		return ReviewResult{}, err
	}
	for _, runID := range runIDs {
		if err := ReviewRunTx(ctx, tx, options.ViewerUserID, runID); err != nil {
			return ReviewResult{}, err
		}
	}
	result := ReviewResult{Reviewed: int64(len(runIDs))}
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(`+pendingCandidateSQL+`), 0), COALESCE(SUM(`+pendingFailedMetadataSQL+` > 0), 0)`+
		from+" AND "+attentionRunCondition(options.ViewerUserID, seen)).
		Scan(&result.Remaining, &result.RemainingCandidates, &result.RemainingMetadata); err != nil {
		return ReviewResult{}, err
	}
	return result, tx.Commit()
}

// ReviewRunTx records that the viewer has seen the run's outcome.
func ReviewRunTx(ctx context.Context, tx *sql.Tx, viewerUserID, runID int64) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workflow_run_review (workflow_run_id, user_id, status, reviewed_at)
		VALUES (?, ?, 'reviewed', CURRENT_TIMESTAMP)
		ON CONFLICT(workflow_run_id, user_id) DO UPDATE SET
			status = 'reviewed',
			reviewed_at = CURRENT_TIMESTAMP
	`, runID, viewerUserID); err != nil {
		return err
	}
	return InsertEvent(ctx, tx, runID, EventSpec{
		Type:    "run.reviewed",
		Message: "Run marked reviewed",
		Detail:  map[string]any{"user_id": viewerUserID},
	})
}

func queryRunIDs(ctx context.Context, tx *sql.Tx, query string, args []any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
