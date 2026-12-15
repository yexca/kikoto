package httpapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storagepool"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func writeFetchTestFile(t *testing.T, root string, relative string, content string) {
	t.Helper()
	absolute := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(absolute, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fetchTestDirectoryFiles(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func execFetchTestStatements(t *testing.T, db *sqlutil.DB, statements ...string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

// newFetchPublishFixture prepares a Fetch that adds track.mp3 from cache to a
// target root that already holds earlier.mp3.
func newFetchPublishFixture(t *testing.T) (*Server, *sqlutil.DB, remoteWorkSavePlan) {
	t.Helper()
	ctx := context.Background()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), CacheRoot: t.TempDir()})
	code := testfixture.WorkCode(testfixture.PrefixRJ, 1)
	root := "Library/" + code
	execFetchTestStatements(t, db,
		`INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_remote', 'Example Remote', 'kikoeru'), (2, 'example_local', 'Example Local', 'local_folder')`,
		fmt.Sprintf(`INSERT INTO work (id, primary_code, title) VALUES (1, '%s', 'Example Work')`, code),
		`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type) VALUES (1, 'remote_work_fetch', 'Example Fetch', 'running', 'manual')`,
		`INSERT INTO workflow_job (id, workflow_run_id, worker_type, status) VALUES (1, 1, 'remote_work_fetch', 'running')`,
	)
	writeFetchTestFile(t, server.cfg.DataRoot, root+"/earlier.mp3", "earlier")
	cachePath := "remote/" + code + "/track.mp3"
	writeFetchTestFile(t, server.cfg.CacheRoot, cachePath, "track")
	size := int64(len("track"))
	plan := remoteWorkSavePlan{
		SourceID: 1, PrimaryCode: code, SaveRoot: root,
		Items: []remoteWorkSavePlanItem{{
			ItemKey: "remote:track.mp3", Path: "track.mp3", Kind: "audio", SizeBytes: &size,
			SourceKind: "remote", Action: "cache_hit", CachePath: cachePath,
			TargetPath: root + "/track.mp3", OriginalTargetPath: root + "/track.mp3",
			Resolution: "auto", RemoteSourceID: 1, SourcePath: "https://source.example.invalid/track.mp3",
		}},
	}
	plan.Summary = summarizeRemoteSavePlan(plan.Items)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := createRemoteFetchManifest(ctx, tx, 1, 1, "synthetic-request", 1, 1, 2, plan); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return server, db, plan
}

func TestStageAndPublishRetryAfterLostPublishedStateKeepsExistingFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, db, plan := newFetchPublishFixture(t)
	// Both publication renames succeed, then the state write fails.
	execFetchTestStatements(t, db, `
		CREATE TRIGGER fail_fetch_published BEFORE UPDATE OF state ON remote_fetch_manifest
		WHEN NEW.state = 'published'
		BEGIN SELECT RAISE(ABORT, 'database is locked'); END`)
	manifest, err := server.loadRemoteFetchManifest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.stageAndPublishRemoteFetch(ctx, manifest, plan); err == nil {
		t.Fatal("first publication unexpectedly recorded its state")
	}
	execFetchTestStatements(t, db, `DROP TRIGGER fail_fetch_published`)

	manifest, err = server.loadRemoteFetchManifest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	promoted, err := server.stageAndPublishRemoteFetch(ctx, manifest, plan)
	if err != nil || promoted != 1 {
		t.Fatalf("retry promoted=%d error=%v", promoted, err)
	}
	targetRoot := filepath.Join(server.cfg.DataRoot, filepath.FromSlash(plan.SaveRoot))
	if files := fetchTestDirectoryFiles(t, targetRoot); strings.Join(files, ",") != "earlier.mp3,track.mp3" {
		t.Fatalf("target files = %v", files)
	}
	manifest, err = server.loadRemoteFetchManifest(ctx, 1)
	if err != nil || manifest.State != "published" {
		t.Fatalf("manifest state=%q error=%v", manifest.State, err)
	}
	// The Fetch added a file and replaced none, so nothing was backed up.
	backupRoot := filepath.Join(server.cfg.DataRoot, filepath.FromSlash(manifest.BackupRoot))
	if _, err := os.Stat(filepath.Join(backupRoot, "earlier.mp3")); !os.IsNotExist(err) {
		t.Fatalf("an unselected file was backed up: %v", err)
	}
}

