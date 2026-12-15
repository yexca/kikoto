package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/localfs"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storagepool"
)

// The trigger tests stay serial: they count runs after short real settle
// delays, which parallel load can stretch.

type fakeFilesystemWatcher struct {
	changes     chan localfs.DirectoryChange
	invalidated chan struct{}
	errors      chan error
	count       int
	closed      atomic.Bool
}

func newFakeFilesystemWatcher(count int) *fakeFilesystemWatcher {
	return &fakeFilesystemWatcher{
		changes:     make(chan localfs.DirectoryChange, 16),
		invalidated: make(chan struct{}, 1),
		errors:      make(chan error, 4),
		count:       count,
	}
}

func (w *fakeFilesystemWatcher) Changes() <-chan localfs.DirectoryChange { return w.changes }
func (w *fakeFilesystemWatcher) Invalidated() <-chan struct{}            { return w.invalidated }
func (w *fakeFilesystemWatcher) Errors() <-chan error                    { return w.errors }
func (w *fakeFilesystemWatcher) WatchedDirectoryCount() int              { return w.count }
func (w *fakeFilesystemWatcher) Close() error                            { w.closed.Store(true); return nil }

// fakeWatcherFactory records the watchers the coordinator builds and the
// configuration it builds each with.
type fakeWatcherFactory struct {
	mu       sync.Mutex
	watchers []*fakeFilesystemWatcher
	configs  []filesystemWatcherConfig
}

func (factory *fakeWatcherFactory) newWatcher(_ string, config filesystemWatcherConfig) (filesystemWatcher, error) {
	factory.mu.Lock()
	defer factory.mu.Unlock()
	watcher := newFakeFilesystemWatcher(3)
	factory.watchers = append(factory.watchers, watcher)
	factory.configs = append(factory.configs, config)
	return watcher, nil
}

func (factory *fakeWatcherFactory) built() ([]*fakeFilesystemWatcher, []filesystemWatcherConfig) {
	factory.mu.Lock()
	defer factory.mu.Unlock()
	return slices.Clone(factory.watchers), slices.Clone(factory.configs)
}

func startFilesystemTriggerCoordinator(t *testing.T, server *Server, factory *fakeWatcherFactory) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.coordinateFilesystemTrigger(ctx, filesystemTriggerRuntime{
			newWatcher: factory.newWatcher, settleDelay: 20 * time.Millisecond, retryDelay: 20 * time.Millisecond,
			poolCheckInterval: 20 * time.Millisecond, idleCheckInterval: time.Hour,
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("filesystem trigger coordinator did not stop")
		}
	})
}

func setFilesystemTriggerEnabled(t *testing.T, server *Server, enabled bool) {
	t.Helper()
	if _, err := server.db.Exec("UPDATE workflow_trigger SET enabled = ? WHERE trigger_type = 'filesystem_event'", enabled); err != nil {
		t.Fatal(err)
	}
	server.notifyFilesystemTriggerConfigChanged()
}

func watchedDirectoryCount(server *Server) int {
	var count int
	if err := server.db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count); err != nil {
		return -1
	}
	return count
}

