package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// Runs of different workflows run at once, while a second run of a running
// workflow, a job that changes library folders beside a scan, and a second
// bulk writer wait in the queue, also for a request that would run its job
// inline.
func TestWorkflowJobsOfDifferentWorkflowsRunAtOnce(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	ctx := context.Background()
	queue := func(code, workerType, resourceKey string) int64 {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		definitionID, err := workflow.EnsureDefinition(ctx, tx, code, "Example "+code, "", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		runID, err := workflow.InsertRun(ctx, tx, definitionID, code, "Example "+code, "queued", "manual", "test", map[string]any{}, map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		nodeID, err := workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{NodeID: "step", NodeType: workerType, DisplayName: "Step", Position: 1, Status: "queued"})
		if err != nil {
			t.Fatal(err)
		}
		jobID, err := workflow.InsertJob(ctx, tx, runID, workflow.JobSpec{NodeRunID: nodeID, WorkerType: workerType, Status: "queued", ResourceKey: resourceKey})
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return jobID
	}
	claim := func(want int64) {
		t.Helper()
		job, ok, err := server.claimNextQueuedWorkflowJob(ctx, "runner")
		if err != nil {
			t.Fatal(err)
		}
		if want == 0 && ok {
			t.Fatalf("claimed job %d, want every queued job held back", job.ID)
		}
		if want != 0 && (!ok || job.ID != want) {
			t.Fatalf("claimed job %d (ok %v), want %d", job.ID, ok, want)
		}
	}

	scan := queue("local_library_scan", "local_library_scan", "local:scan")
	secondScan := queue("local_library_scan", "local_library_scan", "local:scan")
	deletion := queue("local_media_delete", "local_media_delete", mediaCleanupResourceKey)
	queue("metadata_sync", "metadata_sync", "metadata:provider")
	fetch := queue("remote_work_fetch", "remote_work_fetch", "remote:https://source.example.invalid")

	claim(scan)
	claim(fetch)
	claim(0)
	if _, _, err := server.leaseInlineWorkflowJob(ctx, workflowJobRecord{ID: deletion}); !errors.Is(err, errWorkflowJobQueued) {
		t.Fatalf("inline deletion beside a scan = %v, want it queued", err)
	}

	if _, err := db.Exec(`UPDATE workflow_job SET status = 'succeeded' WHERE id = ?`, scan); err != nil {
		t.Fatal(err)
	}
	claim(secondScan)
}
