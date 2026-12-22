package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

func (s *Server) runWorkflowCoordinator(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	stagingCleanupTicker := time.NewTicker(remoteFetchStagingCleanupPeriod)
	defer stagingCleanupTicker.Stop()
	followUpRetryTicker := time.NewTicker(remoteFetchFollowUpRetryPeriod)
	defer followUpRetryTicker.Stop()
	databaseCleanupTimer := time.NewTimer(databaseAutoCleanupInitialDelay)
	defer databaseCleanupTimer.Stop()
	databaseBackupTimer := time.NewTimer(databaseBackupCheckInitialDelay)
	defer databaseBackupTimer.Stop()
	outdatedSummariesQueued := false
	for {
		if s.layoutMigrationActive.Load() {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				continue
			}
		}
		outdatedSummariesQueued = s.coordinateWorkflows(ctx, outdatedSummariesQueued)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-stagingCleanupTicker.C:
			if _, err := s.cleanupExpiredRemoteFetchStaging(ctx, time.Now()); err != nil && !errors.Is(err, context.Canceled) {
				slog.Error("clean expired remote Fetch staging", "error", err)
			}
		case <-followUpRetryTicker.C:
			s.retryRemoteFetchFollowUps(ctx)
		case <-databaseCleanupTimer.C:
			s.runAutomaticDatabaseCleanup(ctx)
			databaseCleanupTimer.Reset(databaseAutoCleanupPeriod)
		case <-databaseBackupTimer.C:
			s.queueDueDatabaseBackup(ctx, time.Now())
			databaseBackupTimer.Reset(databaseBackupCheckPeriod)
		}
	}
}

// coordinateWorkflows runs one pass of the coordinator's periodic work. A pass
// that finds nothing to do only reads. Card summaries of another version are
// queued until that succeeds once: the version is fixed for the process, and
// database triggers queue every later change. It reports whether that is done.
func (s *Server) coordinateWorkflows(ctx context.Context, outdatedSummariesQueued bool) bool {
	if err := s.dispatchDueScheduledWorkflowTrigger(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("dispatch scheduled custom workflow", "error", err)
	}
	s.settleOrphanedWorkflowJobs(ctx)
	s.reconcileInterruptedRankingSchedulesBestEffort(ctx)
	if !outdatedSummariesQueued {
		err := withDatabaseBusyRetry(ctx, func() error { return s.libraryStore.QueueOutdatedSnapshotCardSummaries(ctx) })
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("queue outdated snapshot card summaries", "error", err)
		}
		outdatedSummariesQueued = err == nil
	}
	if _, err := s.backfillSnapshotCardSummaries(ctx, snapshotCardSummaryBackfillBatch); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("backfill snapshot card summaries", "error", err)
	}
	return outdatedSummariesQueued
}

// settleOrphanedWorkflowJobs settles running jobs whose lease no executor in
// this process holds, such as a job whose executor exited and whose own
// settlement write failed. Jobs with a live executor are never touched,
// however long their heartbeat has been delayed.
func (s *Server) settleOrphanedWorkflowJobs(ctx context.Context) {
	result, err := s.workflowStore.SettleOrphans(ctx, workflow.OrphanSweep{
		Reason: "executor no longer holds the lease", LiveLeases: s.workflowLeases.live, CanViewAll: true,
	})
	if err != nil {
		// A job that settled while the sweep read it makes the sweep's write
		// conflict with its snapshot; the next tick sees the settled state.
		if !errors.Is(err, context.Canceled) && !isDatabaseBusyError(err) {
			slog.Error("settle orphaned workflow jobs", "error", err)
		}
		return
	}
	if result.Changed() > 0 {
		slog.Warn("settled orphaned workflow jobs", "requeued", result.Requeued, "failed", result.Failed)
	}
}