// The watcher, its registration walk of the library, and its watches exist
// only while the folder trigger is on.
func TestFilesystemTriggerCoordinatorWatchesOnlyWhileEnabled(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	if _, err := db.Exec("UPDATE workflow_trigger SET enabled = 0, last_error_message = ? WHERE trigger_type = 'filesystem_event'", filesystemTriggerErrorPrefix+"watch limit reached"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE filesystem_trigger_state SET watched_directory_count = 9"); err != nil {
		t.Fatal(err)
	}
	factory := &fakeWatcherFactory{}
	startFilesystemTriggerCoordinator(t, server, factory)
	waitForFilesystemCondition(t, func() bool { return watchedDirectoryCount(server) == 0 }, "switched-off watcher still reports watched folders")
	waitForFilesystemTriggerError(t, db, "")
	if watchers, _ := factory.built(); len(watchers) != 0 {
		t.Fatalf("switched-off trigger built %d watchers", len(watchers))
	}

	setFilesystemTriggerEnabled(t, server, true)
	waitForFilesystemCondition(t, func() bool { return watchedDirectoryCount(server) == 3 }, "switched-on trigger did not start a watcher")
	time.Sleep(60 * time.Millisecond)
	assertFilesystemRunCount(t, db, 0)

	setFilesystemTriggerEnabled(t, server, false)
	waitForFilesystemCondition(t, func() bool {
		watchers, _ := factory.built()
		return len(watchers) == 1 && watchers[0].closed.Load() && watchedDirectoryCount(server) == 0
	}, "switching the trigger off did not close its watcher")
	time.Sleep(60 * time.Millisecond)
	if watchers, _ := factory.built(); len(watchers) != 1 {
		t.Fatalf("switched-off trigger built %d watchers, want the first only", len(watchers))
	}
}

// In pool mode the watcher leaves out an offline pool, as a scan does, and is
// rebuilt once the pool is mounted, without scanning it.
func TestFilesystemWatcherLeavesOutOfflinePoolsUntilTheyComeBack(t *testing.T) {
	db := openMigratedTestDB(t)
	dataRoot := t.TempDir()
	pools := []storagepool.Pool{{Path: "disk1", ID: "pool-disk1"}, {Path: "disk2", ID: "pool-disk2"}}
	for _, pool := range pools {
		if err := os.MkdirAll(filepath.Join(dataRoot, pool.Path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := storagepool.WriteMarker(filepath.Join(dataRoot, "disk1"), "pool-disk1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE app_setting SET value_json = '"pools"' WHERE key = 'library_mode'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO app_setting (key, value_json) VALUES ('storage_pools', ?)", mustJSON(pools)); err != nil {
		t.Fatal(err)
	}
	server := NewServer(db, config.Config{DataRoot: dataRoot, LocalScanDepth: 2})
	factory := &fakeWatcherFactory{}
	startFilesystemTriggerCoordinator(t, server, factory)
	waitForFilesystemCondition(t, func() bool { watchers, _ := factory.built(); return len(watchers) == 1 }, "watcher did not start")
	_, configs := factory.built()
	if !slices.Equal(configs[0].OfflinePools, []string{"disk2"}) || !slices.Contains(configs[0].ExcludedRoots, filepath.Join(dataRoot, "disk2")) {
		t.Fatalf("first watcher config = %+v, want disk2 left out", configs[0])
	}

	if err := storagepool.WriteMarker(filepath.Join(dataRoot, "disk2"), "pool-disk2"); err != nil {
		t.Fatal(err)
	}
	waitForFilesystemCondition(t, func() bool { watchers, _ := factory.built(); return len(watchers) == 2 }, "mounted pool did not rebuild the watcher")
	watchers, configs := factory.built()
	if !watchers[0].closed.Load() || len(configs[1].OfflinePools) != 0 || slices.Contains(configs[1].ExcludedRoots, filepath.Join(dataRoot, "disk2")) {
		t.Fatalf("rebuilt watcher config = %+v, want every pool watched", configs[1])
	}
	time.Sleep(60 * time.Millisecond)
	assertFilesystemRunCount(t, db, 0)
}

func TestFilesystemTriggerQueuesDebouncedDirectoryEvent(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 3})
	watcher := newFakeFilesystemWatcher(7)
	startFilesystemWatcherSession(t, server, watcher, 20*time.Millisecond, 20*time.Millisecond)

	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "track.flac")}
	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "track.flac")}
	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "cover.jpg")}
	waitForFilesystemRunCount(t, db, 1)
	time.Sleep(60 * time.Millisecond)
	assertFilesystemRunCount(t, db, 1)

	var triggerType, triggerReason, inputJSON string
	if err := db.QueryRow("SELECT trigger_type, trigger_reason, input_json FROM workflow_run WHERE trigger_type = 'filesystem_event'").Scan(&triggerType, &triggerReason, &inputJSON); err != nil {
		t.Fatal(err)
	}
	if triggerType != "filesystem_event" || triggerReason != "data_directories_changed" || !strings.Contains(inputJSON, `"directory_event_at"`) || !strings.Contains(inputJSON, `"observed_directories":7`) || !strings.Contains(inputJSON, `"scan_mode":"incremental"`) || !strings.Contains(inputJSON, `"changed_paths":["RJ00000000/cover.jpg","RJ00000000/track.flac"]`) {
		t.Fatalf("filesystem run = type %q reason %q input %s", triggerType, triggerReason, inputJSON)
	}
}

