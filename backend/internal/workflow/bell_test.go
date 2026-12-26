package workflow

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

type bellTest struct {
	*testing.T
	ctx   context.Context
	db    *sqlutil.DB
	store *Store
	jobs  map[int64]int64
}

func newBellTest(t *testing.T) *bellTest {
	db := openWorkflowTestDB(t)
	return &bellTest{T: t, ctx: context.Background(), db: db, store: NewStore(db), jobs: map[int64]int64{}}
}

func (t *bellTest) must(err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (t *bellTest) inTx(run func(tx *sql.Tx) error) {
	t.Helper()
	tx, err := t.db.BeginTx(t.ctx, nil)
	t.must(err)
	defer func() { _ = tx.Rollback() }()
	t.must(run(tx))
	t.must(tx.Commit())
}

func (t *bellTest) user(name string) int64 {
	t.Helper()
	result, err := t.db.Exec("INSERT INTO user_account (username, display_name, role) VALUES (?, ?, 'user')", name, name)
	t.must(err)
	id, _ := result.LastInsertId()
	return id
}

// queue queues a run under ctx, which carries the account that asked for it.
func (t *bellTest) queue(ctx context.Context, code, triggerType, workCode string) int64 {
	t.Helper()
	var runID int64
	t.inTx(func(tx *sql.Tx) error {
		definitionID, err := EnsureDefinition(ctx, tx, code, code, "", map[string]any{})
		if err != nil {
			return err
		}
		if runID, err = InsertRun(ctx, tx, definitionID, code, code, "queued", triggerType, "synthetic", map[string]any{"work_code": workCode}, nil); err != nil {
			return err
		}
		nodeID, err := InsertNodeRun(ctx, tx, runID, NodeRunSpec{NodeID: "run", NodeType: "example_type", DisplayName: "Run", Position: 1, Status: "queued"})
		if err != nil {
			return err
		}
		t.jobs[runID], err = InsertJob(ctx, tx, runID, JobSpec{NodeRunID: nodeID, WorkerType: "example", Status: "queued"})
		return err
	})
	return runID
}

func (t *bellTest) finish(runID int64, status string) {
	t.Helper()
	t.inTx(func(tx *sql.Tx) error {
		_, err := FinishUnclaimedJobTx(t.ctx, tx, runID, t.jobs[runID], JobResult{Status: status})
		return err
	})
}

// requeue queues a finished run again under ctx, as a retry does.
func (t *bellTest) requeue(ctx context.Context, runID int64) {
	t.Helper()
	t.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE workflow_job SET status = 'queued' WHERE workflow_run_id = ?", runID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE workflow_run SET status = 'queued', finished_at = NULL WHERE id = ?", runID); err != nil {
			return err
		}
		return FollowRequeuedRun(ctx, tx, runID)
	})
}

func (t *bellTest) bell(userID int64, operator bool) Bell {
	t.Helper()
	bell, err := t.store.LoadBell(t.ctx, BellViewer{UserID: userID, CanNotify: true, CanListRuns: operator})
	t.must(err)
	return bell
}

