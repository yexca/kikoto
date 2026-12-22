package httpapi

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/yexca/kikoto/backend/internal/ranking"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// workflowJobType is what the runner, a cancellation, and a retry need to know
// about the jobs of one worker type. Only Run is required.
type workflowJobType struct {
	// Run executes a claimed job and records its result.
	Run func(ctx context.Context, job workflowJobRecord) error
	// OnCancelTx settles the domain state of a run in the transaction that
	// cancels it.
	OnCancelTx func(ctx context.Context, tx *sql.Tx, runID int64) error
	// AfterCancel follows a committed cancellation. executing reports that an
	// executor still works on the job and settles what it did itself.
	AfterCancel func(ctx context.Context, runID int64, executing bool)
	// OnRequeueTx prepares the domain state in the transaction that queues the
	// job again.
	OnRequeueTx func(ctx context.Context, tx *sql.Tx, job workflowJobRecord, reason string) error
	// AfterAttempt follows every execution, whether the job ended, waits for a
	// retry, or was interrupted by a service stop.
	AfterAttempt func(ctx context.Context)
	// AfterEnd follows a job that ended; runErr is nil when it succeeded.
	AfterEnd func(ctx context.Context, job workflowJobRecord, runErr error)
}

// workflowJobTypes maps each worker type to how its jobs are handled.
func (s *Server) workflowJobTypes() map[string]workflowJobType {
	// A sync may have learned new genre ids; learn their preferred-language
	// names in the background without delaying the job's settlement.
	learnGenreNames := func(ctx context.Context, _ workflowJobRecord, _ error) {
		s.queueGenreNameLearning(ctx, "metadata_sync")
	}
	return map[string]workflowJobType{
		"llm_translation":             {Run: s.stopLLMTranslationJob, OnCancelTx: cancelLLMTranslationTx},
		aiTranslationWorkerType:       {Run: s.executeAITranslationJob, OnCancelTx: cancelAITranslationTx},
		asrWorkerType:                 {Run: s.executeASRTranscriptionJob, OnCancelTx: cancelASRTranscriptionTx},
		"remote_source_track":         {Run: s.executeRemoteWorkTrackJob, AfterEnd: s.notifyRemoteTrackEnd},
		"remote_bulk_action":          {Run: s.executeRemoteBulkActionJob},
		"remote_work_fetch":           {Run: s.executeRemoteWorkFetchJob, OnRequeueTx: prepareRemoteFetchRetry, AfterEnd: s.notifyRemoteFetchEnd},
		"remote_media_cache":          {Run: s.executeRemoteMediaCacheJob},
		"local_library_scan":          {Run: s.executeLocalScanJob},
		recordScanWorkerType:          {Run: s.executeRecordScanJob},
		recordProbeWorkerType:         {Run: s.executeRecordProbeJob},
		localMediaIndexWorkerType:     {Run: s.executeLocalMediaIndexJob},
		sourcePresenceCheckWorkerType: {Run: s.executeSourcePresenceCheckJob},
		"metadata_sync":               {Run: s.executeDLsiteMetadataSyncJob, AfterEnd: learnGenreNames},
		"metadata_family_sync":        {Run: s.executeWorkMetadataSyncJob, AfterEnd: learnGenreNames},
		genreNameWorkerType:           {Run: s.executeGenreNameLearningJob},
		"media_cache_limit_cleanup":   {Run: s.executeMediaCacheLimitCleanupJob},
		"media_cache_cleanup":         {Run: s.executeMediaCacheCleanupJob},
		"local_media_delete":          {Run: s.executeLocalMediaDeleteJob},
		"local_location_cleanup":      {Run: s.executeLocalLocationCleanupJob},
		"media_location_cleanup":      {Run: s.executeMediaLocationCleanupJob},
		workFolderEditWorkerType:      {Run: s.executeWorkFolderEditJob, AfterCancel: s.settleWorkFolderEditAfterCancel},
		"cache_orphan_cleanup":        {Run: s.executeCacheOrphanCleanupJob},
		"unlinked_work_source_check":  {Run: s.executeUnlinkedWorkSourceCheckJob},
		"custom_workflow":             {Run: s.executeWorkflowGraphJob, AfterEnd: learnGenreNames},
		"availability_watch":          {Run: s.executeAvailabilityWatchJob},
		creatorSubscriptionWorkerType: {Run: s.executeCreatorSubscriptionRefreshJob},
		ranking.WorkerType: {
			Run: s.executeRankingPullJob, OnCancelTx: s.rankings.CancelRunTx,
			AfterCancel:  func(ctx context.Context, _ int64, _ bool) { s.rankings.PlanDispatch(ctx) },
			AfterAttempt: s.rankings.SettleEndedPulls,
		},
		shownWorksMetadataSyncWorkflowCode: {Run: s.executeShownWorksMetadataSyncJob, AfterEnd: learnGenreNames},
		"shown_works_source_check":         {Run: s.executeShownWorksSourceCheckJob},
		databaseOptimizeWorkerType:         {Run: s.executeDatabaseOptimizeJob},
		databaseBackupWorkerType:           {Run: s.executeDatabaseBackupJob},
	}
}

