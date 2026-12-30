package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

type watchListFixture struct {
	db     *sqlutil.DB
	server *Server
	dlsite *availabilityWatchDLsiteClient
	actor  account.User
}

// newWatchListFixture is a server whose watch, configured by an administrator,
// waits for the codes, with target ids counted from 1.
func newWatchListFixture(t *testing.T, server *Server, db *sqlutil.DB, codes ...string) watchListFixture {
	t.Helper()
	f := watchListFixture{
		db: db, server: server, dlsite: &availabilityWatchDLsiteClient{},
		actor: account.User{ID: 1, Role: "admin", Permissions: account.PermissionsForRole("admin")},
	}
	server.dlsiteClient = f.dlsite
	f.exec(t, `INSERT INTO user_account (id, username, role) VALUES (1, 'watch-admin', 'admin') ON CONFLICT(id) DO UPDATE SET role = 'admin'`)
	f.exec(t, `INSERT INTO availability_watch (id, configured_by_user_id) VALUES (1, 1)`)
	f.exec(t, `INSERT INTO app_setting (key, value_json) VALUES ('remote_request_delay_base_seconds', '0'), ('remote_request_delay_random_seconds', '0')
		ON CONFLICT(key) DO UPDATE SET value_json = '0'`)
	for index, code := range codes {
		f.exec(t, `INSERT INTO availability_watch_target (id, watch_id, work_code, state) VALUES (?, 1, ?, 'monitoring')`, index+1, code)
	}
	return f
}