// A run started by hand reports to the account that started it, whether or
// not that account sees workflow runs, and its failure is one entry: never a
// message too. Runs nobody asked for by hand report to no one.
func TestBellReportsAManualRunOnceToItsRequester(t *testing.T) {
	test := newBellTest(t)
	listener, operator := test.user("listener"), test.user("operator")
	asked := WithRequester(test.ctx, listener)

	failed := test.queue(asked, "ai_translation", "manual", "RJ00000001")
	scheduledFailure := test.queue(test.ctx, "database_optimize", "schedule", "")
	child := test.queue(test.ctx, "metadata_family_sync", "manual", "")
	playback := test.queue(asked, "media_cache", "playback", "RJ00000001")
	if bell := test.bell(listener, false); bell.Running.Total != 1 || bell.Running.Items[0].Run.ID != failed {
		t.Fatalf("running for the requester = %+v", bell.Running)
	}
	test.finish(failed, "failed")
	test.finish(scheduledFailure, "failed")
	test.finish(child, "succeeded")
	test.finish(playback, "succeeded")

	for name, viewer := range map[string]struct {
		userID   int64
		operator bool
		want     int64
	}{
		"requester without workflow access": {listener, false, 1},
		"requester with workflow access":    {listener, true, 2},
		"another operator":                  {operator, true, 2},
		"another account":                   {operator, false, 0},
	} {
		if bell := test.bell(viewer.userID, viewer.operator); bell.NeedsAction.Total != viewer.want || bell.News.Total != 0 {
			t.Errorf("%s: needs action = %d, news = %+v; want %d and none", name, bell.NeedsAction.Total, bell.News, viewer.want)
		}
	}

	// A retry that succeeds takes the failure away and brings a message.
	test.requeue(WithRequester(test.ctx, operator), failed)
	test.finish(failed, "succeeded")
	bell := test.bell(listener, false)
	if bell.NeedsAction.Total != 0 || bell.News.Total != 1 || bell.News.Unread != 1 || bell.News.Items[0].Subject != "RJ00000001" {
		t.Fatalf("bell after a successful retry = %+v", bell)
	}
	if bell := test.bell(operator, true); bell.NeedsAction.Total != 1 || bell.News.Total != 1 {
		t.Fatalf("the operator who retried sees %+v", bell)
	}

	// So does a retry that is a run of its own, already while it runs.
	scan := test.queue(asked, "local_library_scan", "manual", "")
	test.finish(scan, "failed")
	byOperator := WithRequester(test.ctx, operator)
	rescan := test.queue(byOperator, "local_library_scan", "manual", "")
	test.must(FollowRetriedRun(byOperator, test.db, scan, rescan))
	for userID, operates := range map[int64]bool{listener: false, operator: true} {
		if bell := test.bell(userID, operates); bell.NeedsAction.Total != map[bool]int64{false: 0, true: 1}[operates] || bell.Running.Total != 1 {
			t.Fatalf("bell of account %d while the scan is retried = %+v", userID, bell)
		}
	}
	test.finish(rescan, "succeeded")
	if bell := test.bell(listener, false); bell.News.Total != 2 || bell.News.Items[0].RunID != rescan {
		t.Fatalf("news after the retried scan = %+v", bell.News)
	}
}

// Ignoring a failure in one place ignores it in the other, and a retry that
// fails again is a new failure.
func TestBellIgnoredFailureStaysAwayUntilItFailsAgain(t *testing.T) {
	test := newBellTest(t)
	listener := test.user("listener")
	asked := WithRequester(test.ctx, listener)
	runID := test.queue(asked, "database_backup", "manual", "")
	test.finish(runID, "failed")
	bell := test.bell(listener, false)
	if bell.NeedsAction.Total != 1 || bell.NeedsAction.Items[0].NotificationID == 0 {
		t.Fatalf("needs action = %+v", bell.NeedsAction)
	}
	dismissed, err := test.store.DismissNotification(test.ctx, listener, bell.NeedsAction.Items[0].NotificationID, true)
	if err != nil || !dismissed {
		t.Fatalf("dismissed = %v, %v", dismissed, err)
	}
	for _, operator := range []bool{false, true} {
		if bell := test.bell(listener, operator); bell.NeedsAction.Total != 0 {
			t.Fatalf("ignored failure still shown with workflow access %v", operator)
		}
	}
	test.requeue(asked, runID)
	test.finish(runID, "failed")
	for _, operator := range []bool{false, true} {
		if bell := test.bell(listener, operator); bell.NeedsAction.Total != 1 {
			t.Fatalf("a new failure is missing with workflow access %v", operator)
		}
	}
}