// runJobTypes returns how each kind of job the run queued is handled.
func (s *Server) runJobTypes(ctx context.Context, tx *sql.Tx, runID int64) ([]workflowJobType, error) {
	workerTypes, err := workflow.RunWorkerTypes(ctx, tx, runID)
	if err != nil {
		return nil, err
	}
	registered := s.workflowJobTypes()
	types := make([]workflowJobType, 0, len(workerTypes))
	for _, workerType := range workerTypes {
		types = append(types, registered[workerType])
	}
	return types, nil
}

func (s *Server) afterWorkflowJobEnd(ctx context.Context, job workflowJobRecord, runErr error) {
	if after := s.workflowJobTypes()[job.WorkerType].AfterEnd; after != nil {
		after(ctx, job, runErr)
	}
}

func workflowJobEndStatus(runErr error) string {
	if runErr != nil {
		return "failed"
	}
	return "succeeded"
}

func (s *Server) notifyRemoteFetchEnd(ctx context.Context, job workflowJobRecord, runErr error) {
	var payload remoteWorkFetchJobPayload
	if err := decodeWorkflowJobPayload(job.PayloadJSON, &payload); err != nil {
		return
	}
	if err := s.createRemoteFetchNotification(ctx, job.RunID, workflowJobEndStatus(runErr), payload); err != nil {
		slog.Error("create remote fetch notification", "run_id", job.RunID, "error", err)
	}
}

func (s *Server) notifyRemoteTrackEnd(ctx context.Context, job workflowJobRecord, runErr error) {
	var payload remoteWorkTrackJobPayload
	if err := decodeWorkflowJobPayload(job.PayloadJSON, &payload); err != nil {
		return
	}
	if err := s.createRemoteTrackNotification(ctx, job.RunID, workflowJobEndStatus(runErr), payload); err != nil {
		slog.Error("create remote track notification", "run_id", job.RunID, "error", err)
	}
}

// settleWorkFolderEditAfterCancel settles a cancelled edit no executor holds,
// such as one waiting for a retry, for recovery after a restart, or for the
// library folders, behind any job that is changing them. An executor settles
// its own. A stop that ends the wait leaves the edit for the next start.
func (s *Server) settleWorkFolderEditAfterCancel(_ context.Context, runID int64, executing bool) {
	if !executing {
		s.Go(func(ctx context.Context) { s.settleCancelledWorkFolderEdit(ctx, runID) })
	}
}

func cancelLLMTranslationTx(ctx context.Context, tx *sql.Tx, runID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE llm_translation_task SET state=CASE WHEN state='requesting' THEN 'uncertain' ELSE 'cancelled' END,failure_code=CASE WHEN state='requesting' THEN 'cancelled_result_unknown' ELSE 'cancelled' END,updated_at=CURRENT_TIMESTAMP WHERE workflow_run_id=? AND state IN ('pending','failed','requesting')`, runID)
	return err
}

// cancelAITranslationTx stops everything not yet sent; a request in flight
// keeps an unknown result.
func cancelAITranslationTx(ctx context.Context, tx *sql.Tx, runID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE translation_item
		SET state = CASE WHEN state = 'requesting' THEN 'uncertain' ELSE 'cancelled' END,
		failure_code = CASE WHEN state = 'requesting' THEN 'cancelled_result_unknown' ELSE 'cancelled' END, updated_at = CURRENT_TIMESTAMP
		WHERE workflow_run_id = ? AND state IN ('queued', 'requesting')`, runID)
	return err
}

func cancelASRTranscriptionTx(ctx context.Context, tx *sql.Tx, runID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE asr_transcription SET state='cancelled',failure_code=?,updated_at=CURRENT_TIMESTAMP WHERE workflow_run_id=? AND state IN ('pending','requesting','failed')`, asrFailureCancelled, runID)
	return err
}
