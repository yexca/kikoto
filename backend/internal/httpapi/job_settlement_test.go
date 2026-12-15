package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/yexca/kikoto/backend/internal/account"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// seedQueuedCacheJobs inserts one queued media cache run per id. Each job
// allows three retries and resumes from a checkpoint.
func seedQueuedCacheJobs(t *testing.T, db *sqlutil.DB, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		for _, statement := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO workflow_run (id, workflow_definition_id, workflow_code, display_name, status, trigger_type) VALUES (?, (SELECT id FROM workflow_definition WHERE code = 'media_cache'), 'media_cache', 'Cache', 'queued', 'manual')`, []any{id}},
			{`INSERT INTO workflow_node_run (id, workflow_run_id, node_id, node_type, display_name, position, status) VALUES (?, ?, 'cache', 'materialize_cache', 'Cache', 1, 'queued')`, []any{id, id}},
			{`INSERT INTO workflow_job (id, workflow_run_id, workflow_node_run_id, worker_type, status, payload_json, checkpoint_json, recoverable, max_retries) VALUES (?, ?, ?, 'remote_media_cache', 'queued', '{"media_location_id":7}', '{"phase":"download"}', 1, 3)`, []any{id, id, id}},
		} {
			if _, err := db.Exec(statement.query, statement.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func loadJobState(t *testing.T, db *sqlutil.DB, jobID int64) (jobStatus, runStatus, lockedBy, errorMessage string, retryCount int) {
	t.Helper()
	if err := db.QueryRow(`
		SELECT job.status, run.status, job.locked_by, job.error_message, job.retry_count
		FROM workflow_job AS job INNER JOIN workflow_run AS run ON run.id = job.workflow_run_id
		WHERE job.id = ?
	`, jobID).Scan(&jobStatus, &runStatus, &lockedBy, &errorMessage, &retryCount); err != nil {
		t.Fatal(err)
	}
	return
}

func TestUnfinishedJobIsSettledAndReleasesTheQueue(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		runErr    error
		wantError string
	}{
		{name: "executor returned an error without recording it", runErr: errors.New("synthetic executor failure"), wantError: "synthetic executor failure"},
		{name: "executor returned success without recording it", runErr: nil, wantError: errWorkflowJobResultMissing.Error()},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := openMigratedTestDB(t)
			server := NewServer(db, config.Config{})
			ctx := context.Background()
			seedQueuedCacheJobs(t, db, 1, 2)
			job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "runner-a")
			if err != nil || !ok || job.ID != 1 {
				t.Fatalf("claim = %+v, %v, %v", job, ok, err)
			}

			_ = server.handleWorkflowJobResult(ctx, ctx, job, test.runErr)

			jobStatus, runStatus, lockedBy, errorMessage, _ := loadJobState(t, db, 1)
			if jobStatus != "failed" || runStatus != "failed" || lockedBy != "" || errorMessage != test.wantError {
				t.Fatalf("job=%s run=%s lock=%q error=%q, want failed/failed with %q", jobStatus, runStatus, lockedBy, errorMessage, test.wantError)
			}
			var events int
			if err := db.QueryRow(`SELECT COUNT(*) FROM workflow_event WHERE workflow_run_id = 1 AND event_type = 'job.result_missing'`).Scan(&events); err != nil {
				t.Fatal(err)
			}
			if events != 1 {
				t.Fatalf("job.result_missing events = %d, want 1", events)
			}
			next, ok, err := server.claimNextQueuedWorkflowJob(ctx, "runner-b")
			if err != nil || !ok || next.ID != 2 {
				t.Fatalf("next claim = %+v, %v, %v; want the queue released to job 2", next, ok, err)
			}
		})
	}
}

func TestWorkflowResultWriteKeepsNodeJobAndRunAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	seedQueuedCacheJobs(t, db, 1)
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "result-lease")
	if err != nil || !ok {
		t.Fatalf("claim: %v, %v", ok, err)
	}
	execFetchTestStatements(t, db, `CREATE TRIGGER fail_result BEFORE UPDATE OF status ON workflow_run
		WHEN NEW.status = 'succeeded' BEGIN SELECT RAISE(ABORT, 'synthetic result write failure'); END`)
	runErr := finishWorkflowRunSimple(ctx, db, job.RunID, job.NodeRunID, job.ID, "succeeded", "", 1, 1, remoteWorkSaveSummary{})
	if runErr == nil {
		t.Fatal("completion unexpectedly succeeded")
	}
	jobStatus, runStatus, lease, _, _ := loadJobState(t, db, 1)
	var nodeStatus string
	if err := db.QueryRow(`SELECT status FROM workflow_node_run WHERE id = 1`).Scan(&nodeStatus); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "running" || runStatus != "running" || nodeStatus != "running" || lease != job.LockedBy {
		t.Fatalf("partial result: job=%s run=%s node=%s lease=%q", jobStatus, runStatus, nodeStatus, lease)
	}
	_ = server.handleWorkflowJobResult(ctx, ctx, job, runErr)
	jobStatus, runStatus, lease, _, _ = loadJobState(t, db, 1)
	if jobStatus != "failed" || runStatus != "failed" || lease != "" {
		t.Fatalf("unsettled result: job=%s run=%s lease=%q", jobStatus, runStatus, lease)
	}
}

func TestRetryableErrorRequeuesJobItsExecutorLeftRunning(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	ctx := context.Background()
	seedQueuedCacheJobs(t, db, 1)
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "runner-a")
	if err != nil || !ok {
		t.Fatalf("claim = %+v, %v, %v", job, ok, err)
	}

	if err := server.handleWorkflowJobResult(ctx, ctx, job, remoteDownloadError{StatusCode: 503, Retryable: true}); err != nil {
		t.Fatal(err)
	}

	jobStatus, runStatus, lockedBy, _, retryCount := loadJobState(t, db, 1)
	if jobStatus != "queued" || runStatus != "queued" || lockedBy != "" || retryCount != 1 {
		t.Fatalf("job=%s run=%s lock=%q retries=%d, want a queued automatic retry", jobStatus, runStatus, lockedBy, retryCount)
	}
}

func TestSettlementLeavesJobHeldByAnotherLease(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	ctx := context.Background()
	seedQueuedCacheJobs(t, db, 1)
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "runner-a")
	if err != nil || !ok {
		t.Fatalf("claim = %+v, %v, %v", job, ok, err)
	}
	if _, err := db.Exec(`UPDATE workflow_job SET locked_by = 'runner-b' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	_ = server.handleWorkflowJobResult(ctx, ctx, job, errors.New("synthetic executor failure"))

	jobStatus, runStatus, lockedBy, _, _ := loadJobState(t, db, 1)
	if jobStatus != "running" || runStatus != "running" || lockedBy != "runner-b" {
		t.Fatalf("job=%s run=%s lock=%q, want the other lease untouched", jobStatus, runStatus, lockedBy)
	}
}

