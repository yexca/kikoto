package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// An executor that fails records the failure on its job and then returns its
// own error, and it writes progress, checkpoints, run events, and source
// health as it goes. When one of these writes fails, the executor carries on
// with what it was doing: the write is the last thing it does on its way out,
// or it records state that a later write replaces. The runner still settles a
// job its executor left running under its lease (settleUnfinishedWorkflowJob).
// The failed write is logged here with the job's context instead of being
// dropped, so a lost workflow state write is never silent;
// scripts/check-go-dropped-errors.go rejects a blank-assigned result of these
// writes.

// logWorkflowWriteError logs a failed write of a job's or run's result, such
// as its failure, its finish, or the folders it returns to the library.
func logWorkflowWriteError(ctx context.Context, write string, job workflowJobRecord, err error) {
	workflow.LogWriteError(ctx, slog.LevelError, write, err, workflowJobLogAttrs(job)...)
}

// logWorkflowProgressWriteError logs a failed write of a job's progress, a
// checkpoint, or a run event. A later write replaces a lost one, and a resumed
// job repeats the steps since the last checkpoint it recorded.
func logWorkflowProgressWriteError(ctx context.Context, write string, job workflowJobRecord, err error) {
	workflow.LogWriteError(ctx, slog.LevelWarn, write, err, workflowJobLogAttrs(job)...)
}

// failJobOrLog fails the claimed job and its run with cause, for an executor
// that returns the failure itself. The run's failure code comes from the
// cause's type.
func (s *Server) failJobOrLog(ctx context.Context, job workflowJobRecord, cause error) {
	s.failJobAsOrLog(ctx, job, cause, cause.Error())
}

// failJobAsOrLog is failJobOrLog for a cause whose own message does not belong
// on the run, such as one that names a folder.
func (s *Server) failJobAsOrLog(ctx context.Context, job workflowJobRecord, cause error, message string) {
	logWorkflowWriteError(ctx, "fail workflow job", job, s.failClaimedWorkflowJob(ctx, job, message, runfailure.Classify(cause)))
}

// failUnavailableRequesterOrLog fails a job whose requester's account could
// not be loaded. An account that was deleted or switched off revokes what the
// run was allowed to do.
func (s *Server) failUnavailableRequesterOrLog(ctx context.Context, job workflowJobRecord, err error, message string) {
	if errors.Is(err, sql.ErrNoRows) {
		err = workflow.NewCodedFailure(workflow.FailurePermissionRevoked, message)
	}
	s.failJobAsOrLog(ctx, job, err, message)
}

// failureOf is the message and the failure code of a job result that cause
// stopped; both are empty without one.
func failureOf(cause error) (string, workflow.FailureCode) {
	if cause == nil {
		return "", ""
	}
	return cause.Error(), runfailure.Classify(cause)
}

// checkpointJobOrLog records the job's progress checkpoint.
func (s *Server) checkpointJobOrLog(ctx context.Context, job workflowJobRecord, phase string, detail any, current int, total int) {
	logWorkflowProgressWriteError(ctx, "checkpoint workflow job "+phase, job, s.updateWorkflowJobCheckpoint(ctx, job.ID, phase, detail, current, total))
}

// recordRunEventOrLog adds an event to the run's activity.
func (s *Server) recordRunEventOrLog(ctx context.Context, runID int64, level string, eventType string, message string, detail any) {
	err := s.recordWorkflowRunEvent(ctx, runID, level, eventType, message, detail)
	logWorkflowProgressWriteError(ctx, "record workflow run event "+eventType, workflowJobRecord{RunID: runID}, err)
}

// setSourceHealthOrLog records the health a source request just observed. A
// lost write leaves the earlier health until the next request records it.
func (s *Server) setSourceHealthOrLog(ctx context.Context, sourceID int64, status string) {
	workflow.LogWriteError(ctx, slog.LevelWarn, "record source health", s.updateSourceHealth(ctx, sourceID, status), "source_id", sourceID, "status", status)
}

func workflowJobLogAttrs(job workflowJobRecord) []any {
	attrs := []any{"run_id", job.RunID, "job_id", job.ID}
	if job.WorkerType != "" {
		attrs = append(attrs, "worker_type", job.WorkerType)
	}
	return attrs
}