// A retry that is a run of its own takes its failure off the bell while it runs,
// and settles it only by success: a cancelled retry brings the failure back, and
// one that joined a run over less leaves it where it is. The run list keeps it
// all along.
func TestBellBringsBackAFailureItsRetryDidNotSettle(t *testing.T) {
	const full, incremental = `{"mode":"full"}`, `{"mode":"incremental"}`
	for _, tt := range []struct {
		name, retryInput, retryEnds string
		whileRunning, after         int64
	}{
		{"cancelled retry", full, "cancelled", 0, 1},
		{"successful retry", full, "succeeded", 0, 0},
		{"retry that joined a partial index", incremental, "succeeded", 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			test := newBellTest(t)
			listener := test.user("listener")
			asked := WithRequester(test.ctx, listener)
			queue := func(input string) int64 {
				t.Helper()
				runID := test.queue(asked, "local_media_index", "manual", "")
				_, err := test.db.Exec("UPDATE workflow_run SET input_json = ? WHERE id = ?", input, runID)
				test.must(err)
				return runID
			}
			expect := func(when string, inBell, inList int64) {
				t.Helper()
				for _, operator := range []bool{false, true} {
					if bell := test.bell(listener, operator); bell.NeedsAction.Total != inBell {
						t.Errorf("%s, workflow access %v: needs action = %d, want %d", when, operator, bell.NeedsAction.Total, inBell)
					}
				}
				page, err := test.store.ListRuns(test.ctx, ListRunsOptions{View: "attention", Page: 1, PageSize: 10, ViewerUserID: listener, CanViewAll: true})
				if test.must(err); page.Total != inList {
					t.Errorf("%s: %d runs need attention, want %d", when, page.Total, inList)
				}
			}
			failed := queue(full)
			test.finish(failed, "failed")
			retry := queue(tt.retryInput)
			test.must(FollowRetriedRun(asked, test.db, failed, retry))
			expect("while the retry runs", tt.whileRunning, 1)
			test.finish(retry, tt.retryEnds)
			expect("after the retry", tt.after, tt.after)
		})
	}
}

// An account keeps its failure while another account's run of the same task,
// which it is not shown, is queued or fails. Only a success settles it for
// everyone. An operator, who sees both runs, has the latest alone.
func TestBellKeepsAFailureAnotherAccountsRunDidNotSettle(t *testing.T) {
	test := newBellTest(t)
	listener, other, operator := test.user("listener"), test.user("other"), test.user("operator")
	const code = "RJ00000001"
	expect := func(when string, userID int64, operates bool, want ...int64) {
		t.Helper()
		got := []int64{}
		for _, item := range test.bell(userID, operates).NeedsAction.Items {
			got = append(got, item.RunIDs...)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: account %d needs to act on runs %v, want %v", when, userID, got, want)
		}
	}
	first := test.queue(WithRequester(test.ctx, listener), "remote_work_fetch", "manual", code)
	test.finish(first, "failed")
	second := test.queue(WithRequester(test.ctx, other), "remote_work_fetch", "manual", code)
	expect("while the other run is queued", listener, false, first)
	expect("while the other run is queued", operator, true)
	test.finish(second, "failed")
	expect("after the other run failed", listener, false, first)
	expect("after the other run failed", other, false, second)
	expect("after the other run failed", operator, true, second)

	// The account's own later failure stands for the first, also once ignored.
	third := test.queue(WithRequester(test.ctx, listener), "remote_work_fetch", "manual", code)
	test.finish(third, "failed")
	expect("after its own second failure", listener, false, third)
	ignored, err := test.store.DismissNotification(test.ctx, listener, test.bell(listener, false).NeedsAction.Items[0].NotificationID, true)
	if test.must(err); !ignored {
		t.Fatal("the failure was not ignored")
	}
	expect("after ignoring the latest failure", listener, false)

	test.finish(test.queue(WithRequester(test.ctx, operator), "remote_work_fetch", "manual", code), "succeeded")
	expect("after the operator's run succeeded", other, false)
	expect("after the operator's run succeeded", operator, true)
}