func TestPublishRemoteFetchRefusesToReplaceExistingBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, _, plan := newFetchPublishFixture(t)
	manifest, err := server.loadRemoteFetchManifest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	// An earlier attempt replaced track.mp3; its backup is the only copy of
	// the original.
	writeFetchTestFile(t, server.cfg.DataRoot, plan.SaveRoot+"/track.mp3", "earlier attempt")
	writeFetchTestFile(t, server.cfg.DataRoot, manifest.BackupRoot+"/track.mp3", "original")

	if _, err := server.stageAndPublishRemoteFetch(ctx, manifest, plan); !errors.Is(err, errRemoteFetchBackupPending) {
		t.Fatalf("publish error = %v, want pending backup refusal", err)
	}
	backupRoot := filepath.Join(server.cfg.DataRoot, filepath.FromSlash(manifest.BackupRoot))
	assertFetchTestFile(t, filepath.Join(backupRoot, "track.mp3"), "original")
	targetRoot := filepath.Join(server.cfg.DataRoot, filepath.FromSlash(plan.SaveRoot))
	assertFetchTestFile(t, filepath.Join(targetRoot, "track.mp3"), "earlier attempt")
	assertFetchTestFile(t, filepath.Join(targetRoot, "earlier.mp3"), "earlier")
}

