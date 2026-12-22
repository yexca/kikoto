package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/metasync"
	"github.com/yexca/kikoto/backend/internal/ranking"
	"github.com/yexca/kikoto/backend/internal/record"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// lateResult is one way an executor records a result, run after its run was
// cancelled and before the cancellation reached the executor's context.
type lateResult struct {
	name       string
	workerType string
	// nodes are the run's nodes; the job belongs to the first.
	nodes  []string
	seed   []string
	finish func(ctx context.Context, server *Server, job workflowJobRecord, nodes map[string]int64) error
	// refuses names a result that reports the cancelled job as an error.
	refuses bool
	// continues names a write the job goes on after, so it settles nothing. An
	// executor whose package tests its interrupted result sets it too.
	continues bool
	check     func(t *testing.T, db *sqlutil.DB)
}

func lateResults() []lateResult {
	const code = "RJ00000000"
	finishCancelled := func() error { return nil }
	return []lateResult{
		{
			name: "translation replaced by a newer workflow", workerType: "llm_translation", nodes: []string{"translate"}, refuses: true,
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.stopLLMTranslationJob(ctx, job)
			},
		},
		{
			name: "translation", workerType: aiTranslationWorkerType, nodes: []string{"translate"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishAITranslationJob(ctx, job)
			},
		},
		{
			name: "transcription", workerType: asrWorkerType, nodes: []string{"transcribe"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishASRTranscriptionJob(ctx, job, "example")
			},
		},
		{
			name: "track", workerType: "remote_source_track", nodes: []string{"discover", "filter", "match", "metadata", "sync"},
			seed: []string{`INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_remote', 'Example Remote', 'kikoeru_compatible')`},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				_, _, err := s.finishRemoteWorkTrackJob(ctx, job, remoteWorkTrackJobPayload{SourceID: 1, WorkCode: code}, preparedRemoteWorkTrack{
					RequestedCode: code, WorkCode: code, Source: remoteSourceForUse{ID: 1, Code: "example_remote"},
					RemoteWork: kikoeru.Work{ID: 1, SourceID: code, Title: "Example Work"}, RawWork: json.RawMessage(`{}`),
				})
				return err
			},
			check: func(t *testing.T, db *sqlutil.DB) {
				var works int
				if err := db.QueryRow("SELECT COUNT(*) FROM work").Scan(&works); err != nil || works != 0 {
					t.Fatalf("a cancelled Track added %d works: %v", works, err)
				}
			},
		},
		{
			name: "bulk action", workerType: "remote_bulk_action", nodes: []string{"dispatch"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishRemoteBulkWorkflowJob(ctx, job, "partial", remoteBulkWorkflowResult{Failures: []string{"example failure"}})
			},
		},
		{
			// A published Fetch succeeds although its run was cancelled; see
			// TestRunningFetchSucceedsAfterALateCancel.
			name: "failed fetch", workerType: "remote_work_fetch", nodes: []string{"cache"}, refuses: true,
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.failRemoteWorkFetchPhase(ctx, job, job.NodeRunID, 0, 1, remoteWorkSaveSummary{}, errWorkflowJobPanicked)
			},
		},
		{
			name: "fetch paused for a source policy review", workerType: "remote_work_fetch", nodes: []string{"cache"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.pauseRemoteFetchForOriginReview(ctx, job, job.NodeRunID, 0, remoteSourceForUse{ID: 1}, "https://media.example.invalid:443", 0, 1, remoteWorkSaveSummary{})
			},
			check: func(t *testing.T, db *sqlutil.DB) {
				var candidates int
				if err := db.QueryRow("SELECT COUNT(*) FROM workflow_candidate").Scan(&candidates); err != nil || candidates != 0 {
					t.Fatalf("a cancelled Fetch asks for %d reviews: %v", candidates, err)
				}
			},
		},
		{
			name: "media cache", workerType: "remote_media_cache", nodes: []string{"cache"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishMediaCacheRun(ctx, job, "succeeded", "example/track.mp3", "", 7)
			},
		},
		{
			name: "local scan", workerType: "local_library_scan", nodes: []string{"discover", "match", "sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				if err := os.MkdirAll(filepath.Join(s.cfg.DataRoot, code), 0o750); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(s.cfg.DataRoot, code, "track.mp3"), []byte("example"), 0o600); err != nil {
					return err
				}
				return s.executeLocalScanJob(ctx, job)
			},
			check: func(t *testing.T, db *sqlutil.DB) {
				var works int
				if err := db.QueryRow("SELECT COUNT(*) FROM work WHERE primary_code = ?", code).Scan(&works); err != nil || works != 1 {
					t.Fatalf("the scan recorded %d found works, want 1: %v", works, err)
				}
			},
		},
		{
			name: "record scan", workerType: recordScanWorkerType, nodes: []string{"scan"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishRecordScanJob(ctx, job, recordScanPayload{}, record.ScanResult{Assets: 1})
			},
		},
		{
			name: "record media details", workerType: recordProbeWorkerType, nodes: []string{recordProbeSelectNodeID, recordProbeProbeNodeID},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishRecordProbeJob(ctx, job, nodes[recordProbeProbeNodeID], recordProbeCheckpoint{Probed: 1}, record.ProbeResult{})
			},
		},
		{
			name: "local file index", workerType: localMediaIndexWorkerType, nodes: []string{localMediaIndexSelectNodeID, localMediaIndexIndexNodeID},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishLocalMediaIndexJob(ctx, job, nodes[localMediaIndexIndexNodeID], "succeeded", 1, map[string]any{}, nil)
			},
		},
		{
			name: "source presence check", workerType: sourcePresenceCheckWorkerType,
			nodes: []string{sourcePresenceCheckSelectNodeID, sourcePresenceCheckHealthNodeID, sourcePresenceCheckCheckNodeID},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishSourcePresenceCheckJob(ctx, job, nodes, sourcePresenceCheckCheckNodeID, "succeeded", sourcePresenceCheckCheckpoint{}, map[string]any{}, "")
			},
		},
		{
			name: "metadata sync", workerType: "metadata_sync", nodes: []string{"select", "sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishQueuedDLsiteMetadataSyncJob(ctx, job, nodes, metasync.DLsiteSyncResult{
					Status: "partial", Failures: []string{"example failure"},
					ReviewCandidates: []metasync.DLsiteReviewCandidate{{Code: code, Reason: "dlsite_not_found"}},
				})
			},
			check: func(t *testing.T, db *sqlutil.DB) {
				var candidates int
				if err := db.QueryRow("SELECT COUNT(*) FROM workflow_candidate").Scan(&candidates); err != nil || candidates != 0 {
					t.Fatalf("a cancelled sync asks for %d reviews: %v", candidates, err)
				}
			},
		},
		{
			name: "family metadata sync", workerType: "metadata_family_sync", nodes: []string{"sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishWorkMetadataSyncJob(ctx, job, "succeeded", "info", map[string]any{}, 1)
			},
		},
		{
			name: "family metadata sync without a product", workerType: "metadata_family_sync", nodes: []string{"sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishUnavailableWorkMetadataSyncJob(ctx, job, workMetadataSyncPayload{PrimaryCode: code}, metasync.DLsiteFamilySyncResult{}, "example message", remoteMetadataFallbackResult{})
			},
		},
		{
			name: "tag name learning", workerType: genreNameWorkerType, nodes: []string{genreNamePlanNodeID, genreNameLearnNodeID},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishGenreNameLearningJob(ctx, job, nodes[genreNameLearnNodeID], "succeeded", 1, metasync.GenreNameLearningResult{})
			},
		},
		{
			name: "cache limit cleanup", workerType: "media_cache_limit_cleanup", nodes: []string{"cleanup"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishCacheLimitCleanup(ctx, job, "succeeded", remoteCacheLimitResult{}, "")
			},
		},
		{
			name: "cache cleanup", workerType: "media_cache_cleanup", nodes: []string{"cleanup"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishMediaCacheCleanup(ctx, job, "succeeded", 7, "example/track.mp3", true, "")
			},
		},
		{
			name: "local file delete", workerType: "local_media_delete", nodes: []string{"delete"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishLocalMediaDelete(ctx, job, "succeeded", 7, code+"/track.mp3", true, "")
			},
		},
		{
			name: "reviewed location cleanup", workerType: "local_location_cleanup", nodes: []string{"cleanup", "review"},
			seed: []string{`INSERT INTO workflow_candidate (id, workflow_run_id, candidate_type, external_key, status, payload_json)
				VALUES (1, 1, 'local_fetch_merge_cleanup', 'example', 'pending', '{}')`},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishLocalCandidateCleanup(ctx, job, 1, nodes["review"], localCandidateCleanupResult{Status: "succeeded", Marked: 1})
			},
			// The locations were cleaned, so the review is answered either way.
			check: func(t *testing.T, db *sqlutil.DB) {
				var status string
				if err := db.QueryRow("SELECT status FROM workflow_candidate WHERE id = 1").Scan(&status); err != nil || status != "resolved" {
					t.Fatalf("review of cleaned locations = %q, %v", status, err)
				}
			},
		},
		{
			name: "location cleanup", workerType: "media_location_cleanup", nodes: []string{"cleanup"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishMediaCleanupExecution(ctx, job, mediaCleanupJobPayload{Mode: mediaCleanupFilesOnly}, mediaCleanupCheckpoint{}, nil, finishCancelled)
			},
		},
		{
			name: "work cleanup", workerType: "media_location_cleanup", nodes: []string{"cleanup"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishLocalWorkCleanup(ctx, job, mediaCleanupJobPayload{Mode: mediaCleanupFilesOnly}, mediaCleanupCheckpoint{}, finishCancelled)
			},
		},
		{
			name: "work folder edit", workerType: workFolderEditWorkerType, nodes: []string{"stage"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return (&workFolderEditExecution{server: s, job: job, nodes: nodes, total: 1}).finish(ctx)
			},
		},
		{
			name: "cache orphan cleanup", workerType: "cache_orphan_cleanup", nodes: []string{"cleanup"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishCacheOrphanCleanup(ctx, job, cacheOrphanCleanupCheckpoint{}, 1, finishCancelled)
			},
		},
		{
			name: "unlinked work source check", workerType: "unlinked_work_source_check", nodes: []string{"check"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishUnlinkedWorkSourceCheckJob(ctx, job, map[string]any{"checked": 1})
			},
		},
		{
			name: "custom workflow", workerType: "custom_workflow", nodes: []string{"select"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishWorkflowGraphJob(ctx, job, workflowGraphCheckpoint{}, 1)
			},
		},
		{
			name: "availability watch", workerType: "availability_watch", nodes: []string{"metadata", "check", "ready"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishAvailabilityWatchJob(ctx, job, nodes, availabilityWatchExecution{result: availabilityWatchRunResult{Status: "succeeded"}})
			},
		},
		{
			name: "subscription refresh", workerType: creatorSubscriptionWorkerType, nodes: []string{"catalogs", "metadata", "feed", "watch"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.finishCreatorSubscriptionJob(ctx, job, nodes, &creatorSubscriptionExecution{result: creatorSubscriptionRunResult{Status: "succeeded"}})
			},
		},
		{
			name: "ranking pull", workerType: ranking.WorkerType, nodes: []string{"pull", "record"}, refuses: true, continues: true,
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.executeRankingPullJob(ctx, job)
			},
		},
		{
			name: "shown works metadata sync", workerType: shownWorksMetadataSyncWorkflowCode, nodes: []string{"sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishShownWorksJob(ctx, job, "succeeded", nil, 1, 1, map[string]any{}, "", "shown_works.metadata_synced", "example message")
			},
		},
		{
			name: "shown works source check", workerType: shownWorksSourceCheckWorkflowCode, nodes: []string{"check"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishShownWorksJob(ctx, job, "succeeded", nil, 1, 1, map[string]any{}, "", "shown_works.sources_checked", "example message")
			},
		},
		{
			name: "database optimization", workerType: databaseOptimizeWorkerType, nodes: []string{"optimize"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishDatabaseOptimizeJob(ctx, job, databaseOptimizePayload{}, databaseOptimizeResult{})
			},
		},
		{
			name: "database backup", workerType: databaseBackupWorkerType, nodes: []string{"backup"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.finishDatabaseBackupJob(ctx, job, databaseBackupPayload{}, map[string]any{})
			},
		},
		{
			name: "custom workflow failure", workerType: "custom_workflow", nodes: []string{"select", "sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.failWorkflowGraphJob(ctx, job, job.NodeRunID, "example failure")
			},
		},
		{
			name: "node start", workerType: "metadata_sync", nodes: []string{"select", "sync"}, continues: true,
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, nodes map[string]int64) error {
				return s.startJobNode(ctx, job, nodes["sync"])
			},
		},
		{
			name: "custom workflow node start", workerType: "custom_workflow", nodes: []string{"select"}, refuses: true, continues: true,
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.startWorkflowGraphNode(ctx, job, job.NodeRunID, workflowGraphNode{}, nil)
			},
		},
		{
			name: "custom workflow node result", workerType: "custom_workflow", nodes: []string{"select"}, refuses: true, continues: true,
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.completeWorkflowGraphNode(ctx, job, job.NodeRunID, workflowGraphNode{}, "succeeded", nil, nil)
			},
		},
		{
			name: "failure", workerType: "metadata_sync", nodes: []string{"select", "sync"},
			finish: func(ctx context.Context, s *Server, job workflowJobRecord, _ map[string]int64) error {
				return s.failClaimedWorkflowJob(ctx, job, "example failure")
			},
		},
	}
}

