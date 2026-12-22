package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/localfs"
	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/storagepool"
)

const (
	filesystemTriggerSettleDelay = 5 * time.Second
	filesystemTriggerRetryDelay  = 5 * time.Second
	filesystemTriggerErrorPrefix = "filesystem watcher: "
	filesystemTriggerMaxPaths    = 1024
	// filesystemTriggerPoolCheckInterval is how often a watcher in pool mode
	// reads the pool markers to notice a pool that was mounted or unmounted.
	filesystemTriggerPoolCheckInterval = time.Minute
	// filesystemTriggerIdleCheckInterval is how often the coordinator rereads
	// a switched-off trigger, in case it was switched on without a notice.
	filesystemTriggerIdleCheckInterval = time.Minute
)

var (
	errFilesystemWatcherReconfigure   = errors.New("filesystem watcher configuration changed")
	errFilesystemWatcherDisabled      = errors.New("filesystem watcher was switched off")
	errFilesystemWatchRootInvalidated = errors.New("filesystem watch root was removed or renamed")
)

type filesystemTriggerRecord struct {
	ID               int64
	Enabled          bool
	LastErrorMessage string
	ConfigJSON       string
}

type filesystemWatcherConfig struct {
	ScanDepth     int
	ExcludedRoots []string
	PoolsMode     bool
	// OfflinePools lists the registered pools the watcher leaves out, sorted.
	OfflinePools []string
}

type filesystemWatcher interface {
	Changes() <-chan localfs.DirectoryChange
	Invalidated() <-chan struct{}
	Errors() <-chan error
	WatchedDirectoryCount() int
	Close() error
}

// filesystemTriggerRuntime holds what the coordinator builds watchers with and
// how long it waits, so tests can run it with fakes and short intervals.
type filesystemTriggerRuntime struct {
	newWatcher        func(root string, config filesystemWatcherConfig) (filesystemWatcher, error)
	settleDelay       time.Duration
	retryDelay        time.Duration
	poolCheckInterval time.Duration
	idleCheckInterval time.Duration
}

func newLocalDirectoryWatcher(root string, config filesystemWatcherConfig) (filesystemWatcher, error) {
	watcher, err := localfs.NewDirectoryWatcher(root, config.ScanDepth, config.ExcludedRoots...)
	if err != nil {
		return nil, err
	}
	return watcher, nil
}

func (s *Server) runFilesystemTriggerCoordinator(ctx context.Context) {
	s.coordinateFilesystemTrigger(ctx, filesystemTriggerRuntime{
		newWatcher: newLocalDirectoryWatcher, settleDelay: filesystemTriggerSettleDelay, retryDelay: filesystemTriggerRetryDelay,
		poolCheckInterval: filesystemTriggerPoolCheckInterval, idleCheckInterval: filesystemTriggerIdleCheckInterval,
	})
}

// coordinateFilesystemTrigger keeps a folder watcher only while the fixed
// folder trigger is on. A switched-off trigger has no watcher, so the library
// is not walked and holds no watches; turning it on starts a watcher without
// scanning for the changes made while it was off.
func (s *Server) coordinateFilesystemTrigger(ctx context.Context, runtime filesystemTriggerRuntime) {
	recoveryFullScan := false
	stoppedRecorded := false
	for {
		if s.layoutMigrationActive.Load() {
			if !waitForFilesystemTrigger(ctx, runtime.retryDelay) {
				return
			}
			continue
		}
		trigger, ok, err := s.loadFixedFilesystemTrigger(ctx)
		if err != nil {
			if !waitForFilesystemTrigger(ctx, runtime.retryDelay) {
				return
			}
			continue
		}
		if !ok || !trigger.Enabled {
			recoveryFullScan = false
			if !stoppedRecorded {
				// A switched-off trigger watches nothing, and a watcher error
				// it reported while on no longer applies.
				err := s.recordFilesystemWatcherReady(ctx, 0)
				stoppedRecorded = err == nil
				if err != nil && ctx.Err() == nil && !isDatabaseBusyError(err) {
					slog.Error("record stopped filesystem watcher", "error", err)
				}
			}
			if !s.waitForFilesystemTriggerChange(ctx, runtime.idleCheckInterval) {
				return
			}
			continue
		}
		stoppedRecorded = false
		watchConfig, err := s.loadFilesystemWatcherConfig(ctx)
		if err != nil {
			_ = s.recordFilesystemWatcherError(ctx, err)
			if !waitForFilesystemTrigger(ctx, runtime.retryDelay) {
				return
			}
			continue
		}
		watcher, err := runtime.newWatcher(s.cfg.DataRoot, watchConfig)
		if err != nil {
			_ = s.recordFilesystemWatcherError(ctx, err)
			if !waitForFilesystemTrigger(ctx, runtime.retryDelay) {
				return
			}
			continue
		}
		err = s.runFilesystemWatcherSessionWith(ctx, watcher, watchConfig, runtime, &recoveryFullScan)
		_ = watcher.Close()
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		if errors.Is(err, errFilesystemWatcherReconfigure) || errors.Is(err, errFilesystemWatcherDisabled) {
			continue
		}
		if err != nil && !isDatabaseBusyError(err) {
			slog.Error("filesystem workflow watcher stopped", "error", err)
		}
		if !waitForFilesystemTrigger(ctx, runtime.retryDelay) {
			return
		}
	}
}

