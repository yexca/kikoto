package openlist

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// RunLister is what a run asks the server.
type RunLister interface {
	List(ctx context.Context, dir string) ([]Entry, error)
	ListRefreshed(ctx context.Context, dir string) ([]Entry, bool, error)
}

// RunSource is a source to run: its scope and the lister its requests use.
type RunSource struct {
	Scope
	Lister RunLister
}

// RunRequest asks for one run. Path is a listing path in the index; empty is
// the root.
type RunRequest struct {
	Kind      string
	Path      string
	Recursive bool
	// AcceptEmpty writes a listing of Path that holds nothing as that
	// folder's listing even when it is the root or held work folders or
	// folders. Only a caller that knows the folder may be empty sets it, such
	// as a one-folder refresh someone asked for; otherwise such a folder is
	// marked failed (see errEmptyListing), and so is any other folder of the
	// run.
	AcceptEmpty bool
}

// activeRun is a run that is started and has not ended. Its progress,
// current folder, and queued root listing are guarded by Store.mu.
type activeRun struct {
	progress RunProgress
	current  string
	cancel   context.CancelCauseFunc
	// stopRequested keeps a stop asked before the run took its context.
	stopRequested bool
	// next is a root listing asked while the run was active (see
	// ListRootSoon).
	next *RunSource
	done chan struct{}
}

// Active reports whether a run of the source is active.
func (s *Store) Active(sourceID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[sourceID] != nil
}

// Wait waits until the source's active run, if any, has ended and recorded
// its end, or until ctx ends.
func (s *Store) Wait(ctx context.Context, sourceID int64) error {
	s.mu.Lock()
	run := s.runs[sourceID]
	s.mu.Unlock()
	if run == nil {
		return nil
	}
	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Store) progress(sourceID int64) *RunProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.runs[sourceID]; run != nil {
		progress := run.progress
		return &progress
	}
	return nil
}

func (s *Store) runningPath(sourceID int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.runs[sourceID]; run != nil {
		return run.current
	}
	return ""
}

func (s *Store) update(run *activeRun, change func(*activeRun)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(run)
}

// Stop stops a source's active run and waits up to wait for it to end. What
// it wrote stays; the folders it did not list keep their status.
func (s *Store) Stop(sourceID int64, wait time.Duration) {
	s.mu.Lock()
	run := s.runs[sourceID]
	var cancel context.CancelCauseFunc
	if run != nil {
		run.stopRequested = true
		cancel = run.cancel
	}
	s.mu.Unlock()
	if run == nil {
		return
	}
	if cancel != nil {
		cancel(ErrRunStopped)
	}
	if wait <= 0 {
		return
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-run.done:
	case <-timer.C:
	}
}

// stopAndWait stops a run before its rows change under it. A run stops at
// its next request or write, both of which follow its context.
func (s *Store) stopAndWait(sourceID int64) {
	s.Stop(sourceID, time.Minute)
}

// normalizedRequest fills in a request's defaults: root and rebuild always
// start at the root, continue defaults to it, and continue covers a subtree.
func normalizedRequest(scope Scope, request RunRequest) RunRequest {
	switch request.Kind {
	case RunRoot:
		return RunRequest{Kind: RunRoot, Path: scope.Root, AcceptEmpty: request.AcceptEmpty}
	case RunRebuild:
		return RunRequest{Kind: RunRebuild, Path: scope.Root, Recursive: true, AcceptEmpty: request.AcceptEmpty}
	case RunContinue:
		request.Recursive = true
	}
	if request.Path == "" {
		request.Path = scope.Root
	}
	request.Path = CleanPath(request.Path)
	return request
}

