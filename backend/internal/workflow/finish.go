package workflow

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// JobResult is the outcome a job records for itself, its nodes, and its run. A
// nil Progress, Checkpoint, or Summary keeps what is recorded.
type JobResult struct {
	// Status is the run's final status. The job and each node share it unless
	// they name their own.
	Status string
	// JobStatus is the job's own status when it differs from the run's, as for
	// a job that did all its work and left the run partial.
	JobStatus string
	// ErrorMessage is the job's error.
	ErrorMessage string
	Nodes        []NodeResult
	Progress     *JobProgress
	Checkpoint   any
	Summary      any
	// TriggerError is what the run's triggers show when it did not succeed;
	// empty shows ErrorMessage.
	TriggerError string
}

// NodeResult is one node's outcome. A nil Input or Output keeps what is
// recorded. A node the run does not have is passed over.
type NodeResult struct {
	NodeRunID     int64
	Status        string
	Input, Output any
	ErrorMessage  string
}

// JobProgress is a job's final item progress.
type JobProgress struct {
	Current, Total int
}

// FinishJobTx records a job's result on the job, its nodes, its run, and the
// run's triggers, and releases the lease. The caller owns the transaction, so
// the domain state the job produced commits with its result or not at all.
//
// The result counts only while lease still holds the running job. Otherwise,
// because the run was cancelled or the job was settled or claimed again since,
// it reports false and has changed nothing. The caller then rolls back, unless
// it keeps domain state that is true whatever became of the run, and starts
// nothing that follows from the result.
func FinishJobTx(ctx context.Context, tx *sql.Tx, lease JobLease, result JobResult) (bool, error) {
	jobStatus := cmp.Or(result.JobStatus, result.Status)
	for _, status := range []string{result.Status, jobStatus} {
		if !workflowStatusFinished(status) {
			return false, fmt.Errorf("workflow job cannot finish with status %q", status)
		}
	}
	checkpointJSON, err := marshalReplacement(result.Checkpoint)
	if err != nil {
		return false, err
	}
	summaryJSON, err := marshalReplacement(result.Summary)
	if err != nil {
		return false, err
	}
	var current, total any
	if result.Progress != nil {
		current, total = result.Progress.Current, result.Progress.Total
	}
	updated, err := tx.ExecContext(ctx, `
		UPDATE workflow_job
		SET status = ?, error_message = ?,
			progress_current = COALESCE(?, progress_current), progress_total = COALESCE(?, progress_total),
			checkpoint_json = COALESCE(?, checkpoint_json),
			locked_by = '', locked_at = NULL, heartbeat_at = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND workflow_run_id = ? AND status = 'running' AND locked_by = ? AND locked_by <> ''
			AND NOT EXISTS (SELECT 1 FROM workflow_run AS run WHERE run.id = workflow_job.workflow_run_id AND run.status = 'cancelled')
	`, jobStatus, result.ErrorMessage, current, total, checkpointJSON, lease.JobID, lease.RunID, lease.LockedBy)
	if err != nil {
		return false, err
	}
	if held, err := updated.RowsAffected(); err != nil || held == 0 {
		return false, err
	}
	for _, node := range result.Nodes {
		if err := finishNodeTx(ctx, tx, lease.RunID, cmp.Or(node.Status, result.Status), node); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_run
		SET status = ?, summary_json = COALESCE(?, summary_json), finished_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, result.Status, summaryJSON, lease.RunID); err != nil {
		return false, err
	}
	if err := RecordTriggerResultTx(ctx, tx, lease.RunID, result.Status, cmp.Or(result.TriggerError, result.ErrorMessage)); err != nil {
		return false, err
	}
	return true, nil
}

func finishNodeTx(ctx context.Context, tx *sql.Tx, runID int64, status string, node NodeResult) error {
	if !workflowStatusFinished(status) {
		return fmt.Errorf("workflow node cannot finish with status %q", status)
	}
	inputJSON, err := marshalReplacement(node.Input)
	if err != nil {
		return err
	}
	outputJSON, err := marshalReplacement(node.Output)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE workflow_node_run
		SET status = ?, error_message = ?,
			input_json = COALESCE(?, input_json), output_json = COALESCE(?, output_json),
			started_at = COALESCE(started_at, CURRENT_TIMESTAMP), finished_at = CURRENT_TIMESTAMP
		WHERE id = ? AND workflow_run_id = ?
	`, status, node.ErrorMessage, inputJSON, outputJSON, node.NodeRunID, runID)
	return err
}

// runTriggersSQL selects the trigger that queued a run and every trigger whose
// request joined it while it was queued. It takes the run id twice.
const runTriggersSQL = `(
	SELECT trigger_id FROM workflow_run WHERE id = ?
	UNION
	SELECT joined.value FROM workflow_run, json_each(workflow_run.input_json, '$.joined_trigger_ids') AS joined
	WHERE workflow_run.id = ? AND json_valid(workflow_run.input_json)
)`

// RecordTriggerResultTx records a finished run on the triggers that asked for
// it: a success, or the message they show when it did not succeed.
func RecordTriggerResultTx(ctx context.Context, tx *sql.Tx, runID int64, status, message string) error {
	if status == "succeeded" {
		_, err := tx.ExecContext(ctx, `
			UPDATE workflow_trigger SET last_success_at = CURRENT_TIMESTAMP, last_error_message = '', updated_at = CURRENT_TIMESTAMP
			WHERE id IN `+runTriggersSQL, runID, runID)
		return err
	}
	if strings.TrimSpace(message) == "" {
		message = "workflow completed with status " + status
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE workflow_trigger SET last_error_message = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id IN `+runTriggersSQL, message, runID, runID)
	return err
}

// marshalReplacement encodes value for a column COALESCE keeps when it is nil.
func marshalReplacement(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	return marshal(value)
}
