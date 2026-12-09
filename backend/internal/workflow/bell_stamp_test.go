package workflow

import (
	"context"
	"testing"
)

// A running job's heartbeats and progress leave the bell's stamp as it was;
// a run finishing and its notification being dismissed each move it.
func TestBellStampIgnoresJobProgressAndFollowsTheBell(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	store := NewStore(db)
	userResult, err := db.Exec(`INSERT INTO user_account (username, display_name, role) VALUES ('stamp-user', 'Stamp User', 'user')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	definitionID, err := EnsureDefinition(ctx, tx, "example_fetch", "Example", "", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := InsertRun(ctx, tx, definitionID, "example_fetch", "Example", "running", "manual", "synthetic", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	nodeID, err := InsertNodeRun(ctx, tx, runID, NodeRunSpec{NodeID: "run", NodeType: "example_type", DisplayName: "Run", Position: 1, Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	jobID, err := InsertJob(ctx, tx, runID, JobSpec{NodeRunID: nodeID, WorkerType: "example_worker", Status: "running", ProgressTotal: 10})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	stamp := func() string {
		t.Helper()
		value, err := store.BellStamp(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}

	before := stamp()
	exec(`UPDATE workflow_job SET heartbeat_at = CURRENT_TIMESTAMP, progress_current = 7, checkpoint_json = '{"phase":"cache"}' WHERE id = ?`, jobID)
	exec(`UPDATE workflow_node_run SET output_json = '{"bytes_current":700}' WHERE id = ?`, nodeID)
	exec(`INSERT INTO workflow_event (workflow_run_id, level, event_type, message, detail_json) VALUES (?, 'info', 'synthetic.progress', 'progress', '{}')`, runID)
	if after := stamp(); after != before {
		t.Fatalf("job progress moved the stamp from %q to %q", before, after)
	}

	exec(`UPDATE workflow_run SET status = 'succeeded', finished_at = CURRENT_TIMESTAMP WHERE id = ?`, runID)
	finished := stamp()
	if finished == before {
		t.Fatal("a finished run left the stamp unchanged")
	}
	exec(`INSERT INTO workflow_notification (user_id, workflow_run_id, notification_type, status, work_code, message) VALUES (?, ?, 'example', 'succeeded', 'RJ00000001', 'done')`, userID, runID)
	notified := stamp()
	if notified == finished {
		t.Fatal("a new notification left the stamp unchanged")
	}
	exec(`UPDATE workflow_notification SET dismissed_at = CURRENT_TIMESTAMP WHERE workflow_run_id = ?`, runID)
	if stamp() == notified {
		t.Fatal("a dismissed notification left the stamp unchanged")
	}
}