// Start starts a run in the background. It answers ErrRunActive while
// another run of the source is active, ErrDirNotIndexed for a folder the
// index does not hold, and ErrSettingsChanged for a source whose index
// follows other settings. It never applies settings, so a caller holding a
// source read before a save cannot revert it; only Configure does. A source
// without an index gets an empty one.
func (s *Store) Start(ctx context.Context, source RunSource, request RunRequest) error {
	source.Scope = source.normalized()
	unlock := s.lock(source.SourceID)
	defer unlock()
	if s.Active(source.SourceID) {
		return ErrRunActive
	}
	if err := s.ensure(ctx, source.Scope); err != nil {
		return err
	}
	return s.start(ctx, source, normalizedRequest(source.Scope, request), "")
}

// ensure starts an empty index for a source that has none, and answers
// ErrSettingsChanged for a scope the index does not follow.
func (s *Store) ensure(ctx context.Context, scope Scope) error {
	row, ok, err := readState(ctx, s.db, scope.SourceID)
	switch {
	case err != nil:
		return err
	case !ok:
		return s.reset(ctx, scope, false)
	case row.key != scope.Key || row.depth != scope.Depth:
		return ErrSettingsChanged
	}
	return nil
}

// ListRootSoon lists the source's root now or, while another run is active,
// once that run ends, unless it was stopped or the root is listed by then. A
// root marked pending for a source change (see MarkRootPending) is so listed
// even when the active run has passed it, and the change's check is not left
// waiting for a run no one started. A run cut short by a shutdown leaves the
// root to the next start (see RootListed).
func (s *Store) ListRootSoon(ctx context.Context, source RunSource) error {
	return s.listRoot(ctx, source, false)
}

// listRoot starts a root listing, or queues it on the active run. A queued
// listing passes onlyUnlisted, so a root listed meanwhile is not listed again.
func (s *Store) listRoot(ctx context.Context, source RunSource, onlyUnlisted bool) error {
	source.Scope = source.normalized()
	unlock := s.lock(source.SourceID)
	defer unlock()
	s.mu.Lock()
	if run := s.runs[source.SourceID]; run != nil {
		queued := source
		run.next = &queued
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	if err := s.ensure(ctx, source.Scope); err != nil {
		return err
	}
	if onlyUnlisted {
		if listed, err := s.RootListed(ctx, source.Scope); err != nil || listed {
			return err
		}
	}
	return s.start(ctx, source, normalizedRequest(source.Scope, RunRequest{Kind: RunRoot}), "")
}

// RootListed reports whether the root of a source's index, read under scope,
// is listed: false for a root that is pending or failed, or an index read
// under other settings.
func (s *Store) RootListed(ctx context.Context, scope Scope) (bool, error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return false, err
	}
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT status FROM openlist_index_dir WHERE file_source_id = ? AND path = ?`,
		scope.SourceID, scope.Root).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return status == DirListed, err
}

// Resume starts again the run a shutdown cut short, if the source has one,
// and reports whether it did. A refresh resumed this way skips the folders it
// had already listed.
func (s *Store) Resume(ctx context.Context, source RunSource) (bool, error) {
	source.Scope = source.normalized()
	unlock := s.lock(source.SourceID)
	defer unlock()
	if s.Active(source.SourceID) {
		return false, nil
	}
	row, ok, err := readState(ctx, s.db, source.SourceID)
	if err != nil || !ok || !row.runKind.Valid {
		return false, err
	}
	if change, err := s.configure(ctx, source.Scope); err != nil || change == ChangeScope {
		return false, err
	}
	request := RunRequest{Kind: row.runKind.String, Path: row.runPath.String, Recursive: row.runRecursive}
	request = normalizedRequest(source.Scope, request)
	err = s.start(ctx, source, request, row.runStartedAt.String)
	if errors.Is(err, ErrDirNotIndexed) {
		// The folder left the index, as at a shallower depth; the run has
		// nothing left to do.
		_, err = s.db.ExecContext(ctx, `UPDATE openlist_index_state SET run_kind = NULL, run_path = NULL, run_recursive = 0,
			run_started_at = NULL WHERE file_source_id = ?`, source.SourceID)
		return false, err
	}
	return err == nil, err
}

// start records and starts a run; the source's lock is held. resumedAt is
// the start of the run being resumed, if any.
func (s *Store) start(ctx context.Context, source RunSource, request RunRequest, resumedAt string) error {
	var depth int
	err := s.db.QueryRowContext(ctx, `SELECT depth FROM openlist_index_dir WHERE file_source_id = ? AND path = ?`,
		source.SourceID, request.Path).Scan(&depth)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDirNotIndexed
	}
	if err != nil {
		return err
	}
	startedAt := s.stamp()
	if resumedAt == "" {
		resumedAt = startedAt
	}
	if request.Recursive && request.Kind != RunContinue {
		if err := s.markSubtreePending(ctx, source.SourceID, request.Path, resumedAt); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE openlist_index_state SET last_attempt_at = ?, stop_reason = NULL,
		run_kind = ?, run_path = ?, run_recursive = ?, run_started_at = ? WHERE file_source_id = ?`,
		startedAt, request.Kind, request.Path, request.Recursive, resumedAt, source.SourceID); err != nil {
		return err
	}
	run := &activeRun{
		progress: RunProgress{Kind: request.Kind, Path: request.Path, Recursive: request.Recursive, StartedAt: startedAt},
		done:     make(chan struct{}),
	}
	s.mu.Lock()
	s.runs[source.SourceID] = run
	s.mu.Unlock()
	spawn := s.Spawn
	if spawn == nil {
		spawn = func(fn func(context.Context)) bool {
			go fn(context.Background())
			return true
		}
	}
	started := spawn(func(parent context.Context) {
		runCtx, cancel := context.WithCancelCause(parent)
		defer cancel(nil)
		s.mu.Lock()
		run.cancel = cancel
		stop := run.stopRequested
		s.mu.Unlock()
		if stop {
			cancel(ErrRunStopped)
		}
		s.execute(runCtx, source, request, depth, resumedAt, run)
	})
	if !started {
		s.forget(source.SourceID, run)
		return context.Canceled
	}
	return nil
}