func (s *Server) runFilesystemWatcherSession(ctx context.Context, watcher filesystemWatcher, watchConfig filesystemWatcherConfig, settleDelay, retryDelay time.Duration, recoveryFullScan ...*bool) error {
	var recovery *bool
	if len(recoveryFullScan) > 0 {
		recovery = recoveryFullScan[0]
	}
	return s.runFilesystemWatcherSessionWith(ctx, watcher, watchConfig, filesystemTriggerRuntime{
		settleDelay: settleDelay, retryDelay: retryDelay, poolCheckInterval: filesystemTriggerPoolCheckInterval,
	}, recovery)
}

// runFilesystemWatcherSessionWith serves one watcher until it must be
// replaced. It ends with errFilesystemWatcherDisabled when the trigger is off.
// A panic ends only the session, so the coordinator closes the watcher and
// starts another, whose full scan covers the changes this one had not sent.
func (s *Server) runFilesystemWatcherSessionWith(ctx context.Context, watcher filesystemWatcher, watchConfig filesystemWatcherConfig, runtime filesystemTriggerRuntime, recoveryFullScan *bool) (err error) {
	defer func() {
		if errors.Is(err, panicguard.ErrPanicked) && recoveryFullScan != nil {
			*recoveryFullScan = true
		}
	}()
	defer panicguard.Recover("filesystem trigger session", &err)
	trigger, ok, err := s.loadFixedFilesystemTrigger(ctx)
	if err != nil {
		return err
	}
	if !ok || !trigger.Enabled {
		if recoveryFullScan != nil {
			*recoveryFullScan = false
		}
		return errFilesystemWatcherDisabled
	}
	if err := s.recordFilesystemWatcherReady(ctx, watcher.WatchedDirectoryCount()); err != nil && !isDatabaseBusyError(err) {
		return err
	}
	session := filesystemWatcherSession{
		server: s, watcher: watcher, config: watchConfig,
		settleDelay: runtime.settleDelay, retryDelay: runtime.retryDelay, recoveryFullScan: recoveryFullScan,
	}
	if recoveryFullScan != nil && *recoveryFullScan {
		session.scheduleFullScan(runtime.settleDelay)
	}
	if watchConfig.PoolsMode && runtime.poolCheckInterval > 0 {
		ticker := time.NewTicker(runtime.poolCheckInterval)
		defer ticker.Stop()
		session.poolCheckC = ticker.C
	}
	defer session.stopTimer()
	return session.run(ctx)
}

type filesystemWatcherSession struct {
	server           *Server
	watcher          filesystemWatcher
	config           filesystemWatcherConfig
	settleDelay      time.Duration
	retryDelay       time.Duration
	poolCheckC       <-chan time.Time
	pending          bool
	forceFull        bool
	changedPaths     map[string]struct{}
	recoveryFullScan *bool
	lastEventAt      time.Time
	timer            *time.Timer
	timerC           <-chan time.Time
}

func (session *filesystemWatcherSession) run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case change, ok := <-session.watcher.Changes():
			if !ok {
				session.retainFullScanRecovery()
				return errors.New("filesystem watcher closed")
			}
			session.scheduleEvent(change, session.settleDelay)
		case _, ok := <-session.watcher.Invalidated():
			if !ok {
				session.retainFullScanRecovery()
				return errors.New("filesystem watcher closed")
			}
			session.retainFullScanRecovery()
			return errFilesystemWatchRootInvalidated
		case watchErr, ok := <-session.watcher.Errors():
			if !ok {
				session.retainFullScanRecovery()
				return errors.New("filesystem watcher closed")
			}
			_ = session.server.recordFilesystemWatcherError(ctx, watchErr)
			session.scheduleFullScan(session.settleDelay)
		case <-session.server.filesystemTriggerConfigChanged:
			if err := session.reload(ctx); err != nil {
				return session.endWithPending(err)
			}
		case <-session.poolCheckC:
			if err := session.checkPools(ctx); err != nil {
				return session.endWithPending(err)
			}
		case <-session.timerC:
			if err := session.dispatch(ctx); err != nil {
				return err
			}
		}
	}
}