// seedPublishedFetch records a Fetch whose files are published but whose
// registration was interrupted. withRemoteStream selects whether the
// remote_stream row survived; without it, the local location written before
// the interruption is the only remaining link to the media item.
func seedPublishedFetch(t *testing.T, server *Server, db *sqlutil.DB, index int, withRemoteStream bool) remoteWorkSavePlan {
	t.Helper()
	ctx := context.Background()
	id := int64(index + 1)
	code := testfixture.WorkCode(testfixture.PrefixRJ, index)
	root := "Library/" + code
	targetPath := root + "/track.mp3"
	execFetchTestStatements(t, db,
		fmt.Sprintf(`INSERT INTO work (id, primary_code, title) VALUES (%d, '%s', 'Example Work')`, id, code),
		fmt.Sprintf(`INSERT INTO media_item (id, work_id, kind, title) VALUES (%d, %d, 'audio', 'Track')`, id, id),
		fmt.Sprintf(`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type, finished_at) VALUES (%d, 'remote_work_fetch', 'Example Fetch', 'failed', 'manual', CURRENT_TIMESTAMP)`, id),
		fmt.Sprintf(`INSERT INTO workflow_job (id, workflow_run_id, worker_type, status) VALUES (%d, %d, 'remote_work_fetch', 'failed')`, id, id),
	)
	if withRemoteStream {
		execFetchTestStatements(t, db, fmt.Sprintf(`INSERT INTO media_file_location (media_item_id, file_source_id, location_type, path, availability) VALUES (%d, 1, 'remote_stream', 'track.mp3', 'available')`, id))
	} else {
		execFetchTestStatements(t, db, fmt.Sprintf(`INSERT INTO media_file_location (media_item_id, file_source_id, location_type, path, availability) VALUES (%d, 2, 'local', '%s', 'available')`, id, targetPath))
	}
	writeFetchTestFile(t, server.cfg.DataRoot, targetPath, "track")
	size := int64(len("track"))
	plan := remoteWorkSavePlan{
		SourceID: 1, PrimaryCode: code, SaveRoot: root,
		Items: []remoteWorkSavePlanItem{{
			ItemKey: "remote:track.mp3", Path: "track.mp3", Kind: "audio", SizeBytes: &size,
			SourceKind: "remote", Action: "cache_hit", CachePath: "remote/" + code + "/track.mp3",
			TargetPath: targetPath, OriginalTargetPath: targetPath, Resolution: "auto", RemoteSourceID: 1,
		}},
	}
	plan.Summary = summarizeRemoteSavePlan(plan.Items)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	manifestID, err := createRemoteFetchManifest(ctx, tx, id, id, "synthetic-request", id, 1, 2, plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE remote_fetch_manifest SET state = 'published' WHERE id = ?`, manifestID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return plan
}

func newFetchRecoveryServer(t *testing.T) (*Server, *sqlutil.DB) {
	t.Helper()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), CacheRoot: t.TempDir()})
	execFetchTestStatements(t, db, `INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_remote', 'Example Remote', 'kikoeru'), (2, 'example_local', 'Example Local', 'local_folder')`)
	return server, db
}

func TestRecoverInterruptedWorkflowsCompletesPublishedFetch(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name             string
		withRemoteStream bool
	}{
		{name: "remote stream retained", withRemoteStream: true},
		{name: "remote stream already retired", withRemoteStream: false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server, db := newFetchRecoveryServer(t)
			plan := seedPublishedFetch(t, server, db, 0, scenario.withRemoteStream)
			if err := server.RecoverInterruptedWorkflows(context.Background()); err != nil {
				t.Fatal(err)
			}
			var manifestState, runStatus string
			if err := db.QueryRow(`SELECT manifest.state, run.status FROM remote_fetch_manifest AS manifest INNER JOIN workflow_run AS run ON run.id = manifest.workflow_run_id WHERE run.id = 1`).Scan(&manifestState, &runStatus); err != nil {
				t.Fatal(err)
			}
			if manifestState != "completed" || runStatus != "succeeded" {
				t.Fatalf("manifest=%q run=%q", manifestState, runStatus)
			}
			var localLocations, remoteStreams int
			if err := db.QueryRow(`SELECT COUNT(*) FROM media_file_location WHERE media_item_id = 1 AND file_source_id = 2 AND location_type = 'local' AND path = ? AND availability = 'available'`, plan.Items[0].TargetPath).Scan(&localLocations); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM media_file_location WHERE media_item_id = 1 AND location_type = 'remote_stream'`).Scan(&remoteStreams); err != nil {
				t.Fatal(err)
			}
			if localLocations != 1 || remoteStreams != 0 {
				t.Fatalf("local locations=%d remote streams=%d", localLocations, remoteStreams)
			}
		})
	}
}

func TestRecoverInterruptedWorkflowsContinuesPastUnrecoverableFetch(t *testing.T) {
	t.Parallel()
	server, db := newFetchRecoveryServer(t)
	seedPublishedFetch(t, server, db, 0, true)
	seedPublishedFetch(t, server, db, 1, true)
	// The first Fetch lost its published target; recovery cannot register it.
	if err := os.RemoveAll(filepath.Join(server.cfg.DataRoot, "Library", testfixture.WorkCode(testfixture.PrefixRJ, 0))); err != nil {
		t.Fatal(err)
	}

	if err := server.RecoverInterruptedWorkflows(context.Background()); err != nil {
		t.Fatalf("startup recovery stopped at one Fetch: %v", err)
	}
	states := map[int64]string{}
	rows, err := db.Query(`SELECT workflow_run_id, state FROM remote_fetch_manifest`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var runID int64
		var state string
		if err := rows.Scan(&runID, &state); err != nil {
			t.Fatal(err)
		}
		states[runID] = state
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if states[1] != "published" || states[2] != "completed" {
		t.Fatalf("manifest states = %v", states)
	}
	var message string
	if err := db.QueryRow(`SELECT message FROM workflow_event WHERE workflow_run_id = 1 AND event_type = 'fetch.recovery_failed'`).Scan(&message); err != nil {
		t.Fatalf("recovery failure event: %v", err)
	}
	if strings.Contains(message, server.cfg.DataRoot) {
		t.Fatalf("recovery event exposes a local path: %q", message)
	}
}

// interruptFetchPublication leaves the fixture's Fetch as a crash between the
// two renames that replace track.mp3 leaves it: the old file moved to the
// backup, the staged file not yet moved into its place. earlier.mp3, which the
// Fetch does not write, stays in the target throughout.
func interruptFetchPublication(t *testing.T, server *Server, db *sqlutil.DB) remoteFetchPublishPaths {
	t.Helper()
	manifest, err := server.loadRemoteFetchManifest(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := server.remoteFetchPublishPaths(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFetchTestFile(t, paths.stageRoot, "track.mp3", "track")
	writeFetchTestFile(t, paths.backupRoot, "track.mp3", "older")
	execFetchTestStatements(t, db, `UPDATE remote_fetch_manifest SET state = 'publishing' WHERE id = 1`)
	return paths
}

// On an offline pool the staged, target, and backup roots all look absent.
// Startup recovery waits for the pool instead of reading that as a fact, and
// finishes the publication once the pool is back.
func TestFetchRecoveryWaitsForAnOfflinePool(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, db, _ := newFetchPublishFixture(t)
	if err := server.saveSettingValue(ctx, settingLibraryMode, storagepool.ModePools); err != nil {
		t.Fatal(err)
	}
	if err := server.saveSettingValue(ctx, settingStoragePools, []storagepool.Pool{{Path: "Library", ID: "synthetic-pool"}}); err != nil {
		t.Fatal(err)
	}
	paths := interruptFetchPublication(t, server, db)

	// The pool has no marker, so it is offline.
	if err := server.RecoverInterruptedWorkflows(ctx); err != nil {
		t.Fatalf("startup recovery with an offline pool: %v", err)
	}
	manifest, err := server.loadRemoteFetchManifest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.State != "publishing" {
		t.Fatalf("manifest state with the pool offline = %q, want publishing", manifest.State)
	}
	var failures int
	if err := db.QueryRow(`SELECT COUNT(*) FROM workflow_event WHERE workflow_run_id = 1 AND event_type = 'fetch.recovery_failed'`).Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if failures != 0 {
		t.Fatal("waiting for an offline pool was recorded as a recovery failure")
	}

	if err := storagepool.WriteMarker(filepath.Join(server.cfg.DataRoot, "Library"), "synthetic-pool"); err != nil {
		t.Fatal(err)
	}
	if manifest, err = server.settleInterruptedRemoteFetchPublication(ctx, manifest); err != nil {
		t.Fatalf("recovery with the pool back: %v", err)
	}
	if manifest.State != "published" {
		t.Fatalf("manifest state with the pool back = %q, want published", manifest.State)
	}
	assertFetchTestFile(t, filepath.Join(paths.targetRoot, "track.mp3"), "track")
	assertFetchTestFile(t, filepath.Join(paths.targetRoot, "earlier.mp3"), "earlier")
}

// A retried Fetch that finishes an interrupted publication places files in a
// library folder, so it waits while a scan, folder edit, or cleanup holds the
// library folders, as a first publication does.
func TestFetchRecoveryWaitsForTheLibraryFolders(t *testing.T) {
	t.Parallel()
	server, db, _ := newFetchPublishFixture(t)
	paths := interruptFetchPublication(t, server, db)
	manifest, err := server.loadRemoteFetchManifest(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}

	server.mediaCleanupMu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	settled := make(chan error, 1)
	go func() {
		_, err := server.settleInterruptedRemoteFetchPublication(ctx, manifest)
		settled <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(paths.targetRoot, "track.mp3")); !os.IsNotExist(err) {
		t.Fatalf("recovery placed a file while the library folders were held: %v", err)
	}
	cancel()
	select {
	case err := <-settled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled recovery = %v, want context.Canceled", err)
		}
	case <-time.After(testHangTimeout):
		t.Fatal("recovery waiting for the library folders ignored cancellation")
	}
	server.mediaCleanupMu.Unlock()

	if manifest, err = server.settleInterruptedRemoteFetchPublication(context.Background(), manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.State != "published" {
		t.Fatalf("manifest state = %q, want published", manifest.State)
	}
	assertFetchTestFile(t, filepath.Join(paths.targetRoot, "track.mp3"), "track")
	// The folders are free again once the recovery that took them returns.
	if !server.mediaCleanupMu.TryLock() {
		t.Fatal("recovery kept the library folders")
	}
	server.mediaCleanupMu.Unlock()
}

// Recovery decides from which roots exist. A link the user keeps in the
// published folder does not change that decision.
func TestFetchRecoverySettlesAPublishedTargetHoldingALink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, db, _ := newFetchPublishFixture(t)
	paths := interruptFetchPublication(t, server, db)
	if err := os.Rename(filepath.Join(paths.stageRoot, "track.mp3"), filepath.Join(paths.targetRoot, "track.mp3")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("earlier.mp3", filepath.Join(paths.targetRoot, "shortcut.mp3")); err != nil {
		t.Skipf("file links unavailable: %v", err)
	}
	manifest, err := server.loadRemoteFetchManifest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if manifest, err = server.settleInterruptedRemoteFetchPublication(ctx, manifest); err != nil {
		t.Fatalf("recovery of a published target holding a link: %v", err)
	}
	if manifest.State != "published" {
		t.Fatalf("manifest state = %q, want published", manifest.State)
	}
}

// A user's file named like a temporary copy of one of the Fetch's files is
// kept.
func TestFetchKeepsAUserFileNamedLikeATemporaryCopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, _, plan := newFetchPublishFixture(t)
	target := filepath.Join(server.cfg.DataRoot, filepath.FromSlash(plan.SaveRoot))
	writeFetchTestFile(t, target, "track.mp3", "older")
	writeFetchTestFile(t, target, "track.mp3.tmp", "user")
	manifest, err := server.loadRemoteFetchManifest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.stageAndPublishRemoteFetch(ctx, manifest, plan); err != nil {
		t.Fatal(err)
	}
	assertFetchTestFile(t, filepath.Join(target, "track.mp3"), "track")
	assertFetchTestFile(t, filepath.Join(target, "track.mp3.tmp"), "user")
	if got := fetchTestDirectoryFiles(t, target); strings.Join(got, ",") != "earlier.mp3,track.mp3,track.mp3.tmp" {
		t.Fatalf("published files = %v", got)
	}
}