// markSubtreePending marks the listed folders of a subtree pending before a
// recursive refresh lists them again, except those a resumed refresh listed
// already (attempted at or after before). A refresh replaces each folder's
// rows as it lists it, so a work folder moved from a folder listed already to
// one not listed yet is in neither; while the refresh runs, and after it
// stopped early, the folders it has not listed keep the index from being
// complete, and no code is answered absent from it.
func (s *Store) markSubtreePending(ctx context.Context, sourceID int64, dir, before string) error {
	condition, args := subtreeRange("path", dir)
	args = append(append([]any{DirPending, sourceID}, args...), DirListed, before)
	return s.execInBatches(ctx, `UPDATE openlist_index_dir SET status = ? WHERE rowid IN (
		SELECT rowid FROM openlist_index_dir WHERE file_source_id = ? AND `+condition+`
			AND status = ? AND (attempted_at IS NULL OR attempted_at < ?) LIMIT ?)`, args...)
}

// forget ends a run and returns the root listing queued on it, if any.
func (s *Store) forget(sourceID int64, run *activeRun) *RunSource {
	s.mu.Lock()
	if s.runs[sourceID] == run {
		delete(s.runs, sourceID)
	}
	next := run.next
	run.next = nil
	s.mu.Unlock()
	close(run.done)
	return next
}

// runOutcome is how a run ended.
type runOutcome struct {
	// stopKind is the error kind that stopped the run early, if any.
	stopKind string
	err      error
}

// runner carries one run's state.
type runner struct {
	store     *Store
	source    RunSource
	request   RunRequest
	run       *activeRun
	resumedAt string
	// refresh asks the server to read its storage again, until it refuses.
	refresh bool
	// refreshKnown is set once this run recorded whether a refresh was
	// accepted.
	refreshKnown bool
	streak       int
}

