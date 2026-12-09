package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/outbound"
)

type remoteWorkFetchExecution struct {
	source        remoteSourceForUse
	manifest      remoteFetchManifestRecord
	plan          remoteWorkSavePlan
	workCode      string
	workID        int64
	cacheNodeID   int64
	promoteNodeID int64
	downloadLimit int64
	byteProgress  *remoteFetchByteProgress
}

type remoteFetchMaterializeCounts struct {
	skipped        int
	cacheHits      int
	cacheDownloads int
}

type remoteFetchItemOutcome struct {
	skipped         bool
	cacheHit        bool
	cacheDownloaded bool
}

func (s *Server) prepareRemoteWorkFetchExecution(
	ctx context.Context,
	runID int64,
	jobID int64,
	payload remoteWorkFetchJobPayload,
) (remoteWorkFetchExecution, error) {
	editionCode := firstNonBlankTrimmed(payload.EditionCode, payload.WorkCode)
	remoteCode := firstNonBlankTrimmed(payload.RemoteCode, payload.WorkCode)
	execution := remoteWorkFetchExecution{workCode: strings.ToUpper(strings.TrimSpace(editionCode))}
	source, err := s.loadRemoteSourceForUse(ctx, payload.SourceID)
	if err != nil {
		return execution, err
	}
	execution.source = source
	manifest, manifestErr := s.loadRemoteFetchManifest(ctx, runID)
	if manifestErr == nil {
		// Settle before an error message can trigger a plan refresh, which
		// resets the manifest to planned and would restage over a published root.
		if manifest, err = s.settleInterruptedRemoteFetchPublication(ctx, manifest); err != nil {
			return execution, err
		}
	}
	var plan remoteWorkSavePlan
	if manifestErr == nil && strings.TrimSpace(manifest.ErrorMessage) == "" {
		manifestErr = json.Unmarshal([]byte(manifest.PlanJSON), &plan)
	}
	if manifestErr != nil || plan.PrimaryCode == "" {
		var remoteWork kikoeru.Work
		var tracks []kikoeru.Track
		source, remoteWork, tracks, err = s.loadInstanceRemoteWorkTracksCached(ctx, payload.SourceID, remoteCode)
		if err != nil {
			return execution, err
		}
		execution.source = source
		execution.workCode = s.localCodeForRemoteWork(ctx, editionCode, remoteWork)
		if payload.EditionCode != "" && execution.workCode != normalizeWorkCode(payload.EditionCode) {
			return execution, errors.New("remote work no longer resolves to the selected edition")
		}
		plan, err = s.buildRemoteWorkSavePlanFromSnapshot(ctx, source, remoteWork, tracks, execution.workCode, payload.Paths, payload.LocalPaths, payload.TargetRoot, payload.Decisions)
		if err != nil {
			return execution, err
		}
		if manifest.ID > 0 {
			if err := s.refreshRemoteFetchManifestPlan(ctx, manifest.ID, plan); err != nil {
				return execution, err
			}
			manifest, err = s.loadRemoteFetchManifest(ctx, runID)
			if err != nil {
				return execution, err
			}
		}
	}
	if plan.Summary.Conflict > 0 {
		return execution, remoteWorkSaveConflictError{Summary: plan.Summary}
	}
	downloadLimit := s.remoteMediaDownloadLimitBytes(ctx)
	if err := validateRemoteFetchDownloadPlan(plan.Items, downloadLimit); err != nil {
		return execution, err
	}
	if err := s.ensureRemoteWorkSaveDiskReserve(plan, payload.MinFreeBytes, manifest.StagingRoot); err != nil {
		return execution, err
	}
	cacheNodeID, promoteNodeID, err := s.preparePersistedRemoteWorkFetchJob(ctx, runID, manifest)
	if err != nil {
		return execution, err
	}
	byteProgress, err := newRemoteFetchByteProgress(ctx, s, jobID, cacheNodeID, plan.Items)
	if err != nil {
		return execution, err
	}
	execution.manifest = manifest
	execution.plan = plan
	execution.workID = manifest.WorkID
	execution.cacheNodeID = cacheNodeID
	execution.promoteNodeID = promoteNodeID
	execution.downloadLimit = downloadLimit
	execution.byteProgress = byteProgress
	return execution, nil
}