// Every executor's result loses to a cancellation that committed first: the
// job, its run, every node, and the run's trigger stay as the cancellation
// left them.
func TestEveryLateJobResultKeepsTheCancellation(t *testing.T) {
	t.Parallel()
	covered := map[string]bool{}
	for _, test := range lateResults() {
		covered[test.workerType] = true
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server, job, nodes := seedLateResult(t, test)
			cancelWorkflowRunForTest(t, server, job.RunID)
			before := loadLateResultState(t, server.db, job.RunID)
			if before.runStatus != "cancelled" || before.jobStatus != "cancelled" || strings.Count(before.nodeStatuses, "cancelled") != len(nodes) {
				t.Fatalf("cancelled state = %+v", before)
			}

			err := test.finish(context.Background(), server, job, nodes)
			if (err != nil) != test.refuses {
				t.Fatalf("late result = %v, want an error: %t", err, test.refuses)
			}
			if after := loadLateResultState(t, server.db, job.RunID); after != before {
				t.Fatalf("late result overwrote the cancellation:\n got %+v\nwant %+v", after, before)
			}
			if test.check != nil {
				test.check(t, server.db)
			}
		})
	}
	server := NewServer(openMigratedTestDB(t), config.Config{})
	for workerType := range server.workflowJobTypes() {
		if !covered[workerType] {
			t.Errorf("no late result of worker type %q is tested; add it to lateResults", workerType)
		}
	}
}