func (s *Store) execute(ctx context.Context, source RunSource, request RunRequest, depth int, resumedAt string, run *activeRun) {
	work := &runner{
		store: s, source: source, request: request, run: run, resumedAt: resumedAt,
		refresh: request.Kind == RunRefresh || request.Kind == RunRebuild,
	}
	var outcome runOutcome
	switch {
	case request.Recursive:
		outcome = work.sweep(ctx, depth)
	default:
		s.update(run, func(run *activeRun) { run.progress.DirsPending = 1 })
		outcome = work.listOne(ctx, request.Path, depth, false)
	}
	// The run reads as active until it has recorded its end and reported a
	// source change waiting for a complete index.
	finishCtx := context.WithoutCancel(ctx)
	s.end(finishCtx, ctx, source, outcome)
	next := s.forget(source.SourceID, run)
	if next == nil || ctx.Err() != nil {
		// A run stopped on request drops its queued root listing; one cut
		// short by a shutdown leaves the root to the next start.
		return
	}
	if err := s.listRoot(finishCtx, *next, true); err != nil && !errors.Is(err, ErrSettingsChanged) {
		slog.Warn("openlist root listing did not start", "source_id", source.SourceID, "error", err)
	}
}

// end records how a run ended and settles a source change waiting for a
// complete index.
func (s *Store) end(ctx, runCtx context.Context, source RunSource, outcome runOutcome) {
	if err := s.finish(ctx, source, runCtx, outcome); err != nil {
		slog.Error("openlist index run was not recorded", "source_id", source.SourceID, "error", err)
		return
	}
	if runCtx.Err() != nil && !errors.Is(context.Cause(runCtx), ErrRunStopped) {
		// A shutdown: the run resumes on the next start.
		return
	}
	if err := s.Settle(ctx, source.Scope); err != nil {
		slog.Error("openlist index completion was not settled", "source_id", source.SourceID, "error", err)
	}
}

// finish records how a run ended. A run cancelled by a shutdown keeps its
// run fields, so the next start resumes it.
func (s *Store) finish(ctx context.Context, source RunSource, runCtx context.Context, outcome runOutcome) error {
	cause := context.Cause(runCtx)
	stopped := errors.Is(cause, ErrRunStopped)
	if runCtx.Err() != nil && !stopped {
		return nil
	}
	lastStatus, stopReason := "", any(nil)
	switch {
	case stopped:
		lastStatus, stopReason = "stopped", StopCanceled
	case outcome.stopKind != "":
		lastStatus, stopReason = "failed", outcome.stopKind
	case outcome.err != nil:
		slog.Error("openlist index run failed", "source_id", source.SourceID, "error", outcome.err)
		lastStatus, stopReason = "failed", ErrorUnavailable
	}
	status, _, err := s.status(ctx, source.Scope)
	if err != nil {
		return err
	}
	completeAt := any(nil)
	if status == IndexComplete {
		completeAt = s.stamp()
	}
	if lastStatus == "" {
		lastStatus = "incomplete"
		if status == IndexComplete {
			lastStatus = "complete"
		}
	}
	_, err = s.db.ExecContext(ctx, `UPDATE openlist_index_state SET last_status = ?, stop_reason = ?,
		last_complete_at = COALESCE(?, last_complete_at),
		run_kind = NULL, run_path = NULL, run_recursive = 0, run_started_at = NULL
		WHERE file_source_id = ? AND scope_key = ?`, lastStatus, stopReason, completeAt, source.SourceID, source.Key)
	return err
}

