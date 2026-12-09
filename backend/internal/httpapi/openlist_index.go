package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// An OpenList source's index is kept by openlist.Store: a directory tree
// with a status per folder, read folder by folder in the background and kept
// until the source's settings change. Saving a source lists only its root;
// Settings' index panel lists the rest, refreshes it, and shows each folder's
// status. This file is that panel's API and the settings changes that reach
// the index.

const (
	// openListIndexStartupDelay lets startup settle before interrupted runs
	// resume.
	openListIndexStartupDelay = time.Minute
	// openListIndexStopWait bounds how long a stop request waits for the run
	// to end, so its answer shows the run stopped.
	openListIndexStopWait = 5 * time.Second
	// openListIndexDefaultPageSize and openListIndexMaxPageSize bound a page
	// of a folder's work folders.
	openListIndexDefaultPageSize = 50
	openListIndexMaxPageSize     = 200
)

var errOpenListIndexSourceNotUsable = &requestError{
	status: http.StatusConflict, code: "source_not_usable", message: "the source is not an enabled OpenList source",
}

var errOpenListIndexRunActive = &requestError{
	status: http.StatusConflict, code: "index_run_active", message: "an index run of the source is already active",
}

var errOpenListIndexSourceChanged = &requestError{
	status: http.StatusConflict, code: "source_changed", message: "the source was saved while the run was asked; try again",
}

var errOpenListIndexDirNotFound = &requestError{
	status: http.StatusNotFound, code: "not_found", message: "the folder is not in the source's index",
}

// openListIndexSource reads the OpenList source a panel request names, for a
// caller who may manage sources. A source of another type is not usable.
func (s *Server) openListIndexSource(w http.ResponseWriter, r *http.Request) (remoteSourceForUse, bool) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return remoteSourceForUse{}, false
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return remoteSourceForUse{}, false
	}
	source, err := s.loadRemoteSourceForUse(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
		return remoteSourceForUse{}, false
	}
	if err != nil {
		writeError(w, err)
		return remoteSourceForUse{}, false
	}
	if source.SourceType != sourceTypeOpenList {
		writeError(w, errOpenListIndexSourceNotUsable)
		return remoteSourceForUse{}, false
	}
	return source, true
}

// getOpenListIndex answers the source's index state with its active run.
func (s *Server) getOpenListIndex(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	s.writeOpenListIndexState(w, r.Context(), source, http.StatusOK)
}

func (s *Server) writeOpenListIndexState(w http.ResponseWriter, ctx context.Context, source remoteSourceForUse, status int) {
	state, err := s.openListIndex.State(ctx, openListScope(source))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, state)
}

// getOpenListIndexDir answers one folder of the index, the root without a
// path, and its child folders by name.
func (s *Server) getOpenListIndexDir(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	scope := openListScope(source)
	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = scope.Root
	}
	dir, children, err := s.openListIndex.Dir(r.Context(), scope, dirPath)
	if errors.Is(err, openlist.ErrDirNotIndexed) {
		writeError(w, errOpenListIndexDirNotFound)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "children": children})
}

// getOpenListIndexWorks answers a page of the work folders directly in one
// folder of the index.
func (s *Server) getOpenListIndexWorks(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	scope := openListScope(source)
	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = scope.Root
	}
	page := max(queryInt(r, "page", 1), 1)
	pageSize := queryInt(r, "pageSize", openListIndexDefaultPageSize)
	if pageSize < 1 || pageSize > openListIndexMaxPageSize {
		pageSize = openListIndexDefaultPageSize
	}
	works, total, err := s.openListIndex.DirWorks(r.Context(), scope, dirPath, (page-1)*pageSize, pageSize)
	if errors.Is(err, openlist.ErrDirNotIndexed) {
		writeError(w, errOpenListIndexDirNotFound)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"works": works, "total": total, "page": page, "pageSize": pageSize})
}

type openListIndexRunRequest struct {
	Action    string `json:"action"`
	Path      string `json:"path"`
	Recursive bool   `json:"recursive"`
}

