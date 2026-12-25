package workflow

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// Recovery must clear current attention without changing historical failure,
// and a later provider failure must not reopen the old run's association.
func TestAttentionTracksMetadataRecoveryAndViewerReviews(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	statements := []string{
		`INSERT INTO user_account(id,username,role) VALUES(1,'example_admin_a','admin'),(2,'example_admin_b','admin')`,
		`INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type) VALUES
   (11,'metadata_sync','Example metadata','failed','manual'),
   (12,'remote_work_fetch','Example fetch','failed','manual'),
   (13,'local_library_scan','Example review','partial','manual'),
   (14,'local_library_scan','Example active','running','manual'),
   (15,'local_library_scan','Example cancelled','cancelled','manual'),
   (16,'metadata_sync','Example unrecorded failure','failed','manual')`,
		`INSERT INTO workflow_candidate(workflow_run_id,candidate_type,status) VALUES(13,'example_review','pending')`,
		`INSERT INTO metadata_sync_attempt(id) VALUES(2),(3),(4)`,
		`INSERT INTO metadata_sync_attempt_run(attempt_id,workflow_run_id) VALUES(2,11)`,
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO work(id,primary_code,title) VALUES(1,?,'Example work')`, testfixture.WorkCode(testfixture.PrefixRJ, 0)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO metadata_sync_attempt_work(attempt_id,work_id,provider_id,component,status) SELECT 2,1,id,'metadata','failed' FROM metadata_provider WHERE code='dlsite'`,
		`INSERT INTO work_metadata_sync_state(work_id,provider_id,component,attempt_id,status) SELECT 1,id,'metadata',2,'failed' FROM metadata_provider WHERE code='dlsite'`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	store := NewStore(db)
	list := func(view string, viewer int64) RunsPage {
		t.Helper()
		result, err := store.ListRuns(ctx, ListRunsOptions{View: view, Page: 1, PageSize: 100, ViewerUserID: viewer, CanViewAll: true})
		if err != nil {
			t.Fatal(err)
		}
		// A run says which list holds it, so a link to it can open that list.
		for _, run := range result.Runs {
			if held, err := store.RunView(ctx, run.ID, viewer, true); err != nil || held != view {
				t.Fatalf("run %d of %s reports view %q: %v", run.ID, view, held, err)
			}
		}
		return result
	}
	list("running", 1)
	first := list("attention", 1)
	if first.Total != 4 || first.ViewTotals.Attention != 4 || first.ViewTotals.History != 1 || first.ViewTotals.Running != 1 {
		t.Fatalf("initial counts: %#v", first)
	}
	if _, err := db.ExecContext(ctx, `UPDATE work_metadata_sync_state SET status='succeeded',attempt_id=3,last_success_attempt_id=3`); err != nil {
		t.Fatal(err)
	}
	history := list("history", 1)
	if history.Total != 2 || history.ViewTotals.Attention != 3 {
		t.Fatalf("resolved counts: %#v", history)
	}
	found := false
	for _, run := range history.Runs {
		if run.ID == 11 {
			found = true
			if run.Status != "failed" || run.PendingMetadata != 0 {
				t.Fatalf("history changed: %#v", run)
			}
		}
	}
	if !found {
		t.Fatal("resolved metadata run missing from history")
	}
	if _, err := db.ExecContext(ctx, `UPDATE work_metadata_sync_state SET status='failed',attempt_id=4`); err != nil {
		t.Fatal(err)
	}
	if got := list("attention", 1); got.Total != 3 {
		t.Fatalf("later failure reopened old run: %#v", got)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO workflow_run_review(workflow_run_id,user_id,status,reviewed_at) VALUES(12,1,'reviewed',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if got := list("attention", 1); got.Total != 2 {
		t.Fatalf("viewer acknowledgement missing: %#v", got)
	}
	if got := list("attention", 2); got.Total != 3 {
		t.Fatalf("another viewer's acknowledgement leaked: %#v", got)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO workflow_run_review(workflow_run_id,user_id,status,reviewed_at) VALUES(13,1,'reviewed',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if got := list("attention", 1); got.Total != 2 {
		t.Fatalf("review hid pending candidate: %#v", got)
	}
	page, err := store.ListRuns(ctx, ListRunsOptions{View: "attention", Page: 2, PageSize: 1, ViewerUserID: 1, CanViewAll: true})
	if err != nil || page.Total != 2 || len(page.Runs) != 1 || page.Runs[0].ID != 13 {
		t.Fatalf("attention pagination: %#v %v", page, err)
	}
}

// A product DLsite reports as not found stops needing attention once a remote
// source fills the work, while a retryable failure still needs it.
func TestAttentionSettlesNotFoundFilledByRemoteSource(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO user_account(id,username,role) VALUES(1,'example_admin_a','admin')`,
		`INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type) VALUES(21,'metadata_sync','Example metadata','partial','manual')`,
		`INSERT INTO metadata_sync_attempt(id) VALUES(2)`,
		`INSERT INTO metadata_sync_attempt_run(attempt_id,workflow_run_id) VALUES(2,21)`,
		`INSERT INTO metadata_provider(code,display_name) VALUES('kikoeru_source_example_remote','Example Remote')`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO work(id,primary_code,title) VALUES(1,?,'Example work')`, testfixture.WorkCode(testfixture.PrefixRJ, 0)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO metadata_sync_attempt_work(attempt_id,work_id,provider_id,component,status) SELECT 2,1,id,'metadata','unavailable' FROM metadata_provider WHERE code='dlsite'`,
		`INSERT INTO work_metadata_sync_state(work_id,provider_id,component,attempt_id,status) SELECT 1,id,'metadata',2,'unavailable' FROM metadata_provider WHERE code='dlsite'`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	store := NewStore(db)
	pending := func() int64 {
		t.Helper()
		result, err := store.ListRuns(ctx, ListRunsOptions{View: "attention", Page: 1, PageSize: 10, ViewerUserID: 1, CanViewAll: true})
		if err != nil {
			t.Fatal(err)
		}
		return result.Total
	}
	if got := pending(); got != 1 {
		t.Fatalf("not found without metadata: %d", got)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO work_metadata_field_source(work_id,field_name,provider_id) SELECT 1,'title',id FROM metadata_provider WHERE code='kikoeru_source_example_remote'`); err != nil {
		t.Fatal(err)
	}
	if got := pending(); got != 0 {
		t.Fatalf("remote-filled work still needs attention: %d", got)
	}
	if _, err := db.ExecContext(ctx, `UPDATE work_metadata_sync_state SET status='failed'`); err != nil {
		t.Fatal(err)
	}
	if got := pending(); got != 1 {
		t.Fatalf("retryable failure settled: %d", got)
	}
}

// A not-found product, such as a delisted work, leaves a viewer's attention
// once that viewer reviews the run, and everyone's once it is dismissed. A
// retryable failure needs attention despite a review.
func TestAttentionLetsReviewsAndDismissalsSettleNotFound(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO user_account(id,username,role) VALUES(1,'example_admin_a','admin'),(2,'example_admin_b','admin')`,
		`INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type) VALUES(31,'metadata_sync','Example metadata','succeeded','manual')`,
		`INSERT INTO metadata_sync_attempt(id) VALUES(2)`,
		`INSERT INTO metadata_sync_attempt_run(attempt_id,workflow_run_id) VALUES(2,31)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO work(id,primary_code,title) VALUES(1,?,'Example work')`, testfixture.WorkCode(testfixture.PrefixRJ, 0)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO metadata_sync_attempt_work(attempt_id,work_id,provider_id,component,status) SELECT 2,1,id,'metadata','unavailable' FROM metadata_provider WHERE code='dlsite'`,
		`INSERT INTO work_metadata_sync_state(work_id,provider_id,component,attempt_id,status) SELECT 1,id,'metadata',2,'unavailable' FROM metadata_provider WHERE code='dlsite'`,
		`INSERT INTO workflow_run_review(workflow_run_id,user_id,status,reviewed_at) VALUES(31,1,'reviewed',CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	store := NewStore(db)
	attention := func(viewer int64) RunsPage {
		t.Helper()
		result, err := store.ListRuns(ctx, ListRunsOptions{View: "attention", Page: 1, PageSize: 10, ViewerUserID: viewer, CanViewAll: true})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := attention(1).Total; got != 0 {
		t.Fatalf("reviewed not-found run needs attention: %d", got)
	}
	unreviewed := attention(2)
	if unreviewed.Total != 1 || unreviewed.Runs[0].PendingMetadata != 1 || unreviewed.Runs[0].PendingFailedMetadata != 0 {
		t.Fatalf("another viewer's not-found run: %#v", unreviewed)
	}
	if _, err := db.ExecContext(ctx, `UPDATE work_metadata_sync_state SET status='failed'`); err != nil {
		t.Fatal(err)
	}
	if got := attention(1); got.Total != 1 || got.Runs[0].PendingFailedMetadata != 1 {
		t.Fatalf("review hid a retryable failure: %#v", got)
	}
	if _, err := db.ExecContext(ctx, `UPDATE work_metadata_sync_state SET status='unavailable',dismissed_at=CURRENT_TIMESTAMP`); err != nil {
		t.Fatal(err)
	}
	if got := attention(2).Total; got != 0 {
		t.Fatalf("dismissed not-found run needs attention: %d", got)
	}
}

// expectAttention compares the failure count of each run that needs attention.
func expectAttention(t *testing.T, store *Store, when string, want map[int64]int64) {
	t.Helper()
	page, err := store.ListRuns(context.Background(), ListRunsOptions{View: "attention", Page: 1, PageSize: 100, ViewerUserID: 1, CanViewAll: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]int64{}
	for _, run := range page.Runs {
		got[run.ID] = run.FailureCount
	}
	if !maps.Equal(got, want) || page.Total != int64(len(want)) || page.ViewTotals.Attention != int64(len(want)) {
		t.Fatalf("%s: attention = %v of %d, want %v", when, got, page.Total, want)
	}
}

// Repeated failures of one task need attention once, as the latest run with
// the length of the streak, and a success ends it. Runs whose sameness is not
// certain stay apart, and nothing hides a candidate that waits for review.
func TestAttentionKeepsTheLatestFailureOfEachTask(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type,input_json,finished_at) VALUES
   (1,'local_library_scan','Scan','failed','schedule','{"root":"example"}','2030-01-01 00:00:00'),
   (2,'local_library_scan','Scan','succeeded','schedule','{"root":"example"}','2030-01-02 00:00:00'),
   (3,'local_library_scan','Scan','partial','schedule','{"root":"example"}','2030-01-03 00:00:00'),
   (4,'local_library_scan','Scan','cancelled','manual','{"root":"example"}','2030-01-04 00:00:00'),
   (5,'local_library_scan','Scan','failed','manual','{"root":"example","requested_by_user_id":7}','2030-01-05 00:00:00'),
   (6,'local_library_scan','Scan','failed','manual','{"root":"another example"}','2030-01-05 00:00:00'),
   (7,'local_media_index','Files','failed','manual','{"root":"example"}','2030-01-05 00:00:00'),
   (8,'local_media_index','Files','failed','manual','{}','2030-01-05 00:00:00'),
   (9,'local_media_index','Files','failed','manual','{}','2030-01-06 00:00:00'),
   (10,'record_scan','Record','partial','manual','{"assets":true}','2030-01-05 00:00:00'),
   (11,'record_scan','Record','succeeded','manual','{"assets":true}','2030-01-06 00:00:00')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO workflow_candidate(workflow_run_id,candidate_type,status) VALUES(10,'example_review','pending')`); err != nil {
		t.Fatal(err)
	}
	store := NewStore(db)
	expectAttention(t, store, "two failures since the success", map[int64]int64{5: 2, 6: 1, 7: 1, 8: 1, 9: 1, 10: 1})
	if _, err := db.ExecContext(ctx, `INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type,input_json,finished_at) VALUES
   (12,'local_library_scan','Scan','succeeded','schedule','{"root":"example"}','2030-01-07 00:00:00')`); err != nil {
		t.Fatal(err)
	}
	expectAttention(t, store, "the task succeeded", map[int64]int64{6: 1, 7: 1, 8: 1, 9: 1, 10: 1})
	history, err := store.LoadRun(ctx, 5)
	if err != nil || history.Status != "failed" || history.FailureCount != 2 {
		t.Fatalf("a recovered failure in history = %q after %d failures: %v", history.Status, history.FailureCount, err)
	}
}

// A failed run over what changed or is missing recovers when a complete run of
// its target succeeds, and only then: not when the complete run fails, nor when
// another target's succeeds. A part that succeeds never recovers the whole.
func TestAttentionDropsAPartACompleteRunCovered(t *testing.T) {
	const (
		watched  = `{"root":"example","scan_depth":3,"scan_mode":"incremental","changed_paths":["a"],"directory_event_at":"2030-01-01 00:00:00","observed_directories":2}`
		scan     = `{"root":"example","scan_depth":3,"scan_mode":"full"}`
		fallback = `{"root":"example","scan_depth":3,"scan_mode":"full","full_fallback_reason":"watcher_recovery","directory_event_at":"2030-01-01 00:00:00","observed_directories":2}`
	)
	for _, tt := range []struct {
		name, code, part, complete, other string
	}{
		{"scan", "local_library_scan", watched, scan, `{"root":"another example","scan_depth":3,"scan_mode":"full"}`},
		{"index", "local_media_index", `{"mode":"incremental"}`, `{"mode":"full"}`, ""},
		{"metadata", "metadata_sync", `{"scope":"circle","circleId":"example","mode":"missing","remoteMetadataFallback":{"enabled":true}}`,
			`{"scope":"circle","circleId":"example","mode":"full","remoteMetadataFallback":{"enabled":false}}`, `{"scope":"circle","circleId":"another example","mode":"full"}`},
		{"catalog", "circle_catalog_sync", `{"definition_schema_version":1,"inputs":{"catalogRefresh":"incremental","circleId":"example","metadata":false},"requested_by_user_id":7}`,
			`{"definition_schema_version":1,"inputs":{"catalogRefresh":"full","circleId":"example","metadata":false},"requested_by_user_id":8}`,
			`{"definition_schema_version":1,"inputs":{"catalogRefresh":"full","circleId":"another example","metadata":false},"requested_by_user_id":7}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := openWorkflowTestDB(t)
			store := NewStore(db)
			end := func(id int64, status, input string) {
				t.Helper()
				if _, err := db.ExecContext(context.Background(), `INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type,input_json,finished_at)
					VALUES(?,?,'Example',?,'manual',?,'2030-01-01 00:00:00')`, id, tt.code, status, input); err != nil {
					t.Fatal(err)
				}
			}
			end(1, "failed", tt.part)
			end(2, "partial", tt.part)
			end(3, "failed", tt.complete)
			want := map[int64]int64{2: 2, 3: 1}
			if tt.other != "" {
				end(4, "succeeded", tt.other)
			}
			expectAttention(t, store, "the complete run failed", want)
			end(5, "succeeded", tt.part)
			expectAttention(t, store, "the part succeeded", map[int64]int64{3: 1})
			end(6, "failed", tt.part)
			end(7, "succeeded", tt.complete)
			expectAttention(t, store, "the complete run succeeded", map[int64]int64{})
			end(8, "failed", tt.part)
			expectAttention(t, store, "the part failed again", map[int64]int64{8: 1})
		})
	}

	db := openWorkflowTestDB(t)
	if _, err := db.ExecContext(context.Background(), `INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type,input_json,finished_at) VALUES
   (1,'local_library_scan','Scan','failed','filesystem_event',?,'2030-01-01 00:00:00'),
   (2,'local_library_scan','Scan','succeeded','manual',?,'2030-01-02 00:00:00'),
   (3,'creator_subscription_refresh','Refresh','failed','schedule','{}','2030-01-01 00:00:00'),
   (4,'creator_subscription_refresh','Refresh','failed','manual','{"requested_by_user_id":7}','2030-01-02 00:00:00'),
   (5,'database_backup','Back up','failed','schedule','{"kind":"scheduled"}','2030-01-01 00:00:00'),
   (6,'database_backup','Back up','failed','manual','{"requested_by_user_id":7,"kind":"manual"}','2030-01-02 00:00:00'),
   (12,'record_media_probe','Details','failed','schedule','{}','2030-01-01 00:00:00'),
   (13,'record_media_probe','Details','succeeded','manual','{"requested_by_user_id":7}','2030-01-02 00:00:00')`, fallback, scan); err != nil {
		t.Fatal(err)
	}
	expectAttention(t, NewStore(db), "a run queued for another reason", map[int64]int64{4: 2, 6: 2})

	// The scan depth is a setting, and inputs that differ only past the indexed
	// start of the key are two tasks.
	long := strings.Repeat("example/", 30)
	if _, err := db.ExecContext(context.Background(), `INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type,input_json,finished_at) VALUES
   (7,'local_library_scan','Scan','failed','schedule','{"root":"example","scan_depth":3,"scan_mode":"full"}','2030-01-03 00:00:00'),
   (8,'local_library_scan','Scan','succeeded','schedule','{"root":"example","scan_depth":4,"scan_mode":"full"}','2030-01-04 00:00:00'),
   (9,'remote_media_cache','Cache','failed','manual','{"path":"`+long+`a"}','2030-01-03 00:00:00'),
   (10,'remote_media_cache','Cache','failed','manual','{"path":"`+long+`a"}','2030-01-04 00:00:00'),
   (11,'remote_media_cache','Cache','succeeded','manual','{"path":"`+long+`b"}','2030-01-05 00:00:00')`); err != nil {
		t.Fatal(err)
	}
	expectAttention(t, NewStore(db), "inputs that differ in their depth or their end", map[int64]int64{4: 2, 6: 2, 10: 2})
}

// Dismissing every run ends what a review can end, for that viewer only, and
// says what is left.
func TestReviewRunsLeavesWhatStillNeedsAnAction(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO user_account(id,username,role) VALUES(1,'example_admin_a','admin'),(2,'example_admin_b','admin')`,
		`INSERT INTO workflow_run(id,workflow_code,display_name,status,trigger_type) VALUES
   (41,'local_library_scan','Example scan','failed','manual'),
   (42,'remote_work_fetch','Example Fetch','partial','manual'),
   (43,'metadata_sync','Example metadata','partial','manual'),
   (44,'local_library_scan','Example scan','failed','manual')`,
		`INSERT INTO workflow_candidate(workflow_run_id,candidate_type,status) VALUES(42,'example_review','pending')`,
		`INSERT INTO metadata_sync_attempt(id) VALUES(2)`,
		`INSERT INTO metadata_sync_attempt_run(attempt_id,workflow_run_id) VALUES(2,43)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO work(id,primary_code,title) VALUES(1,?,'Example work')`, testfixture.WorkCode(testfixture.PrefixRJ, 0)); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO metadata_sync_attempt_work(attempt_id,work_id,provider_id,component,status) SELECT 2,1,id,'metadata','failed' FROM metadata_provider WHERE code='dlsite'`,
		`INSERT INTO work_metadata_sync_state(work_id,provider_id,component,attempt_id,status) SELECT 1,id,'metadata',2,'failed' FROM metadata_provider WHERE code='dlsite'`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	store := NewStore(db)
	page := func(viewer int64) RunsPage {
		t.Helper()
		result, err := store.ListRuns(ctx, ListRunsOptions{View: "attention", Page: 1, PageSize: 10, ViewerUserID: viewer, CanViewAll: true})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := page(1); got.Total != 4 || got.Dismissible != 2 {
		t.Fatalf("%d of %d runs can be dismissed, want 2 of 4", got.Dismissible, got.Total)
	}
	named, err := store.ReviewRuns(ctx, ReviewOptions{ViewerUserID: 1, CanViewAll: true, RunIDs: []int64{41, 42}})
	if want := (ReviewResult{Reviewed: 1, Remaining: 3, RemainingCandidates: 1, RemainingMetadata: 1}); err != nil || named != want {
		t.Fatalf("dismissing two named runs = %+v, %v, want %+v", named, err, want)
	}
	all, err := store.ReviewRuns(ctx, ReviewOptions{ViewerUserID: 1, CanViewAll: true})
	if want := (ReviewResult{Reviewed: 1, Remaining: 2, RemainingCandidates: 1, RemainingMetadata: 1}); err != nil || all != want {
		t.Fatalf("dismissing the rest = %+v, %v, want %+v", all, err, want)
	}
	if got := page(1); got.Total != 2 || got.Dismissible != 0 {
		t.Fatalf("after dismissing, %d runs remain and %d can be dismissed", got.Total, got.Dismissible)
	}
	if got := page(2).Total; got != 4 {
		t.Fatalf("one viewer's dismissal left another %d of 4 runs", got)
	}
}