func TestFilesystemTriggerConfiguredFullOmitsChangedPathBatch(t *testing.T) {
	db := openMigratedTestDB(t)
	if _, err := db.Exec(`UPDATE workflow_trigger SET config_json = '{"scanMode":"full"}' WHERE trigger_type = 'filesystem_event'`); err != nil {
		t.Fatal(err)
	}
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 3})
	watcher := newFakeFilesystemWatcher(4)
	startFilesystemWatcherSession(t, server, watcher, 20*time.Millisecond, 20*time.Millisecond)
	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000029", "track.flac")}
	waitForFilesystemRunCount(t, db, 1)

	var inputJSON string
	if err := db.QueryRow("SELECT input_json FROM workflow_run WHERE trigger_type = 'filesystem_event'").Scan(&inputJSON); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(inputJSON, `"scan_mode":"full"`) || strings.Contains(inputJSON, `"changed_paths"`) {
		t.Fatalf("configured full input = %s", inputJSON)
	}
}

func TestFilesystemTriggerSettleDelayRestartsAfterLaterChange(t *testing.T) {
	// Exercise the real event-settling timer in virtual time. Database dispatch
	// and native watcher integration are covered separately.
	synctest.Test(t, func(t *testing.T) {
		session := filesystemWatcherSession{}
		defer session.stopTimer()
		first := filepath.Join("RJ00000025", "first.flac")
		second := filepath.Join("RJ00000025", "second.flac")
		session.scheduleEvent(localfs.DirectoryChange{Path: first}, filesystemTriggerSettleDelay)
		time.Sleep(4 * time.Second)
		session.scheduleEvent(localfs.DirectoryChange{Path: second}, filesystemTriggerSettleDelay)
		time.Sleep(5*time.Second - time.Nanosecond)
		select {
		case <-session.timerC:
			t.Fatal("scan became eligible before five quiet seconds after the last event")
		default:
		}
		time.Sleep(time.Nanosecond)
		select {
		case <-session.timerC:
		default:
			t.Fatal("scan did not become eligible after five quiet seconds")
		}
		if !session.pending || len(session.changedPaths) != 2 {
			t.Fatalf("settled batch lost an event: pending=%t paths=%v", session.pending, session.changedPaths)
		}
	})
}

func TestFilesystemTriggerCoalescesChangeDuringActiveRun(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 3})
	watcher := newFakeFilesystemWatcher(3)
	startFilesystemWatcherSession(t, server, watcher, 15*time.Millisecond, 15*time.Millisecond)

	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "track.flac")}
	waitForFilesystemRunCount(t, db, 1)
	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "cover.jpg")}
	time.Sleep(40 * time.Millisecond)
	assertFilesystemRunCount(t, db, 1)
	if _, err := db.Exec("UPDATE workflow_run SET status = 'succeeded', finished_at = CURRENT_TIMESTAMP WHERE trigger_type = 'filesystem_event'"); err != nil {
		t.Fatal(err)
	}
	waitForFilesystemRunCount(t, db, 2)
	time.Sleep(40 * time.Millisecond)
	assertFilesystemRunCount(t, db, 2)
}