// endWithPending ends the session with its unsent changes, such as when a new
// watch configuration replaces the watcher; a full scan from the next session
// covers them. A switched-off trigger has already dropped them.
func (session *filesystemWatcherSession) endWithPending(err error) error {
	if session.pending {
		session.retainFullScanRecovery()
	}
	return err
}

func (session *filesystemWatcherSession) retainFullScanRecovery() {
	if session.recoveryFullScan != nil {
		*session.recoveryFullScan = true
	}
}

func (session *filesystemWatcherSession) scheduleEvent(change localfs.DirectoryChange, delay time.Duration) {
	if session.changedPaths == nil {
		session.changedPaths = map[string]struct{}{}
	}
	path := filepath.Clean(strings.TrimSpace(change.Path))
	if path != "." && path != "" {
		if !session.forceFull {
			if _, exists := session.changedPaths[path]; !exists {
				if len(session.changedPaths) >= filesystemTriggerMaxPaths {
					session.forceFull = true
					session.changedPaths = nil
				} else {
					session.changedPaths[path] = struct{}{}
				}
			}
		}
	}
	session.pending = true
	session.lastEventAt = time.Now().UTC()
	session.schedule(delay)
}

func (session *filesystemWatcherSession) scheduleFullScan(delay time.Duration) {
	session.pending = true
	session.forceFull = true
	session.changedPaths = nil
	session.lastEventAt = time.Now().UTC()
	session.schedule(delay)
}

func (session *filesystemWatcherSession) stopTimer() {
	if session.timer != nil && !session.timer.Stop() {
		select {
		case <-session.timer.C:
		default:
		}
	}
	session.timerC = nil
}

func (session *filesystemWatcherSession) schedule(delay time.Duration) {
	if session.timer == nil {
		session.timer = time.NewTimer(delay)
	} else {
		session.stopTimer()
		session.timer.Reset(delay)
	}
	session.timerC = session.timer.C
}

func (session *filesystemWatcherSession) reload(ctx context.Context) error {
	nextConfig, err := session.server.loadFilesystemWatcherConfig(ctx)
	if err != nil {
		return err
	}
	if !sameFilesystemWatcherConfig(session.config, nextConfig) {
		return errFilesystemWatcherReconfigure
	}
	trigger, ok, err := session.server.loadFixedFilesystemTrigger(ctx)
	if err != nil {
		return err
	}
	if !ok || !trigger.Enabled {
		// Switching the trigger off drops the changes it has not sent and
		// closes the watcher; switching it on later does not scan for them.
		session.pending = false
		session.forceFull = false
		session.changedPaths = nil
		if session.recoveryFullScan != nil {
			*session.recoveryFullScan = false
		}
		session.stopTimer()
		return errFilesystemWatcherDisabled
	}
	return nil
}

// checkPools asks for a new watcher once a pool comes online or goes offline,
// so a pool mounted after the watcher started is watched, and an unmounted one
// is no longer. A pool coming back is not scanned.
func (session *filesystemWatcherSession) checkPools(ctx context.Context) error {
	layout, err := session.server.loadLibraryLayout(ctx)
	if err != nil {
		if isDatabaseBusyError(err) {
			return nil
		}
		return err
	}
	if !layout.poolsMode() {
		return errFilesystemWatcherReconfigure
	}
	offline, err := session.server.offlineStoragePools(ctx, layout)
	if err != nil {
		return err
	}
	if !slices.Equal(offline, session.config.OfflinePools) {
		return errFilesystemWatcherReconfigure
	}
	return nil
}

func (session *filesystemWatcherSession) dispatch(ctx context.Context) error {
	session.timerC = nil
	if !session.pending {
		return nil
	}
	paths := make([]string, 0, len(session.changedPaths))
	for path := range session.changedPaths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	queued, blocked, err := session.server.dispatchFilesystemTriggeredLocalScan(ctx, session.watcher.WatchedDirectoryCount(), session.lastEventAt, paths, session.forceFull)
	if queued {
		session.pending = false
		if session.forceFull && session.recoveryFullScan != nil {
			*session.recoveryFullScan = false
		}
		session.forceFull = false
		session.changedPaths = nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if queued {
			slog.Error("record filesystem workflow dispatch", "error", err)
			return nil
		}
		session.schedule(session.retryDelay)
		return nil
	}
	if blocked {
		session.schedule(session.retryDelay)
		return nil
	}
	if !queued {
		session.pending = false
		session.forceFull = false
		session.changedPaths = nil
	}
	return nil
}