func (s *Server) materializeRemoteWorkFetch(
	ctx context.Context,
	runID int64,
	jobID int64,
	execution remoteWorkFetchExecution,
) (remoteFetchMaterializeCounts, error) {
	counts := remoteFetchMaterializeCounts{}
	downloadSources := map[int64]remoteSourceForUse{execution.source.ID: execution.source}
	for index, item := range execution.plan.Items {
		if err := s.ensureWorkflowRunActive(ctx, runID); err != nil {
			return counts, err
		}
		outcome, err := s.materializeRemoteWorkFetchItem(ctx, runID, jobID, execution, index, item, downloadSources)
		if err != nil {
			return counts, err
		}
		if outcome.skipped {
			counts.skipped++
		}
		if outcome.cacheHit {
			counts.cacheHits++
		}
		if outcome.cacheDownloaded {
			counts.cacheDownloads++
		}
	}
	return counts, nil
}

func (s *Server) materializeRemoteWorkFetchItem(
	ctx context.Context,
	runID int64,
	jobID int64,
	execution remoteWorkFetchExecution,
	index int,
	item remoteWorkSavePlanItem,
	downloadSources map[int64]remoteSourceForUse,
) (remoteFetchItemOutcome, error) {
	totalProgress := len(execution.plan.Items) * 2
	job := workflowJobRecord{ID: jobID, RunID: runID}
	markProgress := func() {
		logWorkflowProgressWriteError(ctx, "update Fetch progress", job, updateWorkflowJobProgress(ctx, s.db, jobID, index+1, totalProgress))
		s.checkpointJobOrLog(ctx, job, "materialize", map[string]any{
			"index": index + 1, "itemKey": item.ItemKey, "action": item.Action,
		}, index+1, totalProgress)
	}
	markCacheProgress := func(current int, written int64) {
		logWorkflowProgressWriteError(ctx, "update Fetch cache progress", job, s.updateRemoteFetchCacheProgress(ctx, execution.cacheNodeID, current, len(execution.plan.Items), item, written))
	}
	if item.Action == "skip" || item.Action == "exclude" {
		markProgress()
		return remoteFetchItemOutcome{skipped: true}, nil
	}
	if item.Action == "copy_local" {
		markProgress()
		return remoteFetchItemOutcome{}, nil
	}
	markCacheProgress(index, 0)
	// The stored media item is resolved before anything is written, so a file
	// the listing does not know never reaches the cache without a record.
	mediaItemID, err := s.remoteFetchMediaItemID(ctx, execution.workID, item)
	if err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	cacheAbsPath, err := safeCachePath(s.cfg.CacheRoot, item.CachePath)
	if err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	releaseCacheLock, err := s.acquireCachePathLock(ctx, item.CachePath)
	if err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	defer releaseCacheLock()
	registerExistingCache := func(info os.FileInfo) (remoteFetchItemOutcome, error) {
		cacheSourceID := remoteFetchItemSourceID(item, execution.source.ID)
		if _, upsertErr := s.upsertCacheLocation(ctx, mediaItemID, cacheSourceID, item.CachePath, "", item.SizeBytes, nil, info.Size()); upsertErr != nil {
			return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, upsertErr)
		}
		markCacheProgress(index+1, 0)
		markProgress()
		return remoteFetchItemOutcome{cacheHit: true}, nil
	}
	if info, statErr := os.Stat(cacheAbsPath); statErr == nil && fileMatchesKnownSize(cacheAbsPath, item.SizeBytes, s.recordedFileSize(ctx, "cache", remoteFetchItemSourceID(item, execution.source.ID), item.CachePath)) {
		if item.Action == "cache_download" {
			item.Action, item.Status = "cache_hit", "cache_hit"
			execution.plan.Items[index] = item
			execution.plan.Summary = summarizeRemoteSavePlan(execution.plan.Items)
			if err := execution.byteProgress.skipDownload(index, item); err != nil {
				return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
			}
			if err := s.persistRemoteFetchCacheAction(ctx, execution.manifest.ID, item.TargetPath, "cache_hit", execution.plan); err != nil {
				return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
			}
		}
		return registerExistingCache(info)
	}
	if item.Action == "cache_hit" {
		// The plan may have been created before another cleanup removed the
		// file. Reclassify it durably so retries do not trust the stale hit.
		item.Action, item.Status = "cache_download", "remote_only"
		execution.plan.Items[index] = item
		execution.plan.Summary = summarizeRemoteSavePlan(execution.plan.Items)
		if err := s.persistRemoteFetchCacheAction(ctx, execution.manifest.ID, item.TargetPath, "cache_download", execution.plan); err != nil {
			return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
		}
		if err := execution.byteProgress.includeDownload(item); err != nil {
			return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(cacheAbsPath), 0o755); err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	if err := execution.byteProgress.begin(index, item); err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	downloadSourceID := remoteFetchItemSourceID(item, execution.source.ID)
	downloadSource, ok := downloadSources[downloadSourceID]
	if !ok {
		downloadSource, err = s.loadRemoteSourceForUse(ctx, downloadSourceID)
		if err != nil {
			return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
		}
		downloadSources[downloadSourceID] = downloadSource
	}
	written, err := s.downloadToFile(ctx, downloadSource, item.SourcePath, cacheAbsPath, remoteDownloadOptions{
		MaxBytes:      execution.downloadLimit,
		ExpectedBytes: item.SizeBytes,
		OnProgress: func(written int64) {
			execution.byteProgress.report(index, item, written)
		},
	})
	if err != nil {
		execution.byteProgress.abort(index, item)
		var blockedOrigin outbound.OriginNotAllowedError
		if downloadSource.Endpoint.RestrictOutboundHosts && errors.As(err, &blockedOrigin) {
			slog.Warn("remote Fetch origin blocked by source policy", "run_id", runID, "job_id", jobID, "source_id", downloadSource.ID, "origin", blockedOrigin.Origin, "error", err)
			if pauseErr := s.pauseRemoteFetchForOriginReview(ctx, runID, execution.cacheNodeID, jobID, execution.manifest.ID, downloadSource, blockedOrigin.Origin, index, totalProgress, execution.plan.Summary); pauseErr != nil {
				return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, pauseErr)
			}
			return remoteFetchItemOutcome{}, remoteOriginReviewError{Origin: blockedOrigin.Origin}
		}
		logWorkflowWriteError(ctx, "record Fetch manifest error", job, s.recordRemoteFetchManifestError(ctx, execution.manifest.ID, err))
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	if err := execution.byteProgress.complete(index+1, item, written); err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	cacheSourceID := remoteFetchItemSourceID(item, execution.source.ID)
	if _, err := s.upsertCacheLocation(ctx, mediaItemID, cacheSourceID, item.CachePath, "", item.SizeBytes, nil, written); err != nil {
		return remoteFetchItemOutcome{}, s.failRemoteFetchMaterialization(ctx, runID, execution.cacheNodeID, jobID, index, totalProgress, execution.plan.Summary, err)
	}
	markCacheProgress(index+1, written)
	markProgress()
	return remoteFetchItemOutcome{cacheDownloaded: true}, nil
}