func TestFilesystemTriggerSwitchOffEndsSessionAndDropsPendingChanges(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	watcher := newFakeFilesystemWatcher(2)
	watchConfig, err := server.loadFilesystemWatcherConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The switch-off must reach the session before the pending change settles,
	// which a slow race-detector run can take tens of milliseconds to do.
	const settle = 200 * time.Millisecond
	recoveryFullScan := false
	errC := make(chan error, 1)
	go func() {
		errC <- server.runFilesystemWatcherSession(context.Background(), watcher, watchConfig, settle, 15*time.Millisecond, &recoveryFullScan)
	}()
	waitForFilesystemCondition(t, func() bool { return watchedDirectoryCount(server) == watcher.count }, "watcher session did not become ready")

	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "track.flac")}
	waitForFilesystemCondition(t, func() bool { return len(watcher.changes) == 0 }, "watcher session did not take the change")
	setFilesystemTriggerEnabled(t, server, false)
	select {
	case err := <-errC:
		if !errors.Is(err, errFilesystemWatcherDisabled) {
			t.Fatalf("switched-off session error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("switched-off session did not stop")
	}
	time.Sleep(settle + 50*time.Millisecond)
	assertFilesystemRunCount(t, db, 0)
	if recoveryFullScan {
		t.Fatal("switching the trigger off kept a full scan for its dropped changes")
	}
}

func TestFilesystemWatcherErrorRecordsFailureAndQueuesRecoveryScan(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	watcher := newFakeFilesystemWatcher(4)
	startFilesystemWatcherSession(t, server, watcher, 40*time.Millisecond, 15*time.Millisecond)

	watcher.errors <- errors.New("event queue overflow")
	waitForFilesystemTriggerError(t, db, filesystemTriggerErrorPrefix+"event queue overflow")
	waitForFilesystemRunCount(t, db, 1)
	var inputJSON string
	if err := db.QueryRow("SELECT input_json FROM workflow_run WHERE trigger_type = 'filesystem_event'").Scan(&inputJSON); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(inputJSON, `"scan_mode":"full"`) || !strings.Contains(inputJSON, `"full_fallback_reason":"watcher_recovery"`) {
		t.Fatalf("watcher recovery input = %s", inputJSON)
	}
}

func TestFilesystemWatcherRootInvalidationQueuesFullScanAfterRecovery(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	watchConfig, err := server.loadFilesystemWatcherConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	recoveryFullScan := false
	firstWatcher := newFakeFilesystemWatcher(2)
	firstCtx, firstCancel := context.WithCancel(context.Background())
	defer firstCancel()
	firstErrC := make(chan error, 1)
	go func() {
		firstErrC <- server.runFilesystemWatcherSession(firstCtx, firstWatcher, watchConfig, 20*time.Millisecond, 20*time.Millisecond, &recoveryFullScan)
	}()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count) == nil && count == 2
	}, "first watcher did not become ready")
	firstWatcher.invalidated <- struct{}{}
	select {
	case err := <-firstErrC:
		if !errors.Is(err, errFilesystemWatchRootInvalidated) {
			t.Fatalf("root invalidation error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("invalidated watcher did not stop")
	}
	if !recoveryFullScan {
		t.Fatal("root invalidation did not retain full-scan recovery")
	}

	secondWatcher := newFakeFilesystemWatcher(3)
	secondCtx, secondCancel := context.WithCancel(context.Background())
	secondErrC := make(chan error, 1)
	go func() {
		secondErrC <- server.runFilesystemWatcherSession(secondCtx, secondWatcher, watchConfig, 20*time.Millisecond, 20*time.Millisecond, &recoveryFullScan)
	}()
	waitForFilesystemRunCount(t, db, 1)
	secondCancel()
	select {
	case err := <-secondErrC:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("recovered watcher stopped with %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("recovered watcher did not stop")
	}
	if recoveryFullScan {
		t.Fatal("recovery full scan was not acknowledged")
	}
	var inputJSON string
	if err := db.QueryRow("SELECT input_json FROM workflow_run WHERE trigger_type = 'filesystem_event'").Scan(&inputJSON); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(inputJSON, `"scan_mode":"full"`) || !strings.Contains(inputJSON, `"full_fallback_reason":"watcher_recovery"`) {
		t.Fatalf("root recovery input = %s", inputJSON)
	}
}

func TestFilesystemWatcherUnexpectedClosureRetainsFullScanRecovery(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	watchConfig, err := server.loadFilesystemWatcherConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	recoveryFullScan := false
	watcher := newFakeFilesystemWatcher(2)
	errC := make(chan error, 1)
	go func() {
		errC <- server.runFilesystemWatcherSession(context.Background(), watcher, watchConfig, 20*time.Millisecond, 20*time.Millisecond, &recoveryFullScan)
	}()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count) == nil && count == 2
	}, "watcher did not become ready")
	close(watcher.changes)
	select {
	case err := <-errC:
		if err == nil || err.Error() != "filesystem watcher closed" {
			t.Fatalf("closed watcher error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("closed watcher session did not stop")
	}
	if !recoveryFullScan {
		t.Fatal("unexpected watcher closure did not retain full-scan recovery")
	}
}

func TestFilesystemWatcherSessionRequestsReconfigureAfterScanDepthChange(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	watcher := newFakeFilesystemWatcher(2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errC := make(chan error, 1)
	watchConfig, err := server.loadFilesystemWatcherConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		errC <- server.runFilesystemWatcherSession(ctx, watcher, watchConfig, 20*time.Millisecond, 20*time.Millisecond)
	}()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count) == nil && count == watcher.count
	}, "watcher session did not become ready")
	if _, err := db.Exec("INSERT INTO app_setting (key, value_json) VALUES ('local_scan_depth', '3') ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json"); err != nil {
		t.Fatal(err)
	}
	server.notifyFilesystemTriggerConfigChanged()
	select {
	case err := <-errC:
		if !errors.Is(err, errFilesystemWatcherReconfigure) {
			t.Fatalf("watcher session error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watcher session did not request reconfiguration")
	}
}

