package httpapi

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

func (s *Server) ensureWorkflowRunActive(ctx context.Context, runID int64) error {
	var status string
	if err := s.db.QueryRowContext(ctx, "SELECT status FROM workflow_run WHERE id = ?", runID).Scan(&status); err != nil {
		return err
	}
	if status == "queued" || status == "running" {
		return nil
	}
	return fmt.Errorf("workflow run is %s", status)
}

func updateWorkflowJobProgress(ctx context.Context, db *sqlutil.DB, jobID int64, current int, total int) error {
	_, err := db.ExecContext(ctx, `
		UPDATE workflow_job
		SET progress_current = ?,
			progress_total = ?,
			heartbeat_at = CASE WHEN status = 'running' THEN CURRENT_TIMESTAMP ELSE heartbeat_at END,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, current, total, jobID)
	return err
}

// finishClaimedJob is workflow.Store.FinishJob for a job this runner claimed.
func (s *Server) finishClaimedJob(ctx context.Context, job workflowJobRecord, result workflow.JobResult, record func(tx *sql.Tx) error) (bool, error) {
	return s.workflowStore.FinishJob(ctx, job.lease(), result, record)
}

// finishRecoverableJob is finishClaimedJob for a result that startup recovery
// may also record, before any executor claims a job; job then has no lease.
func (s *Server) finishRecoverableJob(ctx context.Context, job workflowJobRecord, result workflow.JobResult, record func(tx *sql.Tx) error) (bool, error) {
	if job.LockedBy != "" {
		return s.finishClaimedJob(ctx, job, result, record)
	}
	return s.workflowStore.FinishUnclaimedJob(ctx, job.RunID, job.ID, result, record)
}

// completedJobCheckpoint is the checkpoint of a job that worked through its
// items.
func completedJobCheckpoint(detail any, current, total int) map[string]any {
	return map[string]any{"phase": "completed", "detail": detail, "progressCurrent": current, "progressTotal": total}
}

// startJobNode is workflow.Store.StartNode for a job this runner claimed.
func (s *Server) startJobNode(ctx context.Context, job workflowJobRecord, nodeRunID int64) error {
	return s.workflowStore.StartNode(ctx, job.lease(), nodeRunID)
}
