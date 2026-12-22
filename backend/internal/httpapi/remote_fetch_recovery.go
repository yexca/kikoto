package httpapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// Startup and retry recovery of Fetch manifests: a Fetch a stop interrupted
// is requeued, and one stopped while publishing finishes its placements
// before anything else reads its target.

func (s *Server) reconcileRemoteFetchManifests(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT manifest.workflow_run_id, run.status
		FROM remote_fetch_manifest AS manifest
		INNER JOIN workflow_run AS run ON run.id = manifest.workflow_run_id
		WHERE manifest.state <> 'completed'
			OR run.status <> 'succeeded'
			OR EXISTS (SELECT 1 FROM workflow_job AS job WHERE job.id = manifest.workflow_job_id AND job.status <> 'succeeded')
		ORDER BY manifest.id ASC
	`)
	if err != nil {
		return err
	}
	type pendingManifest struct {
		runID     int64
		runStatus string
	}
	pending := []pendingManifest{}
	for rows.Next() {
		var item pendingManifest
		if err := rows.Scan(&item.runID, &item.runStatus); err != nil {
			_ = rows.Close()
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range pending {
		if err := s.reconcileRemoteFetchManifest(ctx, item.runID, item.runStatus); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// On an offline pool every root looks absent. The manifest keeps its
			// state until the pool is back and the run is retried.
			if errors.Is(err, errStoragePoolOffline) || errors.Is(err, errLibraryOffline) {
				slog.Warn("interrupted remote Fetch waits for its storage pool", "run_id", item.runID)
				continue
			}
			// One unrecoverable Fetch must not keep the server from starting.
			slog.Error("recover interrupted remote Fetch", "run_id", item.runID, "error", err)
			if err := recordRemoteFetchRecoveryFailure(ctx, s.db, item.runID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Server) reconcileRemoteFetchManifest(ctx context.Context, runID int64, runStatus string) error {
	manifest, err := s.loadRemoteFetchManifest(ctx, runID)
	if err != nil {
		return err
	}
	job := workflowJobRecord{ID: manifest.WorkflowJobID, RunID: manifest.WorkflowRunID}
	if _, resumed, err := s.resumeRemoteFetchPublication(ctx, job, manifest); resumed || err != nil {
		return err
	}
	if !workflowRunCanResume(runStatus) {
		return nil
	}
	return s.requeueRemoteFetchManifest(ctx, manifest)
}

// The detailed cause stays in the server log; Activity only records that the
// Fetch needs attention, because the cause can include local paths.
func recordRemoteFetchRecoveryFailure(ctx context.Context, db *sqlutil.DB, runID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := workflow.InsertEvent(ctx, tx, runID, workflow.EventSpec{
		Level:   "error",
		Type:    "fetch.recovery_failed",
		Message: "Startup recovery could not finish this Fetch; see the server log for details",
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func workflowRunCanResume(status string) bool {
	return status == "queued" || status == "running"
}

// A publication interrupted part way has placed some files and not others.
// Finish it from filesystem evidence before any retry stages again.
func (s *Server) settleInterruptedRemoteFetchPublication(ctx context.Context, manifest remoteFetchManifestRecord) (remoteFetchManifestRecord, error) {
	if manifest.State != "publishing" {
		return manifest, nil
	}
	// The evidence is read from the target's pool. While it is offline its
	// mount point shows none of the roots, which is not evidence of anything.
	if err := s.ensureLibraryPathOnline(ctx, manifest.TargetRoot); err != nil {
		return manifest, err
	}
	release, err := s.holdLibraryFoldersForFetch(ctx)
	if err != nil {
		return manifest, err
	}
	defer release()
	if err := s.reconcilePublishingRemoteFetch(ctx, manifest); err != nil {
		s.endRemoteFetchFolderHold(ctx)
		return manifest, err
	}
	settled, err := s.loadRemoteFetchManifest(ctx, manifest.WorkflowRunID)
	if err != nil || !remoteFetchManifestPublished(settled.State) {
		// Nothing waits to be registered: the Fetch stages again, and the
		// library folders stay free while it does.
		s.endRemoteFetchFolderHold(ctx)
	}
	return settled, err
}

func (s *Server) reconcilePublishingRemoteFetch(ctx context.Context, manifest remoteFetchManifestRecord) error {
	paths, err := s.remoteFetchPublishPaths(manifest)
	if err != nil {
		return err
	}
	root, scoped, err := s.openRemoteFetchPublishPaths(paths)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	// Opening the paths refused a root, or a folder above one, that is a link
	// or not a directory. Each planned file's staged, target, and backup
	// entries decide how its placement finishes; what else the target holds
	// does not, so a link or special file the user keeps in the target
	// cannot stall recovery.
	err = s.placeStagedRemoteFetchFiles(ctx, manifest, root, scoped)
	if errors.Is(err, errRemoteFetchStagedFileMissing) {
		// The manifest is planned again; the retry stages and publishes anew.
		return nil
	}
	return err
}

func nullablePositiveInt64(value int64) any {
	if value <= 0 {
		return nil
	}
	return value
}

func (s *Server) requeueRemoteFetchManifest(ctx context.Context, manifest remoteFetchManifestRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "UPDATE workflow_run SET status = 'queued', finished_at = NULL, summary_json = json_set(COALESCE(NULLIF(summary_json, ''), '{}'), '$.recovered', true) WHERE id = ?", manifest.WorkflowRunID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_node_run
		SET status = CASE WHEN node_id IN ('select', 'tree', 'plan') THEN 'succeeded' ELSE 'queued' END,
			error_message = '', finished_at = CASE WHEN node_id IN ('select', 'tree', 'plan') THEN finished_at ELSE NULL END
		WHERE workflow_run_id = ?
	`, manifest.WorkflowRunID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_job
		SET status = 'queued', error_message = '', locked_by = '', locked_at = NULL,
			heartbeat_at = NULL, retry_count = retry_count + 1, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, manifest.WorkflowJobID); err != nil {
		return err
	}
	return s.workflowStore.CommitQueuedJob(tx)
}