// sweep lists a subtree level by level. A continue lists the folders that are
// pending or failed; a refresh lists every folder, skipping those a resumed
// refresh already listed. Folders a listing adds are listed at their level.
func (r *runner) sweep(ctx context.Context, depth int) runOutcome {
	condition, args := subtreeRange("path", r.request.Path)
	filter := ` AND (attempted_at IS NULL OR attempted_at < ?)`
	filterArgs := []any{r.resumedAt}
	if r.request.Kind == RunContinue {
		filter = ` AND status IN ('pending', 'failed')`
		filterArgs = nil
	}
	selection := ` FROM openlist_index_dir WHERE file_source_id = ? AND ` + condition + filter
	selectionArgs := append(append([]any{r.source.SourceID}, args...), filterArgs...)
	var pending int
	if err := r.store.db.QueryRowContext(ctx, `SELECT COUNT(*)`+selection, selectionArgs...).Scan(&pending); err != nil {
		return runOutcome{err: err}
	}
	r.store.update(r.run, func(run *activeRun) { run.progress.DirsPending = pending })
	for level := depth; level < r.source.Depth; level++ {
		paths, err := r.levelPaths(ctx, selection, selectionArgs, level)
		if err != nil {
			return runOutcome{err: err}
		}
		for _, dir := range paths {
			if outcome := r.listOne(ctx, dir, level, true); outcome.stopKind != "" || outcome.err != nil {
				return outcome
			}
		}
	}
	return runOutcome{}
}

