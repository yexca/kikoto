package ranking

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

func TestRefreshDuringPullSurvivesItsResult(t *testing.T) {
	t.Parallel()
	for _, failed := range []bool{false, true} {
		t.Run(strconv.FormatBool(failed), func(t *testing.T) {
			env := newTestEnv(t)
			ctx := context.Background()
			if err := env.store.EnsureDispatchers(ctx); err != nil {
				t.Fatal(err)
			}
			list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,pull_requested_at)
				VALUES('dlsite','day',0,'2000-01-01 00:00:00')`)
			requested := false
			puller := pullerFunc(func(context.Context, List, Variant) (Pull, error) {
				if !requested {
					requested = true
					if _, err := env.store.RequestPulls(ctx, []int64{list.ID}, env.userID, "manual_run"); err != nil {
						t.Fatal(err)
					}
				}
				if failed {
					return Pull{}, errors.New("example ranking failure")
				}
				return pulled("RJ00000000"), nil
			})
			env.runPull(t, puller, time.Now().UTC())
			if !env.list(t, list.ID).PullRequested {
				t.Fatal("the completed pull erased the refresh requested while it was running")
			}
			if next := env.scalar(t, `SELECT trigger.next_run_at FROM workflow_trigger AS trigger
				JOIN workflow_definition AS definition ON definition.id=trigger.workflow_definition_id
				WHERE definition.code=?`, DLsiteWorkflowCode); !next.Valid || next.String > sqlutil.Timestamp(time.Now().UTC()) {
				t.Fatalf("the retained refresh is not due: %v", next)
			}
		})
	}
}

func TestPullCompletionReadsCurrentSchedule(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,pull_requested_at)
		VALUES('dlsite','day',1,'2000-01-01 00:00:00')`)
	changed := false
	puller := pullerFunc(func(context.Context, List, Variant) (Pull, error) {
		if !changed {
			changed = true
			if _, err := env.db.Exec("UPDATE ranking_list SET auto_refresh=0,next_pull_at=NULL WHERE id=?", list.ID); err != nil {
				t.Fatal(err)
			}
		}
		return pulled("RJ00000000"), nil
	})
	env.runPull(t, puller, time.Now().UTC())
	if current := env.list(t, list.ID); current.NextPullAt != nil || current.AutoRefresh {
		t.Fatalf("completion scheduled another pull after automatic pulls were disabled: %+v", current)
	}
}

func TestRunThatCannotTakeItsListsKeepsTheirRequests(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	if err := env.store.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,next_pull_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	runs, err := env.store.RequestPulls(ctx, []int64{list.ID}, env.userID, "manual_run")
	if err != nil || len(runs) != 1 {
		t.Fatalf("queue: %+v %v", runs, err)
	}
	job := env.claim(t)
	env.exec(t, `CREATE TRIGGER example_ranking_claim_failure BEFORE UPDATE OF pull_requested_at ON ranking_list
		BEGIN SELECT RAISE(FAIL, 'example claim failure'); END`)
	puller := pullerFunc(func(context.Context, List, Variant) (Pull, error) {
		t.Fatal("a run without lists contacted the provider")
		return Pull{}, nil
	})
	if err := env.store.RunPull(ctx, job.lease, job.payload, puller, time.Now); err == nil {
		t.Fatal("the run took its lists despite the failure")
	}
	env.exec(t, "DROP TRIGGER example_ranking_claim_failure")
	env.store.SettleEndedPulls(ctx)
	if status := env.scalar(t, "SELECT status FROM workflow_run WHERE id=?", runs[0].RunID); status.String != "failed" {
		t.Fatalf("run = %v", status)
	}
	current := env.list(t, list.ID)
	if !current.PullRequested || current.NextPullAt == nil || *current.NextPullAt != "2000-01-01 00:00:00" {
		t.Fatalf("a run that pulled nothing consumed the request or the due pull: %+v", current)
	}
	now := time.Now().UTC()
	next := env.scalar(t, `SELECT trigger.next_run_at FROM workflow_trigger AS trigger
		JOIN workflow_definition AS definition ON definition.id=trigger.workflow_definition_id
		WHERE definition.code=?`, DLsiteWorkflowCode)
	if !next.Valid || next.String <= sqlutil.Timestamp(now) || next.String > sqlutil.Timestamp(now.Add(DispatchRetryDelay+time.Minute)) {
		t.Fatalf("the dispatcher after a run without lists = %v, want the retry delay", next)
	}
}

// A run that fails before it takes its lists, here on an unreadable input,
// keeps the "Pull now" request and the due pull, and its target is dispatched
// again after the retry delay instead of a full interval later.
func TestRunFailingBeforeItsClaimKeepsTheirRequests(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	if err := env.store.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,next_pull_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	runs, err := env.store.RequestPulls(ctx, []int64{list.ID}, env.userID, "manual_run")
	if err != nil || len(runs) != 1 {
		t.Fatalf("queue: %+v %v", runs, err)
	}
	job := env.claim(t)
	job.payload = "{"
	puller := pullerFunc(func(context.Context, List, Variant) (Pull, error) {
		t.Fatal("a run without lists contacted the provider")
		return Pull{}, nil
	})
	runErr := env.store.RunPull(ctx, job.lease, job.payload, puller, time.Now)
	if runErr == nil {
		t.Fatal("the run read an unreadable input")
	}
	env.store.SettleEndedPulls(ctx)
	if status := env.scalar(t, "SELECT status FROM workflow_run WHERE id=?", runs[0].RunID); status.String != "failed" {
		t.Fatalf("run = %v", status)
	}
	current := env.list(t, list.ID)
	if !current.PullRequested || current.NextPullAt == nil || *current.NextPullAt != "2000-01-01 00:00:00" {
		t.Fatalf("a run that failed before its claim consumed the request or the due pull: %+v", current)
	}
	now := time.Now().UTC()
	next := env.scalar(t, `SELECT trigger.next_run_at FROM workflow_trigger AS trigger
		JOIN workflow_definition AS definition ON definition.id=trigger.workflow_definition_id
		WHERE definition.code=?`, DLsiteWorkflowCode)
	if !next.Valid || next.String <= sqlutil.Timestamp(now) || next.String > sqlutil.Timestamp(now.Add(DispatchRetryDelay+time.Minute)) {
		t.Fatalf("the dispatcher after a run that failed before its claim = %v, want the retry delay", next)
	}
}

func TestPartialScheduleWriteFailureIsReconciled(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	day := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,last_pulled_at,pull_requested_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00','2000-01-01 00:00:00')`)
	env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','week',1,360,'2000-01-01 00:00:00')`)
	if err := env.store.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	queued, err := env.store.Enqueue(ctx, Target{Provider: ProviderDLsite}, workflow.RunTrigger{Type: "manual"}, env.userID)
	if err != nil {
		t.Fatal(err)
	}
	job := env.claim(t)
	env.exec(t, `CREATE TRIGGER example_ranking_schedule_failure BEFORE UPDATE OF last_pulled_at ON ranking_list
		WHEN NEW.id=`+strconv.FormatInt(day.ID, 10)+` AND NEW.last_status='succeeded'
		BEGIN SELECT RAISE(FAIL, 'example schedule failure'); END`)
	changed := false
	puller := pullerFunc(func(context.Context, List, Variant) (Pull, error) {
		if !changed {
			changed = true
			current := env.list(t, day.ID)
			next := current
			next.RefreshIntervalMinutes = 120
			if err := env.store.SaveList(ctx, current, next, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		return pulled("RJ00000000"), nil
	})
	if err := env.store.RunPull(ctx, job.lease, job.payload, puller, time.Now); err != nil {
		t.Fatal(err)
	}
	if status := env.scalar(t, "SELECT status FROM workflow_run WHERE id=?", queued.RunID); status.String != "partial" {
		t.Fatalf("run with one schedule write failure = %v", status)
	}
	env.exec(t, "DROP TRIGGER example_ranking_schedule_failure")
	env.store.SettleEndedPulls(ctx)
	current := env.list(t, day.ID)
	if current.NextPullAt == nil || *current.NextPullAt <= sqlutil.Timestamp(time.Now().UTC()) {
		t.Fatalf("partial completion left the changed schedule overdue: %+v", current)
	}
	// A reconciler that selected the job before settlement can reach it
	// afterwards. The persisted marker makes that settlement idempotent.
	tx, err := env.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := settleRunTx(ctx, tx, queued.RunID, time.Now().Add(24*time.Hour), false); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if after := env.list(t, day.ID); after.NextPullAt == nil || *after.NextPullAt != *current.NextPullAt {
		t.Fatalf("an already settled schedule moved during a repeated settlement: before=%+v after=%+v", current, after)
	}
}

func TestRunWithARecordedOrderIsNotFailed(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	env.exec(t, `DELETE FROM ranking_variant WHERE ranking_list_id = `+strconv.FormatInt(list.ID, 10)+` AND (release_window <> '' OR sort <> '')`)
	env.exec(t, `CREATE TRIGGER example_ranking_schedule_failure BEFORE UPDATE OF last_pulled_at ON ranking_list
		WHEN NEW.last_status = 'succeeded' BEGIN SELECT RAISE(FAIL, 'example schedule failure'); END`)
	runID := env.runPull(t, &fakePuller{pulls: map[int64]Pull{list.ID: pulled("RJ00000000")}}, time.Now().UTC())
	if status := env.scalar(t, "SELECT status FROM workflow_run WHERE id=?", runID); status.String != "partial" {
		t.Fatalf("run whose only order was recorded but whose schedule was not = %v", status)
	}
	if snapshots := env.scalar(t, "SELECT COUNT(*) FROM ranking_snapshot"); snapshots.String != "1" {
		t.Fatalf("snapshots = %v", snapshots)
	}
}

func TestSettlementReadsOnlyUnsettledPulls(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	rows, err := env.db.Query("EXPLAIN QUERY PLAN " + unsettledPullsSQL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	plan := []string{}
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if len(plan) == 0 || !strings.Contains(strings.Join(plan, "\n"), "idx_workflow_job_ranking_unsettled") {
		t.Fatalf("the coordinator's settlement query scans more than the unsettled pulls: %q", plan)
	}
}

func TestSnapshotFailureKeepsItsRecordedRetry(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','day',1,120,'2000-01-01 00:00:00')`)
	env.exec(t, `CREATE TRIGGER example_ranking_snapshot_failure BEFORE INSERT ON ranking_snapshot
		BEGIN SELECT RAISE(FAIL, 'example snapshot failure'); END`)
	now := time.Now().UTC().Truncate(time.Second)
	env.runPull(t, &fakePuller{pulls: map[int64]Pull{list.ID: pulled("RJ00000000")}}, now)
	if err := env.store.settleEndedPulls(context.Background()); err != nil {
		t.Fatal(err)
	}
	if current := env.list(t, list.ID); current.NextPullAt == nil || *current.NextPullAt != sqlutil.Timestamp(now.Add(time.Hour)) {
		t.Fatalf("a snapshot failure's persisted retry was replaced by the ordinary two-hour interval: %+v", current)
	}
}

// A pull that ends after its run was cancelled records the order it received,
// and leaves the run and the schedule the cancellation settled as they are.
func TestLatePullResultKeepsTheCancellation(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	env.exec(t, `DELETE FROM ranking_variant WHERE ranking_list_id = `+strconv.FormatInt(list.ID, 10)+` AND (release_window <> '' OR sort <> '')`)
	puller := pullerFunc(func(context.Context, List, Variant) (Pull, error) {
		tx, err := env.db.BeginTx(ctx, nil)
		if err != nil {
			return Pull{}, err
		}
		defer func() { _ = tx.Rollback() }()
		runID, err := sqlutil.SelectID(ctx, tx, "SELECT id FROM workflow_run WHERE status = 'running'")
		if err != nil {
			return Pull{}, err
		}
		if err := env.store.CancelRunTx(ctx, tx, runID); err != nil {
			return Pull{}, err
		}
		for _, table := range []string{"workflow_job", "workflow_node_run", "workflow_run"} {
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET status = 'cancelled' WHERE status IN ('queued', 'running')"); err != nil {
				return Pull{}, err
			}
		}
		return pulled("RJ00000000"), tx.Commit()
	})
	if _, err := env.store.Enqueue(ctx, Target{Provider: ProviderDLsite}, workflow.RunTrigger{Type: "manual"}, env.userID); err != nil {
		t.Fatal(err)
	}
	job := env.claim(t)
	// The executor reports that its run is no longer its own, or ends quietly;
	// either way it changes nothing.
	_ = env.store.RunPull(ctx, job.lease, job.payload, puller, time.Now)
	for _, table := range []string{"workflow_job", "workflow_node_run", "workflow_run"} {
		if statuses := env.scalar(t, "SELECT group_concat(DISTINCT status) FROM "+table); statuses.String != "cancelled" {
			t.Errorf("%s after the late result = %q", table, statuses.String)
		}
	}
	if settled := env.scalar(t, "SELECT json_extract(checkpoint_json, '$.rankingScheduleSettled') FROM workflow_job"); settled.String != "1" {
		t.Errorf("the late result reopened the settled schedule: %v", settled)
	}
}

// A result that cannot be written leaves the job running under its lease for
// the runner to settle, with the schedule still unsettled.
func TestInterruptedPullResultKeepsTheLease(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	list := env.insertList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,pull_requested_at)
		VALUES('dlsite','day',1,'2000-01-01 00:00:00')`)
	if _, err := env.store.Enqueue(ctx, Target{Provider: ProviderDLsite}, workflow.RunTrigger{Type: "manual"}, env.userID); err != nil {
		t.Fatal(err)
	}
	job := env.claim(t)
	env.exec(t, `CREATE TRIGGER example_ranking_result_failure BEFORE UPDATE OF status ON workflow_run
		BEGIN SELECT RAISE(ABORT, 'example result write failure'); END`)
	puller := &fakePuller{pulls: map[int64]Pull{list.ID: pulled("RJ00000000")}}
	if err := env.store.RunPull(ctx, job.lease, job.payload, puller, time.Now); err == nil {
		t.Fatal("the interrupted result reported no error")
	}
	state := env.scalar(t, `SELECT status || '/' || locked_by || '/' || COALESCE(json_extract(checkpoint_json, '$.rankingScheduleSettled'), 0) FROM workflow_job`)
	if state.String != "running/"+job.lease.LockedBy+"/0" {
		t.Fatalf("job after the interrupted result = %s", state.String)
	}
}