func (f watchListFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// addDLTreeSource adds an enabled DLTree source whose mirror lists the codes.
func (f watchListFixture) addDLTreeSource(t *testing.T, id int64, codes ...string) {
	t.Helper()
	f.exec(t, `INSERT INTO file_source (id, code, display_name, source_type, enabled) VALUES (?, 'example_index', 'Example Index', 'dltree', 1)`, id)
	for _, code := range codes {
		f.exec(t, `INSERT INTO dltree_entry (file_source_id, code, changed_revision, synced_at) VALUES (?, ?, 1, '2026-01-01T00:00:00Z')`, id, code)
	}
}

func (f watchListFixture) addRemoteSource(t *testing.T, id int64, apiURL string) {
	t.Helper()
	f.exec(t, `INSERT INTO file_source (id, code, display_name, source_type, enabled) VALUES (?, 'example_remote_' || ?, 'Example Remote', 'kikoeru_compatible', 1)`, id, id)
	f.exec(t, `INSERT INTO file_source_endpoint (file_source_id, base_url, api_url) VALUES (?, ?, ?)`, id, apiURL, apiURL)
}

func (f watchListFixture) watchRuns(t *testing.T, status string) int {
	t.Helper()
	var runs int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM workflow_run WHERE workflow_code = 'availability_watch' AND status = ?`, status).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	return runs
}

// waitQueuedWatchRun waits for what follows a list update to queue its run.
func (f watchListFixture) waitQueuedWatchRun(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for f.watchRuns(t, "queued") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the updated list queued no check")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// runWatch runs queued jobs until one check of the watch has ended, and
// returns its summary.
func (f watchListFixture) runWatch(t *testing.T) availabilityWatchRunResult {
	t.Helper()
	var runID int64
	if err := f.db.QueryRow(`SELECT id FROM workflow_run WHERE workflow_code = 'availability_watch' AND status = 'queued' ORDER BY id LIMIT 1`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	var status, summary string
	for attempts := 0; attempts < 5; attempts++ {
		if err := f.server.runNextQueuedWorkflowJob(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := f.db.QueryRow(`SELECT status, summary_json FROM workflow_run WHERE id = ?`, runID).Scan(&status, &summary); err != nil {
			t.Fatal(err)
		}
		if status != "queued" {
			break
		}
	}
	var result availabilityWatchRunResult
	if err := json.Unmarshal([]byte(summary), &result); err != nil {
		t.Fatal(err)
	}
	result.Status = status
	return result
}

// check runs one check of the listed targets, or of the whole pool.
func (f watchListFixture) check(t *testing.T, targetIDs ...int64) availabilityWatchRunResult {
	t.Helper()
	if _, err := f.server.enqueueAvailabilityWatch(context.Background(), 1, workflowRunTrigger{Type: "manual", Reason: "test"}, targetIDs...); err != nil {
		t.Fatal(err)
	}
	return f.runWatch(t)
}

func (f watchListFixture) target(t *testing.T, code string) availabilityWatchTarget {
	t.Helper()
	view, err := f.server.loadAvailabilityWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range view.Targets {
		if target.WorkCode == code {
			return target
		}
	}
	t.Fatalf("no target %s", code)
	return availabilityWatchTarget{}
}

// describe states a target as the Watch view groups it.
func (f watchListFixture) describe(t *testing.T, code string) string {
	t.Helper()
	target := f.target(t, code)
	parts := []string{target.State}
	if target.LastError != "" {
		parts = append(parts, target.LastError)
		if target.LastErrorCode == "" {
			t.Errorf("target %s says %q without a code for the app to word", code, target.LastError)
		}
	}
	if target.AvailableSourceID != nil {
		var name string
		if err := f.db.QueryRow(`SELECT display_name FROM file_source WHERE id = ?`, *target.AvailableSourceID).Scan(&name); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, name, target.AvailableCode)
		if target.AvailableHasFiles {
			parts = append(parts, "files")
		}
	}
	return strings.Join(parts, " | ")
}

func (f watchListFixture) want(t *testing.T, want map[string]string) {
	t.Helper()
	for code, state := range want {
		if got := f.describe(t, code); got != state {
			t.Fatalf("%s = %q, want %q", code, got, state)
		}
	}
}

func TestDLTreeSyncMakesListedWatchTargetsAvailableWithoutAskingAnyone(t *testing.T) {
	t.Parallel()
	upstream := newFakeDLTreeServer(t)
	db := openMigratedTestDB(t)
	f := newWatchListFixture(t, NewServer(db, config.Config{}), db, "RJ00000001", "RJ00000005")
	f.addDLTreeSource(t, 9)
	f.exec(t, `INSERT INTO file_source_endpoint (file_source_id, base_url, api_url) VALUES (9, ?, ?)`, upstream.URL, upstream.URL)
	f.exec(t, `INSERT INTO file_source_credential (file_source_id, username, password) VALUES (9, '', 'synthetic-token')`)

	if _, err := f.server.syncDLTreeSource(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	result := f.runWatch(t)
	if result.Status != "succeeded" || result.TargetCount != 1 || strings.Join(result.NewlyAvailableCodes, ",") != "RJ00000001" {
		t.Fatalf("list check = %+v", result)
	}
	f.want(t, map[string]string{"RJ00000001": "ready | Example Index | RJ00000001", "RJ00000005": "monitoring"})
	if unlisted := f.target(t, "RJ00000005"); unlisted.LastCheckedAt != "" {
		t.Fatalf("a code the list lacks reads as checked at %s", unlisted.LastCheckedAt)
	}
	if len(f.dlsite.requests) != 0 {
		t.Fatalf("a list check asked DLsite for %v", f.dlsite.requests)
	}
	var works, notifications int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM work), (SELECT COUNT(*) FROM workflow_notification WHERE notification_type = 'availability_watch_ready')`).Scan(&works, &notifications); err != nil {
		t.Fatal(err)
	}
	if works != 0 || notifications != 1 {
		t.Fatalf("works = %d, notifications = %d", works, notifications)
	}

	// The source has no files, so there is nothing to track or fetch.
	fetch := httptest.NewRecorder()
	f.server.fetchAvailabilityWatchTargets(fetch, availabilityWatchAPIRequest(http.MethodPost, "/api/availability-watch/fetch", `{"targetIds":[1]}`, &f.actor))
	var queued availabilityWatchActionResult
	if err := json.NewDecoder(fetch.Body).Decode(&queued); err != nil {
		t.Fatal(err)
	}
	if fetch.Code != http.StatusAccepted || len(queued.Runs) != 0 || queued.Skipped != 1 {
		t.Fatalf("fetch status = %d, result = %+v", fetch.Code, queued)
	}

	// A sync that finds the server unchanged queues nothing.
	if _, err := f.server.syncDLTreeSource(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if runs := f.watchRuns(t, "queued"); runs != 0 {
		t.Fatalf("an unchanged list queued %d checks", runs)
	}
}

func TestAvailabilityWatchMovesAListedTargetToASourceWithFiles(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	f := newWatchListFixture(t, NewServer(db, config.Config{}), db, "RJ00000001", "RJ00000002", "RJ00000003")
	f.addDLTreeSource(t, 9, "RJ00000001", "RJ00000002")

	// Without a remote source, a code the list lacks waits; it did not fail.
	if result := f.check(t); result.Status != "succeeded" || len(result.NewlyAvailableCodes) != 2 {
		t.Fatalf("check of the list = %+v", result)
	}
	f.want(t, map[string]string{
		"RJ00000001": "ready | Example Index | RJ00000001",
		"RJ00000002": "ready | Example Index | RJ00000002",
		"RJ00000003": "monitoring",
	})

	// The work was reported when the list had it, so finding its files does
	// not report it again.
	f.addRemoteSource(t, 1, presenceRemote(t, true, "RJ00000001").URL)
	if result := f.check(t); result.Status != "succeeded" || result.Checked != 3 || len(result.NewlyAvailableCodes) != 0 {
		t.Fatalf("check with a remote source = %+v", result)
	}
	f.want(t, map[string]string{
		"RJ00000001": "ready | Example Remote | RJ00000001 | files",
		"RJ00000002": "ready | Example Index | RJ00000002",
		"RJ00000003": "monitoring",
	})

	// A target with files is settled; one its list dropped waits again.
	f.exec(t, `DELETE FROM dltree_entry WHERE code = 'RJ00000002'`)
	if result := f.check(t); result.Checked != 2 {
		t.Fatalf("check after the list dropped a code = %+v", result)
	}
	f.want(t, map[string]string{"RJ00000001": "ready | Example Remote | RJ00000001 | files", "RJ00000002": "monitoring"})
}

func TestOpenListIndexUpdateSettlesTargetsItsIncompleteIndexLeftOpen(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	server, db := newOpenListTestServer(t)
	f := newWatchListFixture(t, server, db, "RJ00000001", "RJ00000002", "RJ00000005")
	source := createOpenListSourceForTest(t, server, f.actor, upstream.URL)
	f.exec(t, `UPDATE file_source SET enabled = 1 WHERE id = ?`, source.ID)
	runSource, err := server.openListRunSource(mustRemoteSource(t, server, source.ID), sourceRequestCrawl)
	if err != nil {
		t.Fatal(err)
	}
	index := func(kind string) {
		t.Helper()
		if err := server.openListIndex.Start(context.Background(), runSource, openlist.RunRequest{Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}

	// The root listing holds the first work and leaves a folder unlisted, so
	// the index does not answer about the others.
	index(openlist.RunRoot)
	f.waitQueuedWatchRun(t)
	f.runWatch(t)
	f.want(t, map[string]string{"RJ00000001": "ready | Example OpenList | RJ00000001 | files", "RJ00000002": "monitoring"})
	if result := f.check(t); result.Status != "partial" || len(result.Failures) != 2 {
		t.Fatalf("check of an incomplete index = %+v", result)
	}
	f.want(t, map[string]string{"RJ00000002": "error | Source index is incomplete", "RJ00000005": "error | Source index is incomplete"})

	// A list updated while a check is active is looked up once it ends.
	if _, err := server.enqueueAvailabilityWatch(context.Background(), 1, workflowRunTrigger{Type: "manual", Reason: "test"}, 3); err != nil {
		t.Fatal(err)
	}
	index(openlist.RunContinue)
	waitOpenListIndexIdle(t, server, source.ID)
	deadline := time.Now().Add(10 * time.Second)
	for {
		summary, err := server.openListIndex.Summary(context.Background(), runSource.Scope)
		if err != nil {
			t.Fatal(err)
		}
		if !summary.Running && !summary.FollowUp {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the index run did not settle")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if runs := f.watchRuns(t, "queued"); runs != 1 {
		t.Fatalf("%d checks queued beside the active one", runs-1)
	}
	f.runWatch(t)
	f.want(t, map[string]string{"RJ00000002": "error | Source index is incomplete", "RJ00000005": "monitoring"})
	if result := f.runWatch(t); result.TargetCount != 1 || strings.Join(result.NewlyAvailableCodes, ",") != "RJ00000002" {
		t.Fatalf("check of the completed index = %+v", result)
	}
	f.want(t, map[string]string{"RJ00000002": "ready | Example OpenList | RJ00000002 | files"})
}

func TestAvailabilityWatchKeepsToItsConfiguredSource(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	f := newWatchListFixture(t, NewServer(db, config.Config{}), db, "RJ00000001")
	f.addRemoteSource(t, 1, presenceRemote(t, true).URL)
	f.addDLTreeSource(t, 9, "RJ00000001")
	save := func(sourceID string) {
		t.Helper()
		recorder := httptest.NewRecorder()
		f.server.updateAvailabilityWatch(recorder, availabilityWatchAPIRequest(http.MethodPut, "/api/availability-watch", `{"sourceId":`+sourceID+`}`, &f.actor))
		var view availabilityWatchView
		if err := json.NewDecoder(recorder.Body).Decode(&view); err != nil || recorder.Code != http.StatusOK {
			t.Fatalf("save source %s = %d, %v", sourceID, recorder.Code, err)
		}
		if len(view.IndexSources) != 1 || view.IndexSources[0].ID != 9 || view.IndexSources[0].DisplayName != "Example Index" {
			t.Fatalf("index sources = %+v", view.IndexSources)
		}
	}

	save("1")
	f.server.checkAvailabilityWatchList(context.Background(), 9)
	if runs := f.watchRuns(t, "queued"); runs != 0 {
		t.Fatalf("another source's list queued %d checks", runs)
	}
	f.check(t)
	f.want(t, map[string]string{"RJ00000001": "monitoring"})

	save("9")
	f.check(t)
	f.want(t, map[string]string{"RJ00000001": "ready | Example Index | RJ00000001"})
}

// A source that is down did not say whether it has a work, so the answer of a
// healthy one settles only what it offers itself.
func TestAvailabilityWatchFailsTargetsADownSourceLeftOpen(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	f := newWatchListFixture(t, NewServer(db, config.Config{}), db, "RJ00000001", "RJ00000002", "RJ00000003")
	f.addRemoteSource(t, 1, presenceRemote(t, true, "RJ00000001").URL)
	f.addRemoteSource(t, 2, presenceRemote(t, false).URL)
	f.addDLTreeSource(t, 9, "RJ00000002")

	result := f.check(t)
	if result.Status != "partial" || strings.Join(result.Failures, ",") != "RJ00000003: a remote source is unavailable" {
		t.Fatalf("check with a source down = %+v", result)
	}
	var cause string
	if err := db.QueryRow(`SELECT failure_code FROM workflow_run ORDER BY id DESC LIMIT 1`).Scan(&cause); err != nil || cause != string(workflow.FailureSourceError) {
		t.Fatalf("reason the check left targets open = %q, %v", cause, err)
	}
	f.want(t, map[string]string{
		"RJ00000001": "ready | Example Remote | RJ00000001 | files",
		"RJ00000002": "ready | Example Index | RJ00000002",
		"RJ00000003": "error | Remote source is unavailable",
	})

	// A watch set to the healthy source has its answer.
	f.exec(t, `UPDATE availability_watch SET source_id = 1 WHERE id = 1`)
	if result := f.check(t, 3); result.Status != "succeeded" || result.Checked != 1 {
		t.Fatalf("check of the healthy source alone = %+v", result)
	}
	f.want(t, map[string]string{"RJ00000003": "monitoring"})
}

func mustRemoteSource(t *testing.T, server *Server, id int64) remoteSourceForUse {
	t.Helper()
	source, err := server.loadRemoteSourceForUse(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return source
}