func (r *runner) levelPaths(ctx context.Context, selection string, args []any, level int) ([]string, error) {
	rows, err := r.store.db.QueryContext(ctx, `SELECT path`+selection+` AND depth = ? ORDER BY path`, append(args, level)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	paths := []string{}
	for rows.Next() {
		var dir string
		if err := rows.Scan(&dir); err != nil {
			return nil, err
		}
		paths = append(paths, dir)
	}
	return paths, rows.Err()
}

// listOne lists one folder and writes what it found. A failed listing marks
// the folder failed and the run goes on, unless the failure means the source
// stopped answering. A listing that holds nothing fails too, as unavailable,
// for the root or a folder that held work folders or folders, unless the run
// accepts it (see RunRequest.AcceptEmpty): a storage whose disk is not
// mounted lists that way, and its works are not gone. counted adds the
// folders the listing finds to the run's pending count, for a run that will
// list them.
func (r *runner) listOne(ctx context.Context, dir string, depth int, counted bool) runOutcome {
	if err := ctx.Err(); err != nil {
		return runOutcome{err: err}
	}
	r.store.update(r.run, func(run *activeRun) { run.current = dir })
	defer r.store.update(r.run, func(run *activeRun) { run.current = "" })
	entries, refreshed, err := r.list(ctx, dir)
	if ctx.Err() != nil {
		return runOutcome{err: ctx.Err()}
	}
	if err == nil && len(entries) == 0 && (!r.request.AcceptEmpty || dir != r.request.Path) {
		populated, popErr := r.store.populated(ctx, r.source.Scope, dir)
		if popErr != nil {
			return runOutcome{err: popErr}
		}
		if populated {
			err = errEmptyListing
		}
	}
	if err != nil {
		kind, stops := ClassifyError(err)
		slog.Warn("openlist index listing failed", "source_id", r.source.SourceID, "path", dir, "kind", kind, "error", err)
		if kind == ErrorNotFound {
			gone, outcome := r.settleMissing(ctx, dir, depth, counted)
			if gone || outcome.stopKind != "" || outcome.err != nil {
				return outcome
			}
		}
		if markErr := r.store.markFailed(ctx, r.source.SourceID, dir, kind); markErr != nil {
			return runOutcome{err: markErr}
		}
		r.store.update(r.run, func(run *activeRun) {
			run.progress.DirsFailed++
			run.progress.DirsPending = max(run.progress.DirsPending-1, 0)
		})
		r.streak++
		if stops || r.streak >= maxFailureStreak {
			return runOutcome{stopKind: kind}
		}
		return runOutcome{}
	}
	r.streak = 0
	if r.refresh && !r.refreshKnown {
		r.refreshKnown = true
		if !refreshed {
			r.refresh = false
		}
		if _, err := r.store.db.ExecContext(ctx, `UPDATE openlist_index_state SET refresh_accepted = ? WHERE file_source_id = ?`,
			refreshed, r.source.SourceID); err != nil {
			return runOutcome{err: err}
		}
	}
	newWorks, newDirs, err := r.store.apply(ctx, r.source.Scope, dir, depth, entries)
	if errors.Is(err, errTooManyDirs) {
		slog.Warn("openlist index reached its folder bound", "source_id", r.source.SourceID, "bound", MaxIndexDirectories)
		return runOutcome{stopKind: ErrorTooLarge}
	}
	if err != nil {
		return runOutcome{err: err}
	}
	r.store.update(r.run, func(run *activeRun) {
		run.progress.DirsListed++
		run.progress.WorksFound += newWorks
		run.progress.DirsPending = max(run.progress.DirsPending-1, 0)
		if counted {
			run.progress.DirsPending += newDirs
		}
	})
	return runOutcome{}
}

// settleMissing settles a folder the server answered as missing. A folder
// that is gone leaves the index only through a listing that no longer holds
// it, so the nearest ancestor the server still answers for is listed and
// written: one that lacks the branch drops it with its subtree, and the run
// goes on as if the folder had been listed. Otherwise the folder stays to be
// marked failed, as when its storage is down.
func (r *runner) settleMissing(ctx context.Context, dir string, depth int, counted bool) (gone bool, outcome runOutcome) {
	if depth == 0 {
		return false, runOutcome{}
	}
	// A listing earlier in this run may have dropped it already, with the
	// rest of a branch the server no longer has.
	if indexed, err := r.store.hasDir(ctx, r.source.SourceID, dir); err != nil || !indexed {
		if err == nil {
			r.store.update(r.run, func(run *activeRun) { run.progress.DirsPending = max(run.progress.DirsPending-1, 0) })
		}
		return err == nil, runOutcome{err: err}
	}
	listing, found, err := listNearestAncestor(ctx, func(ctx context.Context, dir string) ([]Entry, error) {
		entries, _, err := r.list(ctx, dir)
		return entries, err
	}, r.source.Root, dir)
	if ctx.Err() != nil {
		return false, runOutcome{err: ctx.Err()}
	}
	if err != nil || !found || !listing.dropsChild() {
		return false, runOutcome{}
	}
	newWorks, newDirs, err := r.store.apply(ctx, r.source.Scope, listing.Dir, depth-listing.Levels, listing.Entries)
	if errors.Is(err, errTooManyDirs) {
		slog.Warn("openlist index reached its folder bound", "source_id", r.source.SourceID, "bound", MaxIndexDirectories)
		return false, runOutcome{stopKind: ErrorTooLarge}
	}
	if err != nil {
		return false, runOutcome{err: err}
	}
	r.streak = 0
	r.store.update(r.run, func(run *activeRun) {
		run.progress.WorksFound += newWorks
		run.progress.DirsPending = max(run.progress.DirsPending-1, 0)
		if counted {
			run.progress.DirsPending += newDirs
		}
	})
	return true, runOutcome{}
}

func (r *runner) list(ctx context.Context, dir string) ([]Entry, bool, error) {
	if r.refresh {
		return r.source.Lister.ListRefreshed(ctx, dir)
	}
	entries, err := r.source.Lister.List(ctx, dir)
	return entries, false, err
}

// populated reports whether an empty listing of a folder would empty a
// folder that is not empty: the root, which a source is not set up to list
// as empty, or a folder the index holds work folders or folders in.
func (s *Store) populated(ctx context.Context, scope Scope, dir string) (bool, error) {
	if dir == scope.Root {
		return true, nil
	}
	var held bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM openlist_index_dir WHERE file_source_id = ? AND parent_path = ?)
		OR EXISTS (SELECT 1 FROM openlist_index_work WHERE file_source_id = ? AND parent_path = ?)`,
		scope.SourceID, dir, scope.SourceID, dir).Scan(&held)
	return held, err
}

func (s *Store) markFailed(ctx context.Context, sourceID int64, dir, kind string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?, error_kind = ?, attempted_at = ?
		WHERE file_source_id = ? AND path = ?`, DirFailed, kind, s.stamp(), sourceID, dir)
	return err
}