// A failed run that only others may see does not take an earlier one of its
// task off the lists of an account whose workflow access leaves it out.
func TestAFailureTheViewerCannotSeeHidesNone(t *testing.T) {
	test := newBellTest(t)
	viewer, other := test.user("viewer"), test.user("other")
	private := func(userID int64, status, finishedAt string) int64 {
		t.Helper()
		result, err := test.db.Exec(`INSERT INTO workflow_run (workflow_code, display_name, status, trigger_type, trigger_reason, input_json, finished_at)
			VALUES ('example_custom', 'Example', ?, 'manual', 'custom_definition', json_object('example', 1, 'requested_by_user_id', ?), ?)`, status, userID, finishedAt)
		test.must(err)
		id, _ := result.LastInsertId()
		return id
	}
	own := private(viewer, "failed", "2030-01-01 00:00:00")
	private(other, "failed", "2030-01-02 00:00:00")
	private(other, "queued", "")
	if bell := test.bell(viewer, true); bell.NeedsAction.Total != 1 || bell.NeedsAction.Items[0].Run.ID != own {
		t.Errorf("needs action = %+v", bell.NeedsAction)
	}
	page, err := test.store.ListRuns(test.ctx, ListRunsOptions{View: "attention", ViewerUserID: viewer})
	if test.must(err); page.Total != 1 || page.ViewTotals.Attention != 1 || page.Dismissible != 1 || page.Runs[0].ID != own {
		t.Errorf("runs that need attention = %+v", page)
	}
	if view, err := test.store.RunView(test.ctx, own, viewer, false); err != nil || view != "attention" {
		t.Errorf("view of the run = %q, %v", view, err)
	}
	reviewed, err := test.store.ReviewRuns(test.ctx, ReviewOptions{ViewerUserID: viewer})
	if test.must(err); reviewed.Reviewed != 1 || reviewed.Remaining != 0 {
		t.Errorf("review = %+v", reviewed)
	}
}

// The news a run brought is told beside the run's failure, so an account that
// lists runs is not the only one to miss it, and clearing takes only what the
// bell showed.
func TestBellTellsTheNewsOfARunThatDidNotFinishEverything(t *testing.T) {
	test := newBellTest(t)
	listener := test.user("listener")
	runID := test.queue(test.ctx, "creator_subscription_refresh", "schedule", "")
	test.finish(runID, "partial")
	test.inTx(func(tx *sql.Tx) error {
		return InsertNotification(test.ctx, tx, NotificationSpec{
			UserID: listener, RunID: runID, Type: "subscription_release", Status: "succeeded", WorkCode: "RJ00000001", Count: 3,
		})
	})
	for operator, failures := range map[bool]int64{false: 0, true: 1} {
		bell := test.bell(listener, operator)
		if bell.NeedsAction.Total != failures || bell.News.Total != 1 || bell.News.Unread != 1 || bell.News.Items[0].Count != 3 {
			t.Errorf("workflow access %v: needs action = %d, news = %+v; want %d and the release", operator, bell.NeedsAction.Total, bell.News, failures)
		}
	}
	_, err := test.store.ClearNews(test.ctx, listener, test.bell(listener, true).News.Sequence)
	test.must(err)
	if bell := test.bell(listener, true); bell.NeedsAction.Total != 1 || bell.News.Total != 0 {
		t.Errorf("bell after clearing the messages = %+v", bell)
	}
}