// startOpenListIndexRun starts a run of an enabled source's index in the
// background: continue lists the folders not listed yet, of the whole index
// or one subtree; refresh lists one folder again, or its whole subtree;
// rebuild lists every folder again. A one-folder refresh takes the
// interactive request lane, so it answers at once; every other run takes the
// paced crawl lane.
func (s *Server) startOpenListIndexRun(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	var request openListIndexRunRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid index run request", false)
		return
	}
	run := openlist.RunRequest{Path: request.Path, Recursive: request.Recursive}
	switch request.Action {
	case "continue":
		run.Kind = openlist.RunContinue
	case "refresh":
		if request.Path == "" {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "a refresh needs a folder path", false)
			return
		}
		run.Kind = openlist.RunRefresh
		// A folder someone refreshes alone may be written as empty: that
		// is how a folder whose works were all removed is settled, while
		// every other run keeps the works of a folder that suddenly lists
		// empty, as a storage whose disk is not mounted does.
		run.AcceptEmpty = !request.Recursive
	case "rebuild":
		run = openlist.RunRequest{Kind: openlist.RunRebuild}
	default:
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "action must be continue, refresh, or rebuild", false)
		return
	}
	if !source.Enabled {
		writeError(w, errOpenListIndexSourceNotUsable)
		return
	}
	class := sourceRequestCrawl
	if run.Kind == openlist.RunRefresh && !run.Recursive {
		class = sourceRequestInteractive
	}
	runSource, err := s.openListRunSource(source, class)
	if err != nil {
		writeError(w, errOpenListIndexSourceNotUsable)
		return
	}
	// The run's own requests outlive this one; only its start is part of it.
	// The source was read by this request, so its settings are brought to
	// the index first, which mends an index a failed save left behind.
	ctx := context.WithoutCancel(r.Context())
	if _, err := s.openListIndex.Configure(ctx, runSource.Scope); err != nil {
		writeError(w, err)
		return
	}
	err = s.openListIndex.Start(ctx, runSource, run)
	switch {
	case errors.Is(err, openlist.ErrRunActive):
		writeError(w, errOpenListIndexRunActive)
		return
	case errors.Is(err, openlist.ErrSettingsChanged):
		writeError(w, errOpenListIndexSourceChanged)
		return
	case errors.Is(err, openlist.ErrDirNotIndexed):
		writeError(w, errOpenListIndexDirNotFound)
		return
	case err != nil:
		writeError(w, err)
		return
	}
	s.writeOpenListIndexState(w, r.Context(), source, http.StatusAccepted)
}

// stopOpenListIndexRun stops the source's active run, if any. What it wrote
// stays; folders it did not list stay pending.
func (s *Server) stopOpenListIndexRun(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	s.openListIndex.Stop(source.ID, openListIndexStopWait)
	s.writeOpenListIndexState(w, r.Context(), source, http.StatusOK)
}

// openListIndexSummary is an OpenList source's index at a glance, for the
// source list.
func (s *Server) openListIndexSummary(ctx context.Context, record filesource.Record) (*openlist.Summary, error) {
	summary, err := s.openListIndex.Summary(ctx, openListScopeOf(record.ID, record.Endpoint.APIURL, record.Credential.Username, record.Config))
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

// remoteWorksIndexSummary is the index summary a source tab shows above the
// works of a source without a catalog, or nil for a source with one. It names
// no path. A summary that cannot be read is left out rather than failing the
// page.
func (s *Server) remoteWorksIndexSummary(ctx context.Context, source remoteSourceForUse) *openlist.Summary {
	if source.SourceType != sourceTypeOpenList {
		return nil
	}
	summary, err := s.openListIndex.Summary(ctx, openListScope(source))
	if err != nil {
		slog.Warn("openlist index summary could not be read", "source_id", source.ID, "error", err)
		return nil
	}
	return &summary
}

// applyOpenListSettings brings a saved OpenList source's index to its
// settings and reports what changed: another address, username, or root
// drops the index, and another folder depth keeps what is still in scope. A
// password change keeps the index, since it signs the same account in;
// forgetOpenListSource drops the session. A source switched off stops its
// run and keeps its index.
func (s *Server) applyOpenListSettings(ctx context.Context, previous, saved filesource.Record) openlist.Change {
	if saved.SourceType != sourceTypeOpenList {
		return openlist.ChangeNone
	}
	if previous.Enabled && !saved.Enabled {
		s.openListIndex.Stop(saved.ID, 0)
	}
	change, err := s.openListIndex.Configure(ctx, openListScopeOf(saved.ID, saved.Endpoint.APIURL, saved.Credential.Username, saved.Config))
	if err != nil {
		slog.Error("openlist index did not follow the source settings", "source_id", saved.ID, "error", err)
	}
	return change
}

// listOpenListRootSoon lists a source's root in the background, as its
// index's first level, and records the source change reason names, whose work
// check waits for the index to be complete. A source never waits on its
// index: the check is queued once the index is complete, which includes this
// listing of the root, so a source switched back on is not checked against
// the index it kept while it was off. While another run is active the root
// is listed once that run ends (see openlist.Store.ListRootSoon), so the check
// is not left waiting on a root that run already passed. A source saved again
// meanwhile is listed by that save instead. An empty reason records no change.
func (s *Server) listOpenListRootSoon(ctx context.Context, sourceID int64, reason string) {
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		slog.Warn("openlist source could not be read to list its root", "source_id", sourceID, "error", err)
		return
	}
	if source.SourceType != sourceTypeOpenList || !source.Enabled {
		return
	}
	if reason != "" {
		if err := s.openListIndex.MarkRootPending(ctx, openListScope(source)); err != nil {
			slog.Warn("openlist root was not marked for listing", "source_id", sourceID, "error", err)
		}
	}
	runSource, err := s.openListRunSource(source, sourceRequestCrawl)
	if err == nil {
		err = s.openListIndex.ListRootSoon(ctx, runSource)
	}
	if err != nil && !errors.Is(err, openlist.ErrSettingsChanged) {
		slog.Warn("openlist root listing did not start", "source_id", sourceID, "error", err)
	}
	if reason != "" {
		s.awaitOpenListIndex(ctx, source, reason)
	}
}