// apply writes one folder's listing in short transactions and marks the
// folder listed last. It replaces in place: the folder's old rows stay
// readable while the new ones are written, and only then are the children the
// listing no longer has deleted, with their subtrees. Folders it adds are
// pending; folders it already had keep their status. It reports how many
// work folders and folders it added.
func (s *Store) apply(ctx context.Context, scope Scope, dir string, depth int, entries []Entry) (int, int, error) {
	works, dirs := listedChildren(dir, entries)
	if depth+1 >= scope.Depth {
		// Folders at the depth bound are not listed, so they are not kept.
		dirs = nil
	}
	existingDirs, err := s.childPaths(ctx, "openlist_index_dir", scope.SourceID, dir)
	if err != nil {
		return 0, 0, err
	}
	existingWorks, err := s.childPaths(ctx, "openlist_index_work", scope.SourceID, dir)
	if err != nil {
		return 0, 0, err
	}
	listedDirs := map[string]bool{}
	newDirs := []string{}
	for _, child := range dirs {
		listedDirs[child] = true
		if !existingDirs[child] {
			newDirs = append(newDirs, child)
		}
	}
	if len(newDirs) > 0 {
		var total int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM openlist_index_dir WHERE file_source_id = ?`, scope.SourceID).Scan(&total); err != nil {
			return 0, 0, err
		}
		if total+len(newDirs) > MaxIndexDirectories {
			return 0, 0, errTooManyDirs
		}
	}
	listedWorks := map[string]bool{}
	newWorks := 0
	for _, work := range works {
		listedWorks[work.Path] = true
		if !existingWorks[work.Path] {
			newWorks++
		}
	}
	for start := 0; start < len(works); start += writeBatchSize {
		if err := s.writeWorks(ctx, scope.SourceID, dir, works[start:min(start+writeBatchSize, len(works))]); err != nil {
			return 0, 0, err
		}
	}
	for start := 0; start < len(newDirs); start += writeBatchSize {
		if err := s.addDirs(ctx, scope.SourceID, dir, depth+1, newDirs[start:min(start+writeBatchSize, len(newDirs))]); err != nil {
			return 0, 0, err
		}
	}
	goneWorks := []string{}
	for workPath := range existingWorks {
		if !listedWorks[workPath] {
			goneWorks = append(goneWorks, workPath)
		}
	}
	for start := 0; start < len(goneWorks); start += writeBatchSize {
		if err := s.dropWorks(ctx, scope.SourceID, goneWorks[start:min(start+writeBatchSize, len(goneWorks))]); err != nil {
			return 0, 0, err
		}
	}
	for child := range existingDirs {
		if !listedDirs[child] {
			if err := s.dropSubtree(ctx, scope.SourceID, child); err != nil {
				return 0, 0, err
			}
		}
	}
	stamp := s.stamp()
	_, err = s.db.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?, error_kind = NULL, listed_at = ?, attempted_at = ?,
		dir_count = ?, work_count = ? WHERE file_source_id = ? AND path = ?`,
		DirListed, stamp, stamp, len(dirs), len(works), scope.SourceID, dir)
	return newWorks, len(newDirs), err
}