// What waits for a decision stays on the bell while the task runs again, and is
// no message meanwhile, so nothing that marks the shown messages covers it.
func TestBellKeepsProductsNotFoundWhileTheirSyncRunsAgain(t *testing.T) {
	test := newBellTest(t)
	operator := test.user("operator")
	asked := WithRequester(test.ctx, operator)
	runID := test.queue(asked, "metadata_sync", "manual", "")
	test.finish(runID, "succeeded")
	for _, statement := range []string{
		`INSERT INTO metadata_sync_attempt(id) VALUES(2)`,
		`INSERT INTO metadata_sync_attempt_run(attempt_id,workflow_run_id) SELECT 2,MAX(id) FROM workflow_run`,
		`INSERT INTO work(id,primary_code,title) VALUES(1,'` + testfixture.WorkCode(testfixture.PrefixRJ, 0) + `','Example work')`,
		`INSERT INTO metadata_sync_attempt_work(attempt_id,work_id,provider_id,component,status) SELECT 2,1,id,'metadata','unavailable' FROM metadata_provider WHERE code='dlsite'`,
		`INSERT INTO work_metadata_sync_state(work_id,provider_id,component,attempt_id,status) SELECT 1,id,'metadata',2,'unavailable' FROM metadata_provider WHERE code='dlsite'`,
	} {
		_, err := test.db.Exec(statement)
		test.must(err)
	}
	test.queue(test.ctx, "metadata_sync", "schedule", "")
	if bell := test.bell(operator, true); bell.NeedsAction.Total != 1 || bell.NeedsAction.Items[0].Run.ID != runID || bell.Running.Total != 1 || bell.News.Total != 0 || bell.News.Sequence != 0 {
		t.Fatalf("bell while the sync runs again = %+v", bell)
	}
}

// A run that stops because its executor is gone is a failure of its own, so
// ignoring the one before does not hide it.
func TestBellShowsAnIgnoredFailureAgainWhenItsRetryIsInterrupted(t *testing.T) {
	for name, interrupt := range map[string]string{
		"job without an executor": "UPDATE workflow_job SET status = 'running', locked_by = 'example-lease', recoverable = 0 WHERE workflow_run_id = ?",
		"run without a job":       "UPDATE workflow_job SET status = 'failed', updated_at = '2000-01-01 00:00:00' WHERE workflow_run_id = ?",
	} {
		t.Run(name, func(t *testing.T) {
			test := newBellTest(t)
			listener := test.user("listener")
			asked := WithRequester(test.ctx, listener)
			runID := test.queue(asked, "database_optimize", "manual", "")
			test.finish(runID, "failed")
			ignored, err := test.store.DismissNotification(test.ctx, listener, test.bell(listener, false).NeedsAction.Items[0].NotificationID, true)
			if test.must(err); !ignored {
				t.Fatal("the failure was not ignored")
			}
			test.requeue(asked, runID)
			_, err = test.db.Exec("UPDATE workflow_run SET status = 'running' WHERE id = ?", runID)
			test.must(err)
			_, err = test.db.Exec(interrupt, runID)
			test.must(err)
			swept, err := test.store.SettleOrphans(test.ctx, OrphanSweep{SettleIdleRuns: true, CanViewAll: true})
			if test.must(err); swept.Failed != 1 {
				t.Fatalf("sweep = %+v", swept)
			}
			for _, operator := range []bool{false, true} {
				if bell := test.bell(listener, operator); bell.NeedsAction.Total != 1 {
					t.Errorf("workflow access %v: needs action = %d, want the interrupted run", operator, bell.NeedsAction.Total)
				}
			}
		})
	}
}