func (s *Server) persistRemoteFetchCacheAction(ctx context.Context, manifestID int64, targetPath string, action string, plan remoteWorkSavePlan) error {
	if manifestID <= 0 {
		return nil
	}
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		UPDATE remote_fetch_manifest
		SET plan_json = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, string(planJSON), manifestID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE remote_fetch_manifest_item
		SET action = ?, error_message = '', updated_at = CURRENT_TIMESTAMP
		WHERE manifest_id = ? AND target_path = ?
	`, action, manifestID, targetPath); err != nil {
		return err
	}
	return tx.Commit()
}

func remoteFetchItemSourceID(item remoteWorkSavePlanItem, fallback int64) int64 {
	if item.RemoteSourceID > 0 {
		return item.RemoteSourceID
	}
	return fallback
}

func (s *Server) failRemoteFetchMaterialization(
	ctx context.Context,
	runID int64,
	nodeID int64,
	jobID int64,
	current int,
	total int,
	summary remoteWorkSaveSummary,
	err error,
) error {
	_ = finishWorkflowRunSimple(ctx, s.db, runID, nodeID, jobID, "failed", err.Error(), current, total, summary)
	return err
}

func (s *Server) finalizeRemoteWorkFetch(
	ctx context.Context,
	runID int64,
	jobID int64,
	execution remoteWorkFetchExecution,
	counts remoteFetchMaterializeCounts,
) (remoteWorkSaveResult, error) {
	if _, err := s.db.ExecContext(ctx, "UPDATE workflow_node_run SET status = 'succeeded', output_json = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?", mustJSON(map[string]any{
		"skipped": counts.skipped, "cache_hits": counts.cacheHits, "cache_downloads": counts.cacheDownloads,
		"bytes_current": execution.byteProgress.current, "bytes_total": execution.byteProgress.total, "bytes_unknown_items": execution.byteProgress.unknownItems,
	}), execution.cacheNodeID); err != nil {
		return remoteWorkSaveResult{}, err
	}
	manifest := execution.manifest
	if manifest.ID <= 0 {
		var err error
		manifest, err = s.loadRemoteFetchManifest(ctx, runID)
		if err != nil {
			return remoteWorkSaveResult{}, s.failRemoteWorkFetchPhase(ctx, runID, s.remoteFetchPublicationFailureNode(ctx, runID, execution.promoteNodeID), jobID, len(execution.plan.Items), len(execution.plan.Items)*2, execution.plan.Summary, err)
		}
	}
	// The library folders stay held from the first placement until the
	// published files are registered.
	ctx, release := s.withRemoteFetchFolderHold(ctx)
	defer release()
	promoted, err := s.stageAndPublishRemoteFetch(ctx, manifest, execution.plan)
	if err != nil {
		return remoteWorkSaveResult{}, s.failRemoteWorkFetchPhase(ctx, runID, s.remoteFetchPublicationFailureNode(ctx, runID, execution.promoteNodeID), jobID, len(execution.plan.Items), len(execution.plan.Items)*2, execution.plan.Summary, err)
	}
	return s.finishRemoteFetchAfterPublication(ctx, jobID, execution, manifest, promoted, counts)
}

// finishRemoteFetchAfterPublication registers a published Fetch and records
// its success. Once the swap started, a cancellation no longer stops the
// Fetch: its files are in place, so it registers them, succeeds, and queues
// its follow-up.
func (s *Server) finishRemoteFetchAfterPublication(ctx context.Context, jobID int64, execution remoteWorkFetchExecution, manifest remoteFetchManifestRecord, promoted int, counts remoteFetchMaterializeCounts) (remoteWorkSaveResult, error) {
	ctx = context.WithoutCancel(ctx)
	job := workflowJobRecord{ID: jobID, RunID: manifest.WorkflowRunID}
	s.checkpointJobOrLog(ctx, job, "published", map[string]any{"targetRoot": execution.plan.SaveRoot, "promoted": promoted}, len(execution.plan.Items), len(execution.plan.Items)*2)
	logWorkflowProgressWriteError(ctx, "update Fetch progress", job, updateWorkflowJobProgress(ctx, s.db, jobID, len(execution.plan.Items)*2, len(execution.plan.Items)*2))
	if err := s.markRemoteFetchPublished(ctx, jobID, execution.promoteNodeID, execution.plan, promoted); err != nil {
		return remoteWorkSaveResult{}, err
	}
	return s.finishPublishedRemoteFetch(ctx, manifest, execution.plan, &counts)
}

func (s *Server) markRemoteFetchPublished(ctx context.Context, jobID, nodeID int64, plan remoteWorkSavePlan, promoted int) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE workflow_node_run SET status = 'succeeded', output_json = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?", mustJSON(map[string]any{"staged": promoted, "verified": promoted, "published": promoted, "target_root": plan.SaveRoot}), nodeID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE workflow_job SET progress_current = ?, progress_total = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", len(plan.Items)*2, len(plan.Items)*2, jobID)
	return err
}

// remoteFetchPublicationFailureNode names the publication step an error
// belongs to: the first of Assemble, Verify, and Publish that has not
// succeeded, so a staging failure is not reported on Publish while Assemble
// keeps running.
func (s *Server) remoteFetchPublicationFailureNode(ctx context.Context, runID int64, fallback int64) int64 {
	var nodeRunID int64
	if err := s.db.QueryRowContext(ctx, `
		SELECT id
		FROM workflow_node_run
		WHERE workflow_run_id = ? AND node_id IN ('stage', 'verify', 'promote') AND status <> 'succeeded'
		ORDER BY position
		LIMIT 1
	`, runID).Scan(&nodeRunID); err != nil {
		return fallback
	}
	return nodeRunID
}

func (s *Server) failRemoteWorkFetchPhase(ctx context.Context, runID, nodeID, jobID int64, current, total int, summary remoteWorkSaveSummary, err error) error {
	_ = finishWorkflowRunSimple(ctx, s.db, runID, nodeID, jobID, "failed", err.Error(), current, total, summary)
	return err
}

func (s *Server) executeRemoteWorkFetchJob(ctx context.Context, job workflowJobRecord) error {
	var payload remoteWorkFetchJobPayload
	if err := decodeWorkflowJobPayload(job.PayloadJSON, &payload); err != nil {
		s.failJobOrLog(ctx, job, err.Error())
		return err
	}
	result, err := s.runRemoteWorkFetchJob(ctx, job.RunID, job.ID, payload)
	if err != nil {
		var reviewErr remoteOriginReviewError
		if errors.As(err, &reviewErr) {
			slog.Info("remote work fetch paused for source policy review", "run_id", job.RunID, "job_id", job.ID, "origin", reviewErr.Origin)
			return err
		}
		slog.Error("remote work fetch job failed", "run_id", job.RunID, "job_id", job.ID, "error", err)
		return err
	}
	slog.Info("remote work fetch job completed", "run_id", result.RunID, "job_id", result.JobID, "work_code", result.PrimaryCode)
	return nil
}

func (s *Server) runRemoteWorkFetchJob(ctx context.Context, runID int64, jobID int64, payload remoteWorkFetchJobPayload) (remoteWorkSaveResult, error) {
	manifest, err := s.loadRemoteFetchManifest(ctx, runID)
	if err != nil {
		return remoteWorkSaveResult{}, err
	}
	if result, resumed, err := s.resumeRemoteFetchPublication(ctx, manifest); resumed || err != nil {
		if errors.Is(err, errStoragePoolOffline) || errors.Is(err, errLibraryOffline) {
			// The manifest is unchanged, so a retry once the pool is back
			// finishes the publication.
			s.failJobOrLog(ctx, workflowJobRecord{ID: jobID, RunID: runID}, err.Error())
		}
		return result, err
	}
	execution, err := s.prepareRemoteWorkFetchExecution(ctx, runID, jobID, payload)
	if err != nil {
		s.failJobOrLog(ctx, workflowJobRecord{ID: jobID, RunID: runID}, err.Error())
		return remoteWorkSaveResult{}, err
	}
	counts, err := s.materializeRemoteWorkFetch(ctx, runID, jobID, execution)
	if err != nil {
		return remoteWorkSaveResult{}, err
	}
	// Materialization can downgrade a stale cache hit to a download after the
	// durable plan was created. Recompute the summary before publication and
	// the terminal workflow result reflects the action that actually ran.
	execution.plan.Summary = summarizeRemoteSavePlan(execution.plan.Items)
	return s.finalizeRemoteWorkFetch(ctx, runID, jobID, execution, counts)
}

func (s *Server) updateRemoteFetchCacheProgress(ctx context.Context, nodeRunID int64, current int, total int, item remoteWorkSavePlanItem, written int64) error {
	output := map[string]any{
		"current": current, "total": total, "item_key": item.ItemKey,
		"action": item.Action, "cache_path": item.CachePath, "target_path": item.TargetPath,
	}
	var bytesCurrent, bytesTotal int64
	var unknownItems int
	if err := s.db.QueryRowContext(ctx, `
		SELECT progress_bytes_current, progress_bytes_total, progress_bytes_unknown_items
		FROM workflow_job
		WHERE workflow_node_run_id = ? AND worker_type = 'remote_work_fetch'
		ORDER BY id DESC LIMIT 1
	`, nodeRunID).Scan(&bytesCurrent, &bytesTotal, &unknownItems); err == nil {
		output["bytes_current"] = bytesCurrent
		output["bytes_total"] = bytesTotal
		output["bytes_unknown_items"] = unknownItems
	}
	if written > 0 {
		output["bytes"] = written
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE workflow_node_run
		SET status = 'running', output_json = ?, started_at = COALESCE(started_at, CURRENT_TIMESTAMP)
		WHERE id = ?
	`, mustJSON(output), nodeRunID)
	return err
}

func (s *Server) preparePersistedRemoteWorkFetchJob(ctx context.Context, runID int64, manifest remoteFetchManifestRecord) (int64, int64, error) {
	if manifest.WorkID <= 0 || manifest.LocalSourceID <= 0 {
		return 0, 0, fmt.Errorf("remote fetch manifest is missing persisted work locations")
	}
	nodeIDs, err := workflowNodeIDsByNodeID(ctx, s.db, runID)
	if err != nil {
		return 0, 0, err
	}
	cacheNodeID := nodeIDs["cache"]
	promoteNodeID := nodeIDs["promote"]
	syncNodeID := nodeIDs["sync"]
	if cacheNodeID == 0 || promoteNodeID == 0 || syncNodeID == 0 {
		return 0, 0, fmt.Errorf("remote fetch workflow nodes are incomplete")
	}
	return cacheNodeID, promoteNodeID, nil
}