func (s *Store) childPaths(ctx context.Context, table string, sourceID int64, dir string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path FROM `+table+` WHERE file_source_id = ? AND parent_path = ?`, sourceID, dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	paths := map[string]bool{}
	for rows.Next() {
		var child string
		if err := rows.Scan(&child); err != nil {
			return nil, err
		}
		paths[child] = true
	}
	return paths, rows.Err()
}

func (s *Store) writeWorks(ctx context.Context, sourceID int64, dir string, works []WorkFolder) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	upsert, err := tx.PrepareContext(ctx, `
		INSERT INTO openlist_index_work (file_source_id, path, parent_path, code, name, modified_at, remote_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(file_source_id, path) DO UPDATE SET
			parent_path = excluded.parent_path, code = excluded.code, name = excluded.name,
			modified_at = excluded.modified_at, remote_id = excluded.remote_id`)
	if err != nil {
		return err
	}
	defer func() { _ = upsert.Close() }()
	for _, work := range works {
		var modified any
		if !work.Modified.IsZero() {
			modified = work.Modified.UTC().Format(time.RFC3339)
		}
		if _, err := upsert.ExecContext(ctx, sourceID, work.Path, dir, work.Code, work.Name, modified, WorkID(work.Code)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) addDirs(ctx context.Context, sourceID int64, dir string, depth int, paths []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	insert, err := tx.PrepareContext(ctx, `INSERT INTO openlist_index_dir (file_source_id, path, parent_path, depth, status)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(file_source_id, path) DO NOTHING`)
	if err != nil {
		return err
	}
	defer func() { _ = insert.Close() }()
	for _, child := range paths {
		if _, err := insert.ExecContext(ctx, sourceID, child, dir, depth, DirPending); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) dropWorks(ctx context.Context, sourceID int64, paths []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, workPath := range paths {
		if _, err := tx.ExecContext(ctx, `DELETE FROM openlist_index_work WHERE file_source_id = ? AND path = ?`, sourceID, workPath); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dropSubtree deletes a folder the server no longer lists and everything
// below it.
func (s *Store) dropSubtree(ctx context.Context, sourceID int64, dir string) error {
	condition, args := subtreeRange("path", dir)
	args = append([]any{sourceID}, args...)
	if err := s.execInBatches(ctx, `DELETE FROM openlist_index_work WHERE rowid IN (
		SELECT rowid FROM openlist_index_work WHERE file_source_id = ? AND `+condition+` LIMIT ?)`, args...); err != nil {
		return err
	}
	return s.execInBatches(ctx, `DELETE FROM openlist_index_dir WHERE rowid IN (
		SELECT rowid FROM openlist_index_dir WHERE file_source_id = ? AND `+condition+` LIMIT ?)`, args...)
}

// SignInError reports that the server refused or could not complete a
// sign-in.
type SignInError struct{ Err error }

func (err *SignInError) Error() string { return "sign in to openlist: " + err.Err.Error() }

func (err *SignInError) Unwrap() error { return err.Err }

// ClassifyError names the kind of a listing failure, and whether it stops a
// run: a refused sign-in or session, and an origin that asked to retry later,
// fail every folder that follows.
func ClassifyError(err error) (kind string, stopsRun bool) {
	var statusErr StatusError
	hasStatus := errors.As(err, &statusErr)
	var signIn *SignInError
	var timeout interface{ Timeout() bool }
	switch {
	case errors.Is(err, ErrRateLimited):
		return ErrorRateLimited, true
	case hasStatus && (statusErr.Code == http.StatusTooManyRequests || statusErr.Code >= 500):
		return ErrorRateLimited, true
	case IsUnauthorized(err):
		return ErrorUnauthorized, true
	case errors.As(err, &signIn) && signInRefused(signIn.Err):
		return ErrorUnauthorized, true
	case isForbidden(err):
		return ErrorForbidden, false
	case IsNotFound(err):
		return ErrorNotFound, false
	case errors.Is(err, ErrTooLarge) || errors.Is(err, ErrResponseTooLarge):
		return ErrorTooLarge, false
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()):
		return ErrorTimeout, false
	}
	return ErrorUnavailable, false
}

// signInRefused reports a sign-in the server answered with a refusal, not one
// that could not reach it.
func signInRefused(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return true
	}
	var statusErr StatusError
	return errors.As(err, &statusErr) && statusErr.Code >= 400 && statusErr.Code < 500 && statusErr.Code != http.StatusTooManyRequests
}