func TestFilesystemWatcherSessionRequestsReconfigureAfterFetchRootClaim(t *testing.T) {
	db := openMigratedTestDB(t)
	dataRoot := t.TempDir()
	if _, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, config_json) VALUES ('example_remote_a', 'Example Remote A', 'kikoeru_compatible', '{}')`); err != nil {
		t.Fatal(err)
	}
	server := NewServer(db, config.Config{DataRoot: dataRoot, LocalScanDepth: 2})
	watcher := newFakeFilesystemWatcher(2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watchConfig, err := server.loadFilesystemWatcherConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	errC := make(chan error, 1)
	go func() {
		errC <- server.runFilesystemWatcherSession(ctx, watcher, watchConfig, 20*time.Millisecond, 20*time.Millisecond)
	}()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count) == nil && count == watcher.count
	}, "watcher session did not become ready")
	root := filepath.Join(dataRoot, "example_remote_a")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createRemoteFetchRootMarker(root, "example_remote_a"); err != nil {
		t.Fatal(err)
	}
	server.notifyFilesystemTriggerConfigChanged()
	select {
	case err := <-errC:
		if !errors.Is(err, errFilesystemWatcherReconfigure) {
			t.Fatalf("watcher session error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watcher session did not request reconfiguration")
	}
}

func TestFixedFilesystemTriggerCanBeToggledAndChangeScanMode(t *testing.T) {
	db := openMigratedTestDB(t)
	ownerID := insertWorkflowGraphAPIUser(t, db, "filesystem-trigger-owner")
	server := NewServer(db, config.Config{})
	actor := account.User{ID: ownerID, Permissions: []string{"workflows:run", "metadata:sync"}}
	var triggerID, definitionID int64
	var displayName, scheduleJSON, configJSON string
	if err := db.QueryRow(`
		SELECT trigger.id, trigger.workflow_definition_id, trigger.display_name, trigger.schedule_json, trigger.config_json
		FROM workflow_trigger AS trigger
		INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
		WHERE definition.code = 'local_library_scan' AND trigger.trigger_type = 'filesystem_event'
	`).Scan(&triggerID, &definitionID, &displayName, &scheduleJSON, &configJSON); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE filesystem_trigger_state SET last_event_at = '2026-07-29 12:00:00' WHERE trigger_id = ?", triggerID); err != nil {
		t.Fatal(err)
	}
	payload := mustJSON(map[string]any{
		"workflowDefinitionId": definitionID, "displayName": displayName, "triggerType": "filesystem_event", "enabled": false,
		"scheduleJson": scheduleJSON, "configJson": configJSON,
	})
	response := requestWorkflowTriggerUpdate(t, server, actor, triggerID, payload)
	if response.Code != http.StatusOK {
		t.Fatalf("toggle fixed trigger = %d, %s", response.Code, response.Body.String())
	}
	var enabled bool
	if err := db.QueryRow("SELECT enabled FROM workflow_trigger WHERE id = ?", triggerID).Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("fixed filesystem trigger remained enabled")
	}
	var lastEventAt sql.NullString
	if err := db.QueryRow("SELECT last_event_at FROM filesystem_trigger_state WHERE trigger_id = ?", triggerID).Scan(&lastEventAt); err != nil {
		t.Fatal(err)
	}
	if lastEventAt.Valid {
		t.Fatalf("paused filesystem trigger retained last event %q", lastEventAt.String)
	}
	if len(server.filesystemTriggerConfigChanged) != 1 {
		t.Fatal("fixed trigger update did not notify the watcher coordinator")
	}
	modePayload := mustJSON(map[string]any{
		"workflowDefinitionId": definitionID, "displayName": displayName, "triggerType": "filesystem_event", "enabled": true,
		"scheduleJson": scheduleJSON, "configJson": `{"scanMode":"full"}`,
	})
	modeResponse := requestWorkflowTriggerUpdate(t, server, actor, triggerID, modePayload)
	if modeResponse.Code != http.StatusOK {
		t.Fatalf("change fixed trigger mode = %d, %s", modeResponse.Code, modeResponse.Body.String())
	}
	if err := db.QueryRow("SELECT config_json FROM workflow_trigger WHERE id = ?", triggerID).Scan(&configJSON); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(configJSON, `"scanMode":"full"`) {
		t.Fatalf("fixed trigger config = %s", configJSON)
	}

	create := httptest.NewRequest(http.MethodPost, "/api/workflow-triggers", strings.NewReader(payload))
	create = create.WithContext(context.WithValue(create.Context(), currentUserKey, actor))
	createResponse := httptest.NewRecorder()
	server.createWorkflowTrigger(createResponse, create)
	if createResponse.Code != http.StatusBadRequest {
		t.Fatalf("create fixed trigger = %d, %s", createResponse.Code, createResponse.Body.String())
	}

	convertPayload := mustJSON(map[string]any{
		"workflowDefinitionId": definitionID, "displayName": displayName, "triggerType": "schedule", "enabled": true,
		"scheduleJson": `{"intervalMinutes":60}`, "configJson": configJSON,
	})
	convertResponse := requestWorkflowTriggerUpdate(t, server, actor, triggerID, convertPayload)
	if convertResponse.Code != http.StatusConflict {
		t.Fatalf("convert fixed trigger = %d, %s", convertResponse.Code, convertResponse.Body.String())
	}

	deleteRequest := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/workflow-triggers/%d", triggerID), nil)
	deleteRequest.SetPathValue("id", fmt.Sprint(triggerID))
	deleteRequest = deleteRequest.WithContext(context.WithValue(deleteRequest.Context(), currentUserKey, actor))
	deleteResponse := httptest.NewRecorder()
	server.deleteWorkflowTrigger(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusConflict {
		t.Fatalf("delete fixed trigger = %d, %s", deleteResponse.Code, deleteResponse.Body.String())
	}
}

func requestWorkflowTriggerUpdate(t *testing.T, server *Server, actor account.User, triggerID int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/workflow-triggers/%d", triggerID), strings.NewReader(body))
	request.SetPathValue("id", fmt.Sprint(triggerID))
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, actor))
	response := httptest.NewRecorder()
	server.updateWorkflowTrigger(response, request)
	return response
}

func assertFilesystemRunCount(t *testing.T, db *sqlutil.DB, want int) {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM workflow_run WHERE trigger_type = 'filesystem_event'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != want {
		t.Fatalf("filesystem run count = %d, want %d", count, want)
	}
}

func startFilesystemWatcherSession(t *testing.T, server *Server, watcher *fakeFilesystemWatcher, settleDelay, retryDelay time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errC := make(chan error, 1)
	watchConfig, err := server.loadFilesystemWatcherConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		errC <- server.runFilesystemWatcherSession(ctx, watcher, watchConfig, settleDelay, retryDelay)
	}()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return server.db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count) == nil && count == watcher.count
	}, "watcher session did not become ready")
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-errC:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("watcher session stopped with %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("watcher session did not stop")
		}
	})
}

func waitForFilesystemRunCount(t *testing.T, db *sqlutil.DB, want int) {
	t.Helper()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return db.QueryRow("SELECT COUNT(*) FROM workflow_run WHERE trigger_type = 'filesystem_event'").Scan(&count) == nil && count == want
	}, fmt.Sprintf("filesystem run count did not reach %d", want))
}

func waitForFilesystemTriggerError(t *testing.T, db *sqlutil.DB, want string) {
	t.Helper()
	waitForFilesystemCondition(t, func() bool {
		var message string
		return db.QueryRow("SELECT last_error_message FROM workflow_trigger WHERE trigger_type = 'filesystem_event'").Scan(&message) == nil && message == want
	}, "filesystem watcher error was not recorded")
}

func waitForFilesystemCondition(t *testing.T, condition func() bool, message string) {
	t.Helper()
	// A passing condition returns at once; the deadline only bounds a failure,
	// so it allows for a workstation running every race slice at once.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(message)
}

// A new watch configuration replaces the watcher and ends its session. Changes
// still waiting for the settle delay are covered by a full scan once the
// replacement watcher settles.
func TestFilesystemWatcherReconfigureRetainsPendingChangesAsFullScan(t *testing.T) {
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), LocalScanDepth: 2})
	watchConfig, err := server.loadFilesystemWatcherConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	recoveryFullScan := false
	watcher := newFakeFilesystemWatcher(2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errC := make(chan error, 1)
	go func() {
		errC <- server.runFilesystemWatcherSession(ctx, watcher, watchConfig, time.Hour, 20*time.Millisecond, &recoveryFullScan)
	}()
	waitForFilesystemCondition(t, func() bool {
		var count int
		return db.QueryRow("SELECT watched_directory_count FROM filesystem_trigger_state LIMIT 1").Scan(&count) == nil && count == watcher.count
	}, "watcher session did not become ready")
	watcher.changes <- localfs.DirectoryChange{Path: filepath.Join(server.cfg.DataRoot, "RJ00000000", "track.flac")}
	waitForFilesystemCondition(t, func() bool { return len(watcher.changes) == 0 }, "watcher session did not take the change")
	if _, err := db.Exec("INSERT INTO app_setting (key, value_json) VALUES ('local_scan_depth', '3') ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json"); err != nil {
		t.Fatal(err)
	}
	server.notifyFilesystemTriggerConfigChanged()
	select {
	case err := <-errC:
		if !errors.Is(err, errFilesystemWatcherReconfigure) {
			t.Fatalf("watcher session error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("watcher session did not request reconfiguration")
	}
	assertFilesystemRunCount(t, db, 0)
	if !recoveryFullScan {
		t.Fatal("reconfiguration dropped the pending change without a full-scan recovery")
	}
}