// Every executor's result is written whole or not at all: when the run cannot
// be written, the job keeps running under its lease for the runner to settle.
func TestEveryInterruptedJobResultKeepsTheLease(t *testing.T) {
	t.Parallel()
	for _, test := range lateResults() {
		if test.continues {
			continue
		}
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server, job, nodes := seedLateResult(t, test)
			if _, err := server.db.Exec(`CREATE TRIGGER fail_result BEFORE UPDATE OF status ON workflow_run
				BEGIN SELECT RAISE(ABORT, 'synthetic result write failure'); END`); err != nil {
				t.Fatal(err)
			}
			before := loadLateResultState(t, server.db, job.RunID)
			if before.jobStatus != "running" || before.lockedBy != job.LockedBy {
				t.Fatalf("claimed state = %+v", before)
			}
			if err := test.finish(context.Background(), server, job, nodes); err == nil {
				t.Fatal("the interrupted result reported no error")
			}
			if after := loadLateResultState(t, server.db, job.RunID); after != before {
				t.Fatalf("interrupted result was written in part:\n got %+v\nwant %+v", after, before)
			}
		})
	}
}

// seedLateResult returns a server with the claimed job whose result test
// records.
func seedLateResult(t *testing.T, test lateResult) (*Server, workflowJobRecord, map[string]int64) {
	t.Helper()
	server := NewServer(openMigratedTestDB(t), config.Config{DataRoot: t.TempDir(), CacheRoot: t.TempDir(), LocalScanDepth: 2})
	job, nodes := claimTriggeredTestJob(t, server, test.workerType, test.nodes)
	for _, statement := range test.seed {
		if _, err := server.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return server, job, nodes
}

// claimTriggeredTestJob queues and claims a job whose run a trigger started.
func claimTriggeredTestJob(t *testing.T, server *Server, workerType string, nodeIDs []string) (workflowJobRecord, map[string]int64) {
	t.Helper()
	ctx := context.Background()
	tx, err := server.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	definitionID, err := workflow.EnsureDefinition(ctx, tx, workerType, "Example workflow", "", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := workflow.InsertRun(ctx, tx, definitionID, workerType, "Example run", "queued", "schedule", "example", nil, map[string]any{"example": true})
	if err != nil {
		t.Fatal(err)
	}
	triggerID, err := sqlutil.InsertID(ctx, tx, `INSERT INTO workflow_trigger (workflow_definition_id, trigger_type, display_name, last_error_message)
		VALUES (?, 'schedule', 'Example interval', 'earlier error')`, definitionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := workflow.SetRunTrigger(ctx, tx, runID, triggerID); err != nil {
		t.Fatal(err)
	}
	nodes := map[string]int64{}
	for index, nodeID := range nodeIDs {
		if nodes[nodeID], err = workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{
			NodeID: nodeID, NodeType: "example", DisplayName: "Example node", Position: index + 1, Status: "queued",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workflow.InsertJob(ctx, tx, runID, workflow.JobSpec{NodeRunID: nodes[nodeIDs[0]], WorkerType: workerType, Status: "queued", ProgressTotal: 1}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "late-result-lease")
	if err != nil || !ok || job.RunID != runID {
		t.Fatalf("claim = %+v, %t, %v", job, ok, err)
	}
	return job, nodes
}

// claimTestJob claims a queued job as an executor does before it runs it.
func claimTestJob(t *testing.T, server *Server, jobID int64) workflowJobRecord {
	t.Helper()
	server.workflowClaimMu.Lock()
	defer server.workflowClaimMu.Unlock()
	job, ok, err := server.claimWorkflowJobLocked(context.Background(), "example-lease", jobID)
	if err != nil || !ok {
		t.Fatalf("claim job %d = %t, %v", jobID, ok, err)
	}
	return job
}

func cancelWorkflowRunForTest(t *testing.T, server *Server, runID int64) {
	t.Helper()
	ctx := context.Background()
	tx, err := server.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	run, err := server.loadWorkflowRunTx(ctx, tx, runID)
	if err != nil {
		t.Fatal(err)
	}
	types, err := server.runJobTypes(ctx, tx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := cancelWorkflowRunTx(ctx, tx, run, runID, types); err != nil || !changed {
		t.Fatalf("cancel = %t, %v", changed, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

type lateResultState struct {
	runStatus, runSummary, nodeStatuses, jobStatus, lockedBy, triggerError, triggerSuccess string
}

func loadLateResultState(t *testing.T, db *sqlutil.DB, runID int64) lateResultState {
	t.Helper()
	var state lateResultState
	if err := db.QueryRow(`
		SELECT run.status, run.summary_json, job.status, job.locked_by, trigger.last_error_message, COALESCE(trigger.last_success_at, ''),
			(SELECT GROUP_CONCAT(node_id || ' ' || status) FROM workflow_node_run AS node WHERE node.workflow_run_id = run.id)
		FROM workflow_run AS run
		INNER JOIN workflow_job AS job ON job.workflow_run_id = run.id
		INNER JOIN workflow_trigger AS trigger ON trigger.id = run.trigger_id
		WHERE run.id = ?
	`, runID).Scan(&state.runStatus, &state.runSummary, &state.jobStatus, &state.lockedBy, &state.triggerError, &state.triggerSuccess, &state.nodeStatuses); err != nil {
		t.Fatal(err)
	}
	return state
}