func (s *Server) loadFilesystemWatcherConfig(ctx context.Context) (filesystemWatcherConfig, error) {
	roots, err := s.configuredRemoteFetchWatchRoots(ctx)
	if err != nil {
		return filesystemWatcherConfig{}, err
	}
	layout, err := s.loadLibraryLayout(ctx)
	if err != nil {
		return filesystemWatcherConfig{}, err
	}
	scanDepth := s.effectiveLocalScanDepth(ctx)
	config := filesystemWatcherConfig{PoolsMode: layout.poolsMode(), OfflinePools: []string{}}
	if layout.poolsMode() {
		// The watcher counts depth from the data root, one level above the
		// pools, and ignores first-level folders that are not pools. Like a
		// scan, it leaves out the pools that are offline.
		scanDepth++
		unregistered, err := s.unregisteredPoolDirectories(layout)
		if err != nil {
			return filesystemWatcherConfig{}, err
		}
		roots = append(roots, unregistered...)
		if config.OfflinePools, err = s.offlineStoragePools(ctx, layout); err != nil {
			return filesystemWatcherConfig{}, err
		}
		for _, pool := range config.OfflinePools {
			roots = append(roots, filepath.Join(s.cfg.DataRoot, pool))
		}
		sort.Strings(roots)
	}
	config.ScanDepth, config.ExcludedRoots = scanDepth, roots
	return config, nil
}

// offlineStoragePools lists the registered pools that cannot be read now,
// sorted, in pool mode.
func (s *Server) offlineStoragePools(ctx context.Context, layout libraryLayout) ([]string, error) {
	offline := []string{}
	if !layout.poolsMode() {
		return offline, nil
	}
	states, err := s.libraryPoolStates(ctx, s.cfg.DataRoot, layout)
	if err != nil {
		return nil, err
	}
	for _, state := range states {
		if !state.Online {
			offline = append(offline, state.Pool.Path)
		}
	}
	sort.Strings(offline)
	return offline, nil
}

// unregisteredPoolDirectories lists the absolute first-level directories of
// the data root that are not registered pools.
func (s *Server) unregisteredPoolDirectories(layout libraryLayout) ([]string, error) {
	names, err := storagepool.CandidateDirectories(s.cfg.DataRoot)
	if err != nil {
		return nil, err
	}
	directories := []string{}
	for _, name := range names {
		if _, registered := layout.pool(name); !registered {
			directories = append(directories, filepath.Join(s.cfg.DataRoot, name))
		}
	}
	return directories, nil
}

func sameFilesystemWatcherConfig(left filesystemWatcherConfig, right filesystemWatcherConfig) bool {
	return left.ScanDepth == right.ScanDepth && left.PoolsMode == right.PoolsMode &&
		slices.Equal(left.ExcludedRoots, right.ExcludedRoots) && slices.Equal(left.OfflinePools, right.OfflinePools)
}

func (s *Server) dispatchFilesystemTriggeredLocalScan(ctx context.Context, watchedDirectories int, eventAt time.Time, changedPaths []string, forceFull bool) (bool, bool, error) {
	if s.layoutMigrationActive.Load() {
		return false, false, nil
	}
	trigger, ok, err := s.loadFixedFilesystemTrigger(ctx)
	if err != nil || !ok || !trigger.Enabled {
		return false, false, err
	}
	var active int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_run WHERE trigger_id = ? AND status IN ('queued', 'running')", trigger.ID).Scan(&active); err != nil {
		return false, false, err
	}
	if active > 0 {
		return false, true, nil
	}
	observedAt := eventAt
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	config, err := normalizeLocalScanTriggerConfig(trigger.ConfigJSON)
	if err != nil {
		return false, false, err
	}
	scanMode := config.ScanMode
	fallbackReason := ""
	relativePaths := []string{}
	if scanMode == localScanModeIncremental && !forceFull {
		relativePaths, err = relativeFilesystemChangePaths(s.cfg.DataRoot, changedPaths)
		if err != nil || len(relativePaths) == 0 {
			scanMode = localScanModeFull
			fallbackReason = "changed_paths_unavailable"
		}
	} else if forceFull {
		scanMode = localScanModeFull
		fallbackReason = "watcher_recovery"
	}
	_, err = s.enqueueLocalScanWithPayload(ctx, "filesystem_event", "data_directories_changed", trigger.ID, localScanJobPayload{
		Root: s.cfg.DataRoot, ScanDepth: s.effectiveLocalScanDepth(ctx), ScanMode: scanMode,
		ChangedPaths: relativePaths, FullFallbackReason: fallbackReason,
		DirectoryEventAt: formatWorkflowTimestamp(observedAt), ObservedDirectories: watchedDirectories,
	})
	if err != nil {
		message := filesystemTriggerErrorPrefix + "could not queue local scan"
		s.execBestEffort(ctx, "record filesystem trigger failure", "UPDATE workflow_trigger SET last_error_message = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", message, trigger.ID)
		return false, false, err
	}
	_, triggerErr := s.db.ExecContext(ctx, "UPDATE workflow_trigger SET last_run_at = ?, last_error_message = '', updated_at = CURRENT_TIMESTAMP WHERE id = ?", formatWorkflowTimestamp(observedAt), trigger.ID)
	_, stateErr := s.db.ExecContext(ctx, "UPDATE filesystem_trigger_state SET watched_directory_count = ?, last_event_at = ?, updated_at = CURRENT_TIMESTAMP WHERE trigger_id = ?", watchedDirectories, formatWorkflowTimestamp(observedAt), trigger.ID)
	return true, false, errors.Join(triggerErr, stateErr)
}

