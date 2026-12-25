package workflow

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// insertRunningJobTx adds a run with two nodes and a job running under
// "example-lease". Trigger 5 queued the run and trigger 6 joined it.
func insertRunningJobTx(ctx context.Context, t *testing.T, tx *sql.Tx) (JobLease, int64) {
	t.Helper()
	must := func(id int64, err error) int64 {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	definitionID := must(EnsureDefinition(ctx, tx, "example_workflow", "Example workflow", "", map[string]any{}))
	runID := must(InsertRun(ctx, tx, definitionID, "example_workflow", "Example run", "running", "schedule", "example",
		map[string]any{"joined_trigger_ids": []int64{6}}, map[string]any{"works": 2}))
	selectID := must(InsertNodeRun(ctx, tx, runID, NodeRunSpec{NodeID: "select", NodeType: "example_type", Position: 1, Status: "running", Input: map[string]any{"works": 2}}))
	syncID := must(InsertNodeRun(ctx, tx, runID, NodeRunSpec{NodeID: "sync", NodeType: "example_type", Position: 2, Status: "queued"}))
	jobID := must(InsertJob(ctx, tx, runID, JobSpec{NodeRunID: selectID, WorkerType: "example_worker", Status: "running",
		Checkpoint: map[string]any{"phase": "sync"}, ProgressCurrent: 1, ProgressTotal: 2}))
	for _, statement := range []string{
		`UPDATE workflow_job SET locked_by = 'example-lease', locked_at = CURRENT_TIMESTAMP`,
		`INSERT INTO workflow_trigger (id, workflow_definition_id, trigger_type, display_name, last_error_message)
			SELECT 5, id, 'schedule', 'Example interval', 'earlier error' FROM workflow_definition WHERE code = 'example_workflow'
			UNION ALL SELECT 6, id, 'schedule', 'Example joined', 'earlier error' FROM workflow_definition WHERE code = 'example_workflow'`,
		`UPDATE workflow_run SET trigger_id = 5`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return JobLease{JobID: jobID, RunID: runID, NodeRunID: selectID, LockedBy: "example-lease"}, syncID
}

// finishState joins what a finish may write, one line per part.
func finishState(ctx context.Context, t *testing.T, tx *sql.Tx) (state [5]string) {
	t.Helper()
	for index, query := range []string{
		`SELECT status || ' ' || error_message || ' ' || progress_current || '/' || progress_total || ' ' || checkpoint_json || ' ' || locked_by FROM workflow_job`,
		`SELECT status || ' ' || error_message || ' ' || input_json || ' ' || output_json || ' ' || (finished_at IS NOT NULL) FROM workflow_node_run WHERE node_id = 'select'`,
		`SELECT status || ' ' || error_message || ' ' || input_json || ' ' || output_json || ' ' || (finished_at IS NOT NULL) FROM workflow_node_run WHERE node_id = 'sync'`,
		`SELECT status || ' ' || summary_json || ' ' || (finished_at IS NOT NULL) FROM workflow_run`,
		`SELECT GROUP_CONCAT(last_error_message || ' ' || (last_success_at IS NOT NULL), ', ') FROM workflow_trigger WHERE id IN (5, 6)`,
	} {
		if err := tx.QueryRowContext(ctx, query).Scan(&state[index]); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func inFinishTx(t *testing.T, db *sqlutil.DB, run func(ctx context.Context, tx *sql.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	run(ctx, tx)
}

func TestFinishJobRecordsTheResultEverywhere(t *testing.T) {
	t.Parallel()
	db := openWorkflowTestDB(t)
	for _, test := range []struct {
		name   string
		result func(selectID, syncID int64) JobResult
		want   [5]string
	}{
		{
			name: "a success that keeps the recorded progress",
			result: func(selectID, syncID int64) JobResult {
				return JobResult{Status: "succeeded", Nodes: []NodeResult{{NodeRunID: selectID}, {NodeRunID: syncID, Status: "skipped"}}}
			},
			want: [5]string{
				`succeeded  1/2 {"phase":"sync"} `, `succeeded  {"works":2} {} 1`, `skipped  {} {} 1`, `succeeded {"works":2} 1`, ` 1,  1`,
			},
		},
		{
			name: "a partial run whose job did its work",
			result: func(selectID, syncID int64) JobResult {
				return JobResult{
					Status: "partial", JobStatus: "succeeded", TriggerError: "one work failed",
					Nodes: []NodeResult{
						{NodeRunID: selectID, Status: "succeeded", Output: map[string]any{"works": 3}},
						{NodeRunID: syncID, Input: map[string]any{"works": 3}, Output: map[string]any{"failed": 1}, ErrorMessage: "example failure"},
					},
					Progress: &JobProgress{Current: 0, Total: 3}, Checkpoint: map[string]any{"phase": "completed"}, Summary: map[string]any{"failed": 1},
				}
			},
			want: [5]string{
				`succeeded  0/3 {"phase":"completed"} `, `succeeded  {"works":2} {"works":3} 1`, `partial example failure {"works":3} {"failed":1} 1`,
				`partial {"failed":1} 1`, `one work failed 0, one work failed 0`,
			},
		},
		{
			name: "a failure shown on its triggers",
			result: func(selectID, _ int64) JobResult {
				return JobResult{Status: "failed", ErrorMessage: "example failure", Nodes: []NodeResult{{NodeRunID: selectID, ErrorMessage: "example failure"}}}
			},
			want: [5]string{
				`failed example failure 1/2 {"phase":"sync"} `, `failed example failure {"works":2} {} 1`, `queued  {} {} 0`, `failed {"works":2} 1`,
				`example failure 0, example failure 0`,
			},
		},
		{
			name: "a failure that skips the rest and adds to what its node recorded",
			result: func(selectID, _ int64) JobResult {
				return JobResult{
					Status: "failed", ErrorMessage: "example failure",
					Nodes:           []NodeResult{{NodeRunID: selectID, OutputPatch: map[string]any{"error": "example failure"}, ErrorMessage: "example failure"}},
					UnfinishedNodes: NodeOutcome{Status: "skipped", ErrorMessage: "not run"},
				}
			},
			want: [5]string{
				`failed example failure 1/2 {"phase":"sync"} `, `failed example failure {"works":2} {"error":"example failure"} 1`, `skipped not run {} {} 1`,
				`failed {"works":2} 1`, `example failure 0, example failure 0`,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			inFinishTx(t, db, func(ctx context.Context, tx *sql.Tx) {
				lease, syncID := insertRunningJobTx(ctx, t, tx)
				settled, err := FinishJobTx(ctx, tx, lease, test.result(lease.NodeRunID, syncID))
				if err != nil || !settled {
					t.Fatalf("finish = %t, %v", settled, err)
				}
				if got := finishState(ctx, t, tx); got != test.want {
					t.Fatalf("finished state:\n got %q\nwant %q", got, test.want)
				}
			})
		})
	}
}

// A result whose lease no longer holds the running job changes nothing.
func TestFinishJobNeedsTheLease(t *testing.T) {
	t.Parallel()
	db := openWorkflowTestDB(t)
	for _, test := range []struct {
		name, before string
		lockedBy     string
	}{
		{name: "claimed again by another executor", before: `UPDATE workflow_job SET locked_by = 'later-lease'`, lockedBy: "example-lease"},
		{name: "cancelled", before: `UPDATE workflow_run SET status = 'cancelled'`, lockedBy: "example-lease"},
		{name: "already settled", before: `UPDATE workflow_job SET status = 'failed'`, lockedBy: "example-lease"},
		{name: "never claimed", before: `UPDATE workflow_job SET locked_by = ''`, lockedBy: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			inFinishTx(t, db, func(ctx context.Context, tx *sql.Tx) {
				lease, _ := insertRunningJobTx(ctx, t, tx)
				if _, err := tx.ExecContext(ctx, test.before); err != nil {
					t.Fatal(err)
				}
				before := finishState(ctx, t, tx)
				lease.LockedBy = test.lockedBy
				settled, err := FinishJobTx(ctx, tx, lease, JobResult{Status: "succeeded", Nodes: []NodeResult{{NodeRunID: lease.NodeRunID}}, Summary: map[string]any{"late": true}})
				if err != nil || settled {
					t.Fatalf("finish = %t, %v; want the result refused", settled, err)
				}
				if after := finishState(ctx, t, tx); after != before {
					t.Fatalf("refused result changed the run:\n got %q\nwant %q", after, before)
				}
			})
		})
	}
}

func TestFailJobFailsEveryUnfinishedNode(t *testing.T) {
	t.Parallel()
	inFinishTx(t, openWorkflowTestDB(t), func(ctx context.Context, tx *sql.Tx) {
		lease, _ := insertRunningJobTx(ctx, t, tx)
		if settled, err := FailJobTx(ctx, tx, lease, "example failure", FailureSourceUnreachable); err != nil || !settled {
			t.Fatalf("fail = %t, %v", settled, err)
		}
		want := [5]string{
			`failed example failure 1/2 {"phase":"sync"} `, `failed example failure {"works":2} {} 1`, `failed example failure {} {} 1`,
			`failed {"error":"example failure"} 1`, `example failure 0, example failure 0`,
		}
		if got := finishState(ctx, t, tx); got != want {
			t.Fatalf("failed state:\n got %q\nwant %q", got, want)
		}
	})
}

// Only a published result outlasts a cancellation; startup recovery, which
// holds no lease, keeps one too.
func TestFinishWithoutALeaseKeepsACancellation(t *testing.T) {
	t.Parallel()
	db := openWorkflowTestDB(t)
	result := JobResult{Status: "succeeded"}
	unclaimed := func(ctx context.Context, tx *sql.Tx, lease JobLease) (bool, error) {
		return FinishUnclaimedJobTx(ctx, tx, lease.RunID, lease.JobID, result)
	}
	published := func(ctx context.Context, tx *sql.Tx, lease JobLease) (bool, error) {
		return true, FinishPublishedJobTx(ctx, tx, lease.RunID, lease.JobID, result)
	}
	for _, test := range []struct {
		name, runStatus string
		finish          func(context.Context, *sql.Tx, JobLease) (bool, error)
		settles         bool
	}{
		{name: "recovery of an interrupted run", runStatus: "running", finish: unclaimed, settles: true},
		{name: "recovery of a cancelled run", runStatus: "cancelled", finish: unclaimed},
		{name: "a published result of a cancelled run", runStatus: "cancelled", finish: published, settles: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			inFinishTx(t, db, func(ctx context.Context, tx *sql.Tx) {
				lease, _ := insertRunningJobTx(ctx, t, tx)
				if _, err := tx.ExecContext(ctx, "UPDATE workflow_run SET status = ?", test.runStatus); err != nil {
					t.Fatal(err)
				}
				if settled, err := test.finish(ctx, tx, lease); err != nil || settled != test.settles {
					t.Fatalf("finish = %t, %v; want %t", settled, err, test.settles)
				}
				want := test.runStatus
				if test.settles {
					want = "succeeded"
				}
				var got string
				if err := tx.QueryRowContext(ctx, "SELECT status FROM workflow_run").Scan(&got); err != nil || got != want {
					t.Fatalf("run = %q, %v; want %q", got, err, want)
				}
			})
		})
	}
}

// A node written while its job goes on follows the job's lease.
func TestNodeWritesNeedTheLease(t *testing.T) {
	t.Parallel()
	db := openWorkflowTestDB(t)
	for _, cancelled := range []bool{false, true} {
		inFinishTx(t, db, func(ctx context.Context, tx *sql.Tx) {
			lease, syncID := insertRunningJobTx(ctx, t, tx)
			if cancelled {
				if _, err := tx.ExecContext(ctx, "UPDATE workflow_run SET status = 'cancelled'"); err != nil {
					t.Fatal(err)
				}
			}
			before := finishState(ctx, t, tx)
			started, err := StartNodeTx(ctx, tx, lease, syncID, map[string]any{"works": 3})
			if err != nil || started == cancelled {
				t.Fatalf("start with cancelled=%t = %t, %v", cancelled, started, err)
			}
			want := before
			if started {
				want[2] = `running  {"works":3} {} 0`
			}
			if got := finishState(ctx, t, tx); got != want {
				t.Fatalf("started state:\n got %q\nwant %q", got, want)
			}
			finished, err := FinishNodeTx(ctx, tx, lease, NodeResult{NodeRunID: syncID, Status: "partial", Output: map[string]any{"failed": 1}})
			if err != nil || finished == cancelled {
				t.Fatalf("finish with cancelled=%t = %t, %v", cancelled, finished, err)
			}
			if finished {
				want[2] = `partial  {"works":3} {"failed":1} 1`
			}
			if got := finishState(ctx, t, tx); got != want {
				t.Fatalf("finished state:\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestFinishJobRejectsAnUnfinishedStatus(t *testing.T) {
	t.Parallel()
	inFinishTx(t, openWorkflowTestDB(t), func(ctx context.Context, tx *sql.Tx) {
		lease, _ := insertRunningJobTx(ctx, t, tx)
		for _, result := range []JobResult{{}, {Status: "running"}, {Status: "succeeded", Nodes: []NodeResult{{NodeRunID: lease.NodeRunID, Status: "queued"}}}} {
			if settled, err := FinishJobTx(ctx, tx, lease, result); err == nil || settled {
				t.Fatalf("finish with %+v = %t, %v; want an error", result, settled, err)
			}
		}
	})
}