func TestManualRecoveryLeavesExecutingAndQueuedJobsAlone(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	ctx := context.Background()
	seedQueuedCacheJobs(t, db, 1, 2)
	// Job 2 cannot resume from a checkpoint, like a queued database optimization.
	if _, err := db.Exec(`UPDATE workflow_job SET recoverable = 0 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	lease := server.workflowLeases.reserve()
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, lease)
	if err != nil || !ok || job.ID != 1 {
		t.Fatalf("claim = %+v, %v, %v", job, ok, err)
	}
	server.workflowLeases.activate(lease, job.RunID, job.ID, func() {})
	// A delayed heartbeat does not make an executing job stale.
	if _, err := db.Exec(`UPDATE workflow_job SET heartbeat_at = '2000-01-01 00:00:00' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/workflow-runs/recover-stale", nil)
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, currentUser{ID: 1, Role: "admin", Permissions: account.PermissionsForRole("admin")}))
	response := httptest.NewRecorder()
	server.recoverStaleWorkflowRuns(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var result workflowRunActionResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Recovered != 0 || result.Active != 1 {
		t.Fatalf("result = %+v, want nothing recovered and one active job", result)
	}
	jobStatus, runStatus, lockedBy, _, _ := loadJobState(t, db, 1)
	if jobStatus != "running" || runStatus != "running" || lockedBy != lease {
		t.Fatalf("executing job=%s run=%s lock=%q, want its lease untouched", jobStatus, runStatus, lockedBy)
	}
	jobStatus, runStatus, _, _, _ = loadJobState(t, db, 2)
	if jobStatus != "queued" || runStatus != "queued" {
		t.Fatalf("queued job=%s run=%s, want it still waiting", jobStatus, runStatus)
	}
	if next, ok, err := server.claimNextQueuedWorkflowJob(ctx, "second-claim"); err != nil || ok {
		t.Fatalf("second claim = %+v, %v, %v; want the workflow held by the executing job", next, ok, err)
	}
}

func TestOrphanSweepSettlesOnlyReleasedLeases(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	ctx := context.Background()
	seedQueuedCacheJobs(t, db, 1)
	lease := server.workflowLeases.reserve()
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, lease)
	if err != nil || !ok {
		t.Fatalf("claim = %+v, %v, %v", job, ok, err)
	}

	// A lease reserved for a claim that has not been activated yet is live.
	server.settleOrphanedWorkflowJobs(ctx)
	if jobStatus, _, lockedBy, _, _ := loadJobState(t, db, 1); jobStatus != "running" || lockedBy != lease {
		t.Fatalf("job=%s lock=%q, want the reserved lease untouched", jobStatus, lockedBy)
	}

	// The executor released its lease without settling the job.
	server.workflowLeases.release(lease)
	server.settleOrphanedWorkflowJobs(ctx)

	var jobStatus, runStatus string
	var resumeCount int
	if err := db.QueryRow(`SELECT job.status, run.status, job.resume_count FROM workflow_job AS job INNER JOIN workflow_run AS run ON run.id = job.workflow_run_id WHERE job.id = 1`).Scan(&jobStatus, &runStatus, &resumeCount); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "queued" || runStatus != "queued" || resumeCount != 1 {
		t.Fatalf("job=%s run=%s resumes=%d, want the orphan requeued from its checkpoint", jobStatus, runStatus, resumeCount)
	}
}