// refreshOpenListFolderSoon lists one folder of a source's index again in
// the background, as Settings' one-folder refresh does: after a work folder
// it held turned out gone, the listing settles what the folder holds now, and
// the index is complete again. A listing that holds nothing does not settle
// it (see openlist.RunRequest.AcceptEmpty). While another run is active the
// folder stays pending for a later run. The source is read again first, so a
// caller that read it before a save neither refreshes a source switched off
// nor runs under settings the save replaced.
func (s *Server) refreshOpenListFolderSoon(ctx context.Context, sourceID int64, dir string) {
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		slog.Warn("openlist source could not be read to refresh a folder", "source_id", sourceID, "error", err)
		return
	}
	if source.SourceType != sourceTypeOpenList || !source.Enabled {
		return
	}
	runSource, err := s.openListRunSource(source, sourceRequestInteractive)
	if err == nil {
		err = s.openListIndex.Start(ctx, runSource, openlist.RunRequest{Kind: openlist.RunRefresh, Path: dir})
	}
	if err != nil && !errors.Is(err, openlist.ErrRunActive) && !errors.Is(err, openlist.ErrSettingsChanged) &&
		!errors.Is(err, openlist.ErrDirNotIndexed) {
		slog.Warn("openlist folder refresh did not start", "source_id", source.ID, "error", err)
	}
}

// awaitOpenListIndex records a source change whose work check waits for the
// source's index to be complete.
func (s *Server) awaitOpenListIndex(ctx context.Context, source remoteSourceForUse, reason string) {
	if err := s.openListIndex.AwaitComplete(ctx, openListScope(source), reason); err != nil {
		slog.Warn("openlist source change was not recorded", "source_id", source.ID, "error", err)
	}
}

// runOpenListIndexStartup resumes the index runs a shutdown cut short, and
// lists the root of an enabled source that has no index yet, such as one saved
// before indexes were kept, or whose root is not listed, such as one whose
// root listing a shutdown dropped while it waited for another run.
func (s *Server) runOpenListIndexStartup(ctx context.Context) {
	timer := time.NewTimer(openListIndexStartupDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if !s.layoutMigrationActive.Load() {
			break
		}
		timer.Reset(openListIndexStartupDelay)
	}
	records, err := filesource.List(ctx, s.db, filesource.AllSources)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("list openlist sources", "error", err)
		}
		return
	}
	for _, record := range records {
		if record.SourceType != sourceTypeOpenList || !record.Enabled || ctx.Err() != nil {
			continue
		}
		source, err := remoteSourceForUseFrom(record)
		if err != nil {
			continue
		}
		runSource, err := s.openListRunSource(source, sourceRequestCrawl)
		if err != nil {
			continue
		}
		resumed, err := s.openListIndex.Resume(ctx, runSource)
		if err != nil {
			slog.Warn("openlist index run did not resume", "source_id", record.ID, "error", err)
			continue
		}
		if resumed {
			continue
		}
		indexed, err := s.openListIndex.Indexed(ctx, record.ID)
		listed := false
		if err == nil && indexed {
			listed, err = s.openListIndex.RootListed(ctx, runSource.Scope)
		}
		if err != nil || listed {
			continue
		}
		if err := s.openListIndex.Start(ctx, runSource, openlist.RunRequest{Kind: openlist.RunRoot}); err != nil &&
			!errors.Is(err, openlist.ErrRunActive) && !errors.Is(err, openlist.ErrSettingsChanged) {
			slog.Warn("openlist root listing did not start", "source_id", record.ID, "error", err)
		}
	}
}