// The runs of one request, and those a bulk run starts for it, are one
// message once all of them ended, and their failures one entry.
func TestBellFoldsTheRunsOfOneRequest(t *testing.T) {
	test := newBellTest(t)
	listener := test.user("listener")
	parent := test.queue(WithRequester(test.ctx, listener), bulkWorkflowCode, "manual", "")
	var children []int64
	for _, code := range []string{"RJ00000001", "RJ00000002", "RJ00000003", "RJ00000004"} {
		runID := test.queue(test.ctx, "remote_work_fetch", "manual", code)
		test.must(FollowChildRun(test.ctx, test.db, parent, runID))
		children = append(children, runID)
	}
	test.finish(parent, "succeeded")
	test.finish(children[0], "succeeded")
	// An attempt that fails and is retried on its own is still running.
	test.finish(children[1], "failed")
	test.requeue(test.ctx, children[1])
	test.finish(children[2], "failed")
	test.finish(children[3], "failed")
	bell := test.bell(listener, true)
	if bell.News.Total != 0 || bell.Running.Total != 1 || bell.Running.Items[0].BatchTotal != 4 || bell.Running.Items[0].BatchFinished != 3 {
		t.Fatalf("bell while the batch runs = %+v", bell)
	}
	test.finish(children[1], "succeeded")
	bell = test.bell(listener, true)
	if bell.News.Total != 1 || bell.News.Items[0].Count != 2 || bell.News.Items[0].WorkflowCode != "remote_work_fetch" ||
		bell.NeedsAction.Total != 1 || len(bell.NeedsAction.Items[0].RunIDs) != 2 {
		t.Fatalf("bell after the batch = %+v", bell)
	}
	if dismissed, err := test.store.DismissNotification(test.ctx, listener, bell.News.Items[0].ID, true); err != nil || !dismissed {
		t.Fatalf("dismissed = %v, %v", dismissed, err)
	}
	if bell := test.bell(listener, true); bell.News.Total != 0 || bell.NeedsAction.Total != 1 {
		t.Fatalf("bell after dismissing the batch message = %+v", bell)
	}
}

// Reading or clearing covers what the account was shown and nothing that
// arrived since. News a run brought stands in for the run's own message.
func TestBellReadAndClearStopAtWhatWasShown(t *testing.T) {
	test := newBellTest(t)
	listener := test.user("listener")
	first := test.queue(WithRequester(test.ctx, listener), "creator_subscription_refresh", "manual", "")
	test.finish(first, "succeeded")
	test.inTx(func(tx *sql.Tx) error {
		return InsertNotification(test.ctx, tx, NotificationSpec{
			UserID: listener, RunID: first, Type: "subscription_release", Status: "succeeded", WorkCode: "RJ00000001", Count: 4,
		})
	})
	shown := test.bell(listener, false).News
	if shown.Total != 1 || shown.Items[0].Type != "subscription_release" || shown.Items[0].Count != 4 {
		t.Fatalf("news = %+v", shown)
	}
	test.finish(test.queue(WithRequester(test.ctx, listener), "database_backup", "manual", ""), "succeeded")

	_, err := test.store.MarkNotificationsRead(test.ctx, listener, shown.Sequence)
	test.must(err)
	if news := test.bell(listener, false).News; news.Total != 2 || news.Unread != 1 || !news.Items[0].Unread || news.Items[1].Unread {
		t.Fatalf("news after reading = %+v", news)
	}
	_, err = test.store.ClearNews(test.ctx, listener, shown.Sequence)
	test.must(err)
	if news := test.bell(listener, false).News; news.Total != 1 || news.Items[0].WorkflowCode != "database_backup" {
		t.Fatalf("news after clearing = %+v", news)
	}
}

// A page that saw a message compares numbers with it, so deleting that message
// never gives its number, or a lower one, to a message the page has not shown.
func TestBellNumbersANewMessageAboveADeletedOne(t *testing.T) {
	test := newBellTest(t)
	listener := test.user("listener")
	asked := WithRequester(test.ctx, listener)
	for range 3 {
		test.finish(test.queue(asked, "database_backup", "manual", ""), "succeeded")
	}
	seen := test.bell(listener, false).News.Sequence
	_, err := test.store.ClearNews(test.ctx, listener, 0)
	test.must(err)
	_, err = test.db.Exec("DELETE FROM workflow_notification WHERE dismissed_at IS NOT NULL")
	test.must(err)

	test.finish(test.queue(asked, "remote_work_fetch", "manual", "RJ00000001"), "succeeded")
	_, err = test.store.MarkNotificationsRead(test.ctx, listener, seen)
	test.must(err)
	if news := test.bell(listener, false).News; news.Unread != 1 || news.Sequence <= seen {
		t.Fatalf("news after a cleanup = %+v, want a message above %d", news, seen)
	}
}