// A run cancelled while its job was still working keeps its cancellation when
// the job writes its result afterwards.
func TestLateJobResultKeepsCancelledRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	seedQueuedCacheJobs(t, db, 1)
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "late-result-lease")
	if err != nil || !ok {
		t.Fatalf("claim: %v, %v", ok, err)
	}
	cancel := requestWorkflowRunAction(t, server.cancelWorkflowRun, job.RunID, account.User{ID: 1, Role: "super_admin", Permissions: account.PermissionsForRole("super_admin")})
	if cancel.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", cancel.Code, cancel.Body.String())
	}
	if err := server.finishMediaCacheCleanup(ctx, job.RunID, job.NodeRunID, job.ID, "succeeded", 7, "Cache/RJ00000000/track.mp3", true, ""); err != nil {
		t.Fatal(err)
	}
	jobStatus, runStatus, _, _, _ := loadJobState(t, db, job.ID)
	var nodeStatus string
	if err := db.QueryRow(`SELECT status FROM workflow_node_run WHERE id = ?`, job.NodeRunID).Scan(&nodeStatus); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "cancelled" || runStatus != "cancelled" || nodeStatus != "cancelled" {
		t.Fatalf("late result overwrote the cancellation: job=%s run=%s node=%s", jobStatus, runStatus, nodeStatus)
	}
}

// A single-file job writes its node, job, and run result together, so a
// failed run write leaves the job running under its lease for settlement.
func TestSingleFileJobResultIsAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	seedQueuedCacheJobs(t, db, 1)
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "single-file-lease")
	if err != nil || !ok {
		t.Fatalf("claim: %v, %v", ok, err)
	}
	execFetchTestStatements(t, db, `CREATE TRIGGER fail_single_file_result BEFORE UPDATE OF status ON workflow_run
		WHEN NEW.status = 'succeeded' BEGIN SELECT RAISE(ABORT, 'synthetic result write failure'); END`)
	if err := server.finishMediaCacheCleanup(ctx, job.RunID, job.NodeRunID, job.ID, "succeeded", 7, "Cache/RJ00000000/track.mp3", true, ""); err == nil {
		t.Fatal("result write unexpectedly succeeded")
	}
	jobStatus, runStatus, lease, _, _ := loadJobState(t, db, job.ID)
	var nodeStatus string
	if err := db.QueryRow(`SELECT status FROM workflow_node_run WHERE id = ?`, job.NodeRunID).Scan(&nodeStatus); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "running" || runStatus != "running" || nodeStatus != "running" || lease != job.LockedBy {
		t.Fatalf("partial result: job=%s run=%s node=%s lease=%q", jobStatus, runStatus, nodeStatus, lease)
	}
}

// A local scan cancelled before it records its result stays cancelled, and its
// trigger keeps what the cancellation left.
func TestLateLocalScanResultKeepsCancelledRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	scan, err := server.enqueueLocalScan(ctx, "manual", "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workflow_trigger (id, workflow_definition_id, trigger_type, display_name, last_error_message)
		VALUES (5, (SELECT id FROM workflow_definition WHERE code = 'local_library_scan'), 'schedule', 'Example interval', 'earlier error')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE workflow_run SET trigger_id = 5 WHERE id = ?`, scan.RunID); err != nil {
		t.Fatal(err)
	}
	job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "late-scan-result")
	if err != nil || !ok {
		t.Fatalf("claim: %v, %v", ok, err)
	}
	cancel := requestWorkflowRunAction(t, server.cancelWorkflowRun, job.RunID, account.User{ID: 1, Role: "super_admin", Permissions: account.PermissionsForRole("super_admin")})
	if cancel.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", cancel.Code, cancel.Body.String())
	}
	if err := server.finishQueuedLocalScanJob(ctx, job, job.NodeRunID, localScanResult{Status: "succeeded"}, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	jobStatus, runStatus, _, _, _ := loadJobState(t, db, job.ID)
	var triggerError string
	if err := db.QueryRow(`SELECT last_error_message FROM workflow_trigger WHERE id = 5`).Scan(&triggerError); err != nil {
		t.Fatal(err)
	}
	if jobStatus != "cancelled" || runStatus != "cancelled" || triggerError != "earlier error" {
		t.Fatalf("late scan result overwrote the cancellation: job=%s run=%s trigger=%q", jobStatus, runStatus, triggerError)
	}
}