func (s *Server) loadFixedFilesystemTrigger(ctx context.Context) (filesystemTriggerRecord, bool, error) {
	var trigger filesystemTriggerRecord
	err := s.db.QueryRowContext(ctx, "SELECT trigger.id, trigger.enabled, trigger.last_error_message, trigger.config_json FROM workflow_trigger AS trigger INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id WHERE trigger.trigger_type = 'filesystem_event' AND definition.code = 'local_library_scan' ORDER BY trigger.id LIMIT 1").Scan(&trigger.ID, &trigger.Enabled, &trigger.LastErrorMessage, &trigger.ConfigJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return trigger, false, nil
	}
	return trigger, err == nil, err
}

func relativeFilesystemChangePaths(root string, paths []string) ([]string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		absPath, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(absRoot, absPath)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, errors.New("filesystem change path is outside the data root")
		}
		rel = filepath.ToSlash(rel)
		if !seen[rel] {
			seen[rel] = true
			result = append(result, rel)
		}
	}
	sort.Strings(result)
	return result, nil
}

func (s *Server) recordFilesystemWatcherReady(ctx context.Context, watchedDirectories int) error {
	trigger, ok, err := s.loadFixedFilesystemTrigger(ctx)
	if err != nil || !ok {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO filesystem_trigger_state (trigger_id, watched_directory_count) VALUES (?, ?) ON CONFLICT(trigger_id) DO UPDATE SET watched_directory_count = excluded.watched_directory_count, updated_at = CURRENT_TIMESTAMP", trigger.ID, watchedDirectories); err != nil {
		return err
	}
	if strings.HasPrefix(trigger.LastErrorMessage, filesystemTriggerErrorPrefix) {
		return s.clearFilesystemTriggerError(ctx, trigger.ID)
	}
	return nil
}

func (s *Server) recordFilesystemWatcherError(ctx context.Context, watchErr error) error {
	trigger, ok, err := s.loadFixedFilesystemTrigger(ctx)
	if err != nil || !ok || !trigger.Enabled {
		return err
	}
	message := filesystemTriggerErrorPrefix + watchErr.Error()
	_, err = s.db.ExecContext(ctx, "UPDATE workflow_trigger SET last_error_message = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", message, trigger.ID)
	return err
}

func (s *Server) clearFilesystemTriggerError(ctx context.Context, triggerID int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE workflow_trigger SET last_error_message = CASE WHEN last_error_message LIKE ? THEN '' ELSE last_error_message END, updated_at = CURRENT_TIMESTAMP WHERE id = ?", strings.ReplaceAll(filesystemTriggerErrorPrefix, "%", "\\%")+"%", triggerID)
	return err
}

func (s *Server) notifyFilesystemTriggerConfigChanged() {
	select {
	case s.filesystemTriggerConfigChanged <- struct{}{}:
	default:
	}
}

// waitForFilesystemTriggerChange waits for a trigger or watch configuration
// notice, or for the interval, and reports false once ctx ends.
func (s *Server) waitForFilesystemTriggerChange(ctx context.Context, interval time.Duration) bool {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-s.filesystemTriggerConfigChanged:
		return true
	case <-timer.C:
		return true
	}
}

func waitForFilesystemTrigger(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
