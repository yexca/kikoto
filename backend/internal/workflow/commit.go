package workflow

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/yexca/kikoto/backend/internal/storage"
)

// FinishJob commits a claimed job's result in one transaction with what record
// adds to it, such as the run's completion event; record may be nil. It
// reports false, having written nothing, when the job no longer holds its
// lease or its run was cancelled, and the executor then starts nothing that
// follows from the result. A finish that writes domain state before the
// result, or keeps it whatever became of the run, calls FinishJobTx itself.
func (s *Store) FinishJob(ctx context.Context, lease JobLease, result JobResult, record func(tx *sql.Tx) error) (bool, error) {
	return s.commitResult(ctx, func(tx *sql.Tx) (bool, error) {
		return FinishJobTx(ctx, tx, lease, result)
	}, record)
}

// FinishUnclaimedJob is FinishJob for a job no executor claimed, which startup
// recovery settles.
func (s *Store) FinishUnclaimedJob(ctx context.Context, runID, jobID int64, result JobResult, record func(tx *sql.Tx) error) (bool, error) {
	return s.commitResult(ctx, func(tx *sql.Tx) (bool, error) {
		return FinishUnclaimedJobTx(ctx, tx, runID, jobID, result)
	}, record)
}

// FailJob fails a claimed job, its unfinished nodes, and its run with message
// and the code of its cause. A job that no longer holds its lease stays as it
// is.
func (s *Store) FailJob(ctx context.Context, lease JobLease, message string, code FailureCode) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "workflow job failed"
	}
	_, err := s.commitResult(ctx, func(tx *sql.Tx) (bool, error) {
		return FailJobTx(ctx, tx, lease, message, code)
	}, nil)
	return err
}

// StartNode marks a node of a claimed job running. A run cancelled meanwhile
// keeps its nodes cancelled.
func (s *Store) StartNode(ctx context.Context, lease JobLease, nodeRunID int64) error {
	_, err := s.commitResult(ctx, func(tx *sql.Tx) (bool, error) {
		return StartNodeTx(ctx, tx, lease, nodeRunID, nil)
	}, nil)
	return err
}

func (s *Store) commitResult(ctx context.Context, write func(tx *sql.Tx) (bool, error), record func(tx *sql.Tx) error) (bool, error) {
	tx, err := storage.BeginTxWithBusyRetry(ctx, s.db)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if settled, err := write(tx); err != nil || !settled {
		return false, err
	}
	if record != nil {
		if err := record(tx); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// LogWriteError logs a state write that failed while its caller carried on. A
// write cut short by cancellation is not logged: a service stop leaves the job
// to startup recovery, and a cancelled run has no result left to record.
func LogWriteError(ctx context.Context, level slog.Level, write string, err error, attrs ...any) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	slog.Log(context.WithoutCancel(ctx), level, "state write failed", append([]any{"write", write, "error", err}, attrs...)...)
}
