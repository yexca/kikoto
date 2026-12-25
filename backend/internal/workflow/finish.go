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
	// FailureCode is why the run did not succeed, when that is known.
	FailureCode FailureCode
	Nodes       []NodeResult
	// UnfinishedNodes is what becomes of the run's other nodes that have not
	// finished, as when a failure skips the rest. A node that already names an
	// error keeps it. Without a status they stay as they are.
	UnfinishedNodes NodeOutcome
	Progress        *JobProgress
	Checkpoint      any
	Summary         any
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
	// OutputPatch is merged into the recorded output instead of replacing it.
	OutputPatch  any
	ErrorMessage string
}

// NodeOutcome is an outcome that several nodes share.
type NodeOutcome struct {
	Status, ErrorMessage string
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
	return recordJobResultTx(ctx, tx, lease, result, " AND status = 'running' AND locked_by = ? AND locked_by <> ''"+runNotCancelledSQL, lease.LockedBy)
}

const runNotCancelledSQL = ` AND NOT EXISTS (
	SELECT 1 FROM workflow_run AS run WHERE run.id = workflow_job.workflow_run_id AND run.status = 'cancelled'
)`

// FailJobTx is FinishJobTx for a job that stopped with message: the job, its
// run, every node that has not finished, and the run's triggers show it.
func FailJobTx(ctx context.Context, tx *sql.Tx, lease JobLease, message string, code FailureCode) (bool, error) {
	return FinishJobTx(ctx, tx, lease, JobResult{
		Status: "failed", ErrorMessage: message, FailureCode: code, UnfinishedNodes: NodeOutcome{Status: "failed", ErrorMessage: message},
		Summary: map[string]any{"error": message},
	})
}

// FinishUnclaimedJobTx is FinishJobTx for startup recovery, which settles jobs
// before any executor claims one: only a cancellation keeps the result out.
func FinishUnclaimedJobTx(ctx context.Context, tx *sql.Tx, runID, jobID int64, result JobResult) (bool, error) {
	return recordJobResultTx(ctx, tx, JobLease{RunID: runID, JobID: jobID}, result, " AND status <> 'cancelled'"+runNotCancelledSQL)
}

// FinishPublishedJobTx records the result of a job whose effect is already in
// place, whatever state the job is in: a Fetch succeeds once its files are
// published, though its run was cancelled meanwhile or no executor holds it.
func FinishPublishedJobTx(ctx context.Context, tx *sql.Tx, runID, jobID int64, result JobResult) error {
	_, err := recordJobResultTx(ctx, tx, JobLease{RunID: runID, JobID: jobID}, result, "")
	return err
}

// recordJobResultTx writes result when the job still meets condition, which
// continues a WHERE clause on workflow_job. It reports whether it did.
func recordJobResultTx(ctx context.Context, tx *sql.Tx, lease JobLease, result JobResult, condition string, conditionArgs ...any) (bool, error) {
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
		WHERE id = ? AND workflow_run_id = ?`+condition,
		append([]any{jobStatus, result.ErrorMessage, current, total, checkpointJSON, lease.JobID, lease.RunID}, conditionArgs...)...)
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
	if rest := result.UnfinishedNodes; rest.Status != "" {
		if !workflowStatusFinished(rest.Status) {
			return false, fmt.Errorf("workflow nodes cannot finish with status %q", rest.Status)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE workflow_node_run
			SET status = ?, error_message = CASE WHEN error_message <> '' THEN error_message ELSE ? END, finished_at = CURRENT_TIMESTAMP
			WHERE workflow_run_id = ? AND status IN ('queued', 'running')
		`, rest.Status, rest.ErrorMessage, lease.RunID); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_run
		SET status = ?, failure_code = ?, summary_json = COALESCE(?, summary_json), finished_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, result.Status, string(result.FailureCode), summaryJSON, lease.RunID); err != nil {
		return false, err
	}
	if err := RecordTriggerResultTx(ctx, tx, lease.RunID, result.Status, cmp.Or(result.TriggerError, result.ErrorMessage)); err != nil {
		return false, err
	}
	if err := settleRunNotificationsTx(ctx, tx, lease.RunID, result.Status); err != nil {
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
	patchJSON, err := marshalReplacement(node.OutputPatch)
	if err != nil {
		return err
	}
	// A skipped node never started.
	_, err = tx.ExecContext(ctx, `
		UPDATE workflow_node_run
		SET status = ?, error_message = ?, input_json = COALESCE(?, input_json),
			output_json = COALESCE(?, json_patch(COALESCE(NULLIF(output_json, ''), '{}'), ?), output_json),
			started_at = COALESCE(started_at, CASE WHEN ? <> 'skipped' THEN CURRENT_TIMESTAMP END), finished_at = CURRENT_TIMESTAMP
		WHERE id = ? AND workflow_run_id = ?
	`, status, node.ErrorMessage, inputJSON, outputJSON, patchJSON, status, node.NodeRunID, runID)
	return err
}

// StartNodeTx marks a node running while lease holds the running job, and
// records its input when input is not nil. It reports false, having changed
// nothing, when FinishJobTx would refuse the job's result, so a cancelled
// run's nodes stay cancelled.
func StartNodeTx(ctx context.Context, tx *sql.Tx, lease JobLease, nodeRunID int64, input any) (bool, error) {
	if held, err := leaseHeldTx(ctx, tx, lease); err != nil || !held {
		return false, err
	}
	inputJSON, err := marshalReplacement(input)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE workflow_node_run
		SET status = 'running', error_message = '', input_json = COALESCE(?, input_json),
			started_at = COALESCE(started_at, CURRENT_TIMESTAMP), finished_at = NULL
		WHERE id = ? AND workflow_run_id = ?
	`, inputJSON, nodeRunID, lease.RunID)
	return err == nil, err
}

// FinishNodeTx records the result of a node whose job goes on, under the rule
// of StartNodeTx.
func FinishNodeTx(ctx context.Context, tx *sql.Tx, lease JobLease, node NodeResult) (bool, error) {
	if held, err := leaseHeldTx(ctx, tx, lease); err != nil || !held {
		return false, err
	}
	err := finishNodeTx(ctx, tx, lease.RunID, node.Status, node)
	return err == nil, err
}

func leaseHeldTx(ctx context.Context, tx *sql.Tx, lease JobLease) (bool, error) {
	var held bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM workflow_job AS job INNER JOIN workflow_run AS run ON run.id = job.workflow_run_id
		WHERE job.id = ? AND run.id = ? AND job.status = 'running' AND job.locked_by = ? AND job.locked_by <> '' AND run.status <> 'cancelled'
	)`, lease.JobID, lease.RunID, lease.LockedBy).Scan(&held)
	return held, err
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
