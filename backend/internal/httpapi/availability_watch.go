package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/watchpool"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

const (
	availabilityWatchID          = watchpool.ID
	availabilityWatchDisplayName = "Availability Watch"
	availabilityWatchDescription = "Monitor a shared pool of work codes and report when a remote source offers one of them."
	// availabilityWatchMaxTargets bounds the shared pool and one request's
	// target list.
	availabilityWatchMaxTargets = 1000
)

var errAvailabilityWatchRunActive = errors.New("an Availability Watch run is already active")

// availabilityWatchPermissions are what changing or running the watch needs:
// every run refreshes the watched DLsite families before it checks the
// sources. The watch only monitors; a Track or Fetch of an available work
// checks its own remote permission.
var availabilityWatchPermissions = []string{"workflows:run", "metadata:sync"}

type availabilityWatchView struct {
	ID       int64                     `json:"id"`
	SourceID *int64                    `json:"sourceId"`
	Revision int                       `json:"revision"`
	Targets  []availabilityWatchTarget `json:"targets"`
	// IndexSources are the enabled sources that only list which works their
	// server has. The watch checks them beside the remote sources, which the
	// library source list names.
	IndexSources []availabilityWatchIndexSource `json:"indexSources"`
}

type availabilityWatchIndexSource struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"displayName"`
}

type availabilityWatchTarget struct {
	ID                int64  `json:"id"`
	WorkCode          string `json:"workCode"`
	Title             string `json:"title"`
	CoverURL          string `json:"coverUrl"`
	State             string `json:"state"`
	NextCheckAt       string `json:"nextCheckAt"`
	LastCheckedAt     string `json:"lastCheckedAt"`
	LastStatus        string `json:"lastStatus"`
	LastError         string `json:"lastError"`
	AvailableSourceID *int64 `json:"availableSourceId"`
	// AvailableCode is the family edition a source offered.
	AvailableCode string `json:"availableCode"`
	// AvailableHasFiles is true when the available source holds the work's
	// files; without them there is nothing to open, track, or fetch there.
	AvailableHasFiles bool   `json:"availableHasFiles"`
	TrackRunID        *int64 `json:"trackRunId"`
	FetchRunID        *int64 `json:"fetchRunId"`
	// TrackRunStatus and FetchRunStatus are the status of the referenced run,
	// empty when there is none.
	TrackRunStatus string `json:"trackRunStatus"`
	FetchRunStatus string `json:"fetchRunStatus"`
	// InLibrary is true when the watched code or the edition found has files:
	// local, cached, or a tracked remote work's stream or download, the same
	// rule as a ranking's in-library works.
	InLibrary bool `json:"inLibrary"`
	// AddedAt is when the code last entered the pool.
	AddedAt string `json:"addedAt"`
	// ReleaseDate is the watched code's release date when Kikoto knows it.
	ReleaseDate string                          `json:"releaseDate"`
	Family      []availabilityWatchFamilyMember `json:"family"`
}

type availabilityWatchConfigUpdate struct {
	SourceID *int64 `json:"sourceId"`
}

type availabilityWatchTargetsUpdate struct {
	TargetCodes []string `json:"targetCodes"`
}

type availabilityWatchRunResult struct {
	RunID               int64    `json:"runId"`
	JobID               int64    `json:"jobId"`
	Status              string   `json:"status"`
	TargetCount         int      `json:"targetCount"`
	Checked             int      `json:"checked"`
	Ready               int      `json:"ready"`
	NewlyAvailableCodes []string `json:"newlyAvailableCodes"`
	ReadyCodes          []string `json:"readyCodes"`
	Failures            []string `json:"failures"`
}

type availabilityWatchTargetSnapshot struct {
	ID       int64  `json:"id"`
	WorkCode string `json:"workCode"`
	State    string `json:"state"`
	Revision int    `json:"revision"`
}

type availabilityWatchJobPayload struct {
	RequestedByUserID int64                             `json:"requestedByUserId"`
	SourceID          int64                             `json:"sourceId"`
	Targets           []availabilityWatchTargetSnapshot `json:"targets"`
	// ListOnly checks the targets against the stored list of SourceID alone
	// (see checkAvailabilityWatchList).
	ListOnly bool `json:"listOnly,omitempty"`
}

type availabilityWatchExecution struct {
	result    availabilityWatchRunResult
	readySeen map[string]bool
	syncer    dlsiteFamilyMetadataSyncer
	metadata  availabilityWatchFamilyMetadata
	listOnly  bool
}

// availabilityWatchCheckRequest is one check to queue.
type availabilityWatchCheckRequest struct {
	userID  int64
	trigger workflowRunTrigger
	// targetIDs limits the check to these active targets; empty checks the
	// pool.
	targetIDs []int64
	// listSourceID checks the targets against that source's stored list
	// alone, instead of asking the source the watch is set to.
	listSourceID int64
}

type availabilityWatchTargetIDs struct {
	TargetIDs []int64 `json:"targetIds"`
}

func (s *Server) getAvailabilityWatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "workflows:run"); !ok {
		return
	}
	view, err := s.loadAvailabilityWatch(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) updateAvailabilityWatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermissions(w, r, availabilityWatchPermissions...)
	if !ok {
		return
	}
	var payload availabilityWatchConfigUpdate
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	if err := s.validateAvailabilityWatchSource(r.Context(), payload.SourceID); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if payload.SourceID == nil || *payload.SourceID <= 0 {
		payload.SourceID = nil
	}
	if err := s.persistAvailabilityWatchConfig(r.Context(), actor.ID, payload); err != nil {
		writeError(w, err)
		return
	}
	s.writeAvailabilityWatchView(w, r)
}

func (s *Server) updateAvailabilityWatchTargets(w http.ResponseWriter, r *http.Request) {
	s.writeAvailabilityWatchTargets(w, r, true)
}

// addAvailabilityWatchTargets adds codes to the shared pool without
// deactivating targets another user added meanwhile.
func (s *Server) addAvailabilityWatchTargets(w http.ResponseWriter, r *http.Request) {
	s.writeAvailabilityWatchTargets(w, r, false)
}

func (s *Server) writeAvailabilityWatchTargets(w http.ResponseWriter, r *http.Request, replace bool) {
	actor, ok := s.requirePermissions(w, r, availabilityWatchPermissions...)
	if !ok {
		return
	}
	var payload availabilityWatchTargetsUpdate
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	codes, err := normalizeGraphWorkCodes(payload.TargetCodes, availabilityWatchMaxTargets)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if !replace {
		var total int
		if err := s.db.QueryRowContext(r.Context(), `
			SELECT
				(SELECT COUNT(*) FROM availability_watch_target WHERE watch_id = ? AND active = 1)
				+ (SELECT COUNT(*) FROM json_each(?) AS code WHERE NOT EXISTS (
					SELECT 1 FROM availability_watch_target AS target
					WHERE target.watch_id = ? AND target.active = 1 AND target.work_code = code.value
				))
		`, availabilityWatchID, mustJSON(codes), availabilityWatchID).Scan(&total); err != nil {
			writeError(w, err)
			return
		}
		if total > availabilityWatchMaxTargets {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "too many work codes; maximum is 1000", false)
			return
		}
	}
	if err := s.persistAvailabilityWatchTargets(r.Context(), actor.ID, codes, replace); err != nil {
		writeError(w, err)
		return
	}
	s.writeAvailabilityWatchView(w, r)
}

func (s *Server) deleteAvailabilityWatchTarget(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermissions(w, r, availabilityWatchPermissions...); !ok {
		return
	}
	targetID, err := parseInt64PathValue(r, "id")
	if err != nil || targetID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid Availability Watch target id", false)
		return
	}
	result, err := s.db.ExecContext(r.Context(), `
		UPDATE availability_watch_target
		SET active = 0, state = 'disabled', next_check_at = NULL,
			revision = revision + 1, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND watch_id = ? AND active = 1
	`, targetID, availabilityWatchID)
	if err != nil {
		writeError(w, err)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeAPIError(w, http.StatusNotFound, "not_found", "Availability Watch target not found", false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// runAvailabilityWatch checks the whole pool, or only the listed targets, so
// a failed check can be retried without checking the pool again.
func (s *Server) runAvailabilityWatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermissions(w, r, availabilityWatchPermissions...)
	if !ok {
		return
	}
	var payload availabilityWatchTargetIDs
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	if err := validateAvailabilityWatchTargetIDs(payload.TargetIDs, availabilityWatchMaxTargets); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	view, err := s.loadAvailabilityWatch(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	if view.ID == 0 {
		writeAPIError(w, http.StatusConflict, "conflict", "add works to Availability Watch before checking it", false)
		return
	}
	trigger := workflowRunTrigger{Type: "manual", Reason: "manual_run"}
	if len(payload.TargetIDs) > 0 {
		trigger.Reason = "manual_target_check"
	}
	result, err := s.enqueueAvailabilityWatch(r.Context(), actor.ID, trigger, payload.TargetIDs...)
	if errors.Is(err, errAvailabilityWatchRunActive) {
		writeAPIError(w, http.StatusConflict, "conflict", err.Error(), false)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func validateAvailabilityWatchTargetIDs(ids []int64, limit int) error {
	if len(ids) > limit {
		return fmt.Errorf("too many target ids; maximum is %d", limit)
	}
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("invalid Availability Watch target id")
		}
	}
	return nil
}

func (s *Server) writeAvailabilityWatchView(w http.ResponseWriter, r *http.Request) {
	view, err := s.loadAvailabilityWatch(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) validateAvailabilityWatchSource(ctx context.Context, sourceID *int64) error {
	if sourceID == nil || *sourceID <= 0 {
		return nil
	}
	source, err := s.loadRemoteSourceForUse(ctx, *sourceID)
	if err != nil || !source.Enabled || !watchpool.OffersWorks(source.SourceType) {
		return fmt.Errorf("sourceId must identify an enabled compatible remote source")
	}
	return nil
}

func (s *Server) persistAvailabilityWatchConfig(ctx context.Context, userID int64, payload availabilityWatchConfigUpdate) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO availability_watch (id, configured_by_user_id, source_id)
		VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			configured_by_user_id = excluded.configured_by_user_id,
			source_id = excluded.source_id,
			revision = availability_watch.revision + 1,
			updated_at = CURRENT_TIMESTAMP
	`, availabilityWatchID, userID, payload.SourceID)
	return err
}

func (s *Server) persistAvailabilityWatchTargets(ctx context.Context, userID int64, codes []string, replace bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO availability_watch (id, configured_by_user_id)
		VALUES (?, ?)
		ON CONFLICT(id) DO NOTHING
	`, availabilityWatchID, userID); err != nil {
		return err
	}
	// A removed code that is added again starts over, with a new added time.
	for _, code := range codes {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO availability_watch_target (watch_id, work_code, active, state, next_check_at)
			VALUES (?, ?, 1, 'monitoring', CURRENT_TIMESTAMP)
			ON CONFLICT(watch_id, work_code) DO UPDATE SET
				active = 1,
				state = CASE WHEN availability_watch_target.active = 0 THEN 'monitoring' ELSE availability_watch_target.state END,
				next_check_at = CASE WHEN availability_watch_target.active = 0 THEN CURRENT_TIMESTAMP ELSE availability_watch_target.next_check_at END,
				last_status = CASE WHEN availability_watch_target.active = 0 THEN '' ELSE availability_watch_target.last_status END,
				last_error = CASE WHEN availability_watch_target.active = 0 THEN '' ELSE availability_watch_target.last_error END,
				available_source_id = CASE WHEN availability_watch_target.active = 0 THEN NULL ELSE availability_watch_target.available_source_id END,
				available_code = CASE WHEN availability_watch_target.active = 0 THEN '' ELSE availability_watch_target.available_code END,
				track_run_id = CASE WHEN availability_watch_target.active = 0 THEN NULL ELSE availability_watch_target.track_run_id END,
				fetch_run_id = CASE WHEN availability_watch_target.active = 0 THEN NULL ELSE availability_watch_target.fetch_run_id END,
				revision = availability_watch_target.revision + CASE WHEN availability_watch_target.active = 0 THEN 1 ELSE 0 END,
				created_at = CASE WHEN availability_watch_target.active = 0 THEN CURRENT_TIMESTAMP ELSE availability_watch_target.created_at END,
				updated_at = CASE WHEN availability_watch_target.active = 0 THEN CURRENT_TIMESTAMP ELSE availability_watch_target.updated_at END
		`, availabilityWatchID, code); err != nil {
			return err
		}
	}
	if !replace {
		return tx.Commit()
	}
	if len(codes) == 0 {
		_, err = tx.ExecContext(ctx, `
			UPDATE availability_watch_target
			SET active = 0, state = 'disabled', next_check_at = NULL,
				revision = revision + 1, updated_at = CURRENT_TIMESTAMP
			WHERE watch_id = ? AND active = 1
		`, availabilityWatchID)
	} else {
		args := []any{availabilityWatchID}
		placeholders := make([]string, len(codes))
		for index, code := range codes {
			placeholders[index] = "?"
			args = append(args, code)
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE availability_watch_target
			SET active = 0, state = 'disabled', next_check_at = NULL,
				revision = revision + 1, updated_at = CURRENT_TIMESTAMP
			WHERE watch_id = ? AND active = 1 AND work_code NOT IN (`+strings.Join(placeholders, ",")+`)
		`, args...)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) loadAvailabilityWatch(ctx context.Context) (availabilityWatchView, error) {
	view := availabilityWatchView{Targets: []availabilityWatchTarget{}, IndexSources: []availabilityWatchIndexSource{}}
	indexSources, err := s.dltree.EnabledSources(ctx)
	if err != nil {
		return view, err
	}
	for _, source := range indexSources {
		view.IndexSources = append(view.IndexSources, availabilityWatchIndexSource{ID: source.SourceID, DisplayName: source.DisplayName})
	}
	var sourceID sql.NullInt64
	err = s.db.QueryRowContext(ctx, `
		SELECT id, source_id, revision FROM availability_watch WHERE id = ?
	`, availabilityWatchID).Scan(&view.ID, &sourceID, &view.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	if sourceID.Valid {
		view.SourceID = &sourceID.Int64
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT target.id, target.work_code, target.state, COALESCE(target.next_check_at, ''),
			COALESCE(target.last_checked_at, ''), target.last_status, target.last_error,
			target.available_source_id, target.available_code, `+watchpool.HasFilesSQL+`, target.track_run_id, target.fetch_run_id,
			COALESCE(track_run.status, ''), COALESCE(fetch_run.status, ''),
			`+watchpool.InLibrarySQL+`, target.created_at,
			COALESCE((SELECT release_date FROM work WHERE work.primary_code = target.work_code), ''),
			COALESCE((SELECT title FROM work WHERE work.primary_code = target.work_code), '')
		FROM availability_watch_target AS target
		LEFT JOIN workflow_run AS track_run ON track_run.id = target.track_run_id
		LEFT JOIN workflow_run AS fetch_run ON fetch_run.id = target.fetch_run_id
		WHERE target.watch_id = ? AND target.active = 1
		ORDER BY target.created_at DESC, target.id DESC
	`, availabilityWatchID)
	if err != nil {
		return view, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var target availabilityWatchTarget
		var availableSourceID, trackRunID, fetchRunID sql.NullInt64
		if err := rows.Scan(
			&target.ID, &target.WorkCode, &target.State, &target.NextCheckAt, &target.LastCheckedAt, &target.LastStatus,
			&target.LastError, &availableSourceID, &target.AvailableCode, &target.AvailableHasFiles, &trackRunID, &fetchRunID,
			&target.TrackRunStatus, &target.FetchRunStatus, &target.InLibrary, &target.AddedAt, &target.ReleaseDate,
			&target.Title,
		); err != nil {
			return view, err
		}
		if availableSourceID.Valid {
			target.AvailableSourceID = &availableSourceID.Int64
		}
		if trackRunID.Valid {
			target.TrackRunID = &trackRunID.Int64
		}
		if fetchRunID.Valid {
			target.FetchRunID = &fetchRunID.Int64
		}
		target.Family = []availabilityWatchFamilyMember{}
		view.Targets = append(view.Targets, target)
	}
	if err := rows.Err(); err != nil {
		return view, err
	}
	_ = rows.Close()
	families, err := s.loadWatchedFamilies(ctx)
	if err != nil {
		return view, err
	}
	for index := range view.Targets {
		target := &view.Targets[index]
		// The family names the work; a code without family metadata keeps its
		// own work's title when the library has one.
		if family := families[target.WorkCode]; family != nil {
			target.Family = family
			target.Title = firstNonBlankTrimmed(availabilityWatchFamilyTitle(target.WorkCode, family), target.Title)
			target.CoverURL = s.availabilityWatchFamilyCover(target.WorkCode, family)
		} else {
			target.CoverURL = s.coverURL(target.WorkCode)
		}
	}
	return view, nil
}

// activeAvailabilityWatchCodes returns which of the codes the shared pool
// watches: an active target names the code or another edition of its family,
// since a target is available when any edition of its family is.
func (s *Server) activeAvailabilityWatchCodes(ctx context.Context, codes []string) (map[string]bool, error) {
	watched := map[string]bool{}
	if len(codes) == 0 {
		return watched, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		WITH requested(code) AS (SELECT DISTINCT UPPER(value) FROM json_each(?)),
		target(code) AS (
			SELECT UPPER(work_code) FROM availability_watch_target WHERE watch_id = ? AND active = 1
		),
		member(logical_work_id, code) AS (
			SELECT logical_work_id, UPPER(primary_code) FROM work_edition
			UNION
			SELECT logical_work_id, UPPER(primary_code) FROM work_code_alias
		)
		SELECT requested.code FROM requested
		WHERE requested.code IN (SELECT code FROM target)
			OR EXISTS (
				SELECT 1 FROM member AS own
				INNER JOIN member AS other ON other.logical_work_id = own.logical_work_id
				WHERE own.code = requested.code AND other.code IN (SELECT code FROM target)
			)
	`, mustJSON(codes), availabilityWatchID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		watched[code] = true
	}
	return watched, rows.Err()
}

func userHasPermission(user currentUser, permission string) bool {
	for _, item := range user.Permissions {
		if item == permission || item == "system:admin" {
			return true
		}
	}
	return false
}

func normalizeExtensionList(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		value = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "."))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

// enqueueAvailabilityWatch queues a check of the pool, or of the listed
// active targets when targetIDs names some.
func (s *Server) enqueueAvailabilityWatch(ctx context.Context, userID int64, trigger workflowRunTrigger, targetIDs ...int64) (availabilityWatchRunResult, error) {
	return s.enqueueAvailabilityWatchCheck(ctx, availabilityWatchCheckRequest{userID: userID, trigger: trigger, targetIDs: targetIDs})
}

func (s *Server) enqueueAvailabilityWatchCheck(ctx context.Context, request availabilityWatchCheckRequest) (availabilityWatchRunResult, error) {
	trigger, targetIDs := request.trigger, request.targetIDs
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return availabilityWatchRunResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var sourceID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT source_id FROM availability_watch WHERE id = ?
	`, availabilityWatchID).Scan(&sourceID); err != nil {
		return availabilityWatchRunResult{}, err
	}
	var activeRuns int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM workflow_run
		WHERE workflow_code = 'availability_watch' AND status IN ('queued', 'running')
	`).Scan(&activeRuns); err != nil {
		return availabilityWatchRunResult{}, err
	}
	if activeRuns > 0 {
		return availabilityWatchRunResult{}, errAvailabilityWatchRunActive
	}
	subset := len(targetIDs) > 0
	rows, err := tx.QueryContext(ctx, `
		SELECT id, work_code, state, revision
		FROM availability_watch_target
		WHERE watch_id = ? AND active = 1
			AND (? = 0 OR id IN (SELECT value FROM json_each(?)))
		ORDER BY id
		LIMIT 1000
	`, availabilityWatchID, subset, mustJSON(targetIDs))
	if err != nil {
		return availabilityWatchRunResult{}, err
	}
	targets := []availabilityWatchTargetSnapshot{}
	for rows.Next() {
		var target availabilityWatchTargetSnapshot
		if err := rows.Scan(&target.ID, &target.WorkCode, &target.State, &target.Revision); err != nil {
			_ = rows.Close()
			return availabilityWatchRunResult{}, err
		}
		targets = append(targets, target)
	}
	if err := rows.Close(); err != nil {
		return availabilityWatchRunResult{}, err
	}
	payload := availabilityWatchJobPayload{RequestedByUserID: request.userID, Targets: targets}
	if sourceID.Valid {
		payload.SourceID = sourceID.Int64
	}
	if request.listSourceID > 0 {
		payload.SourceID, payload.ListOnly = request.listSourceID, true
	}
	definitionID, err := workflow.EnsureDefinition(ctx, tx, "availability_watch", availabilityWatchDisplayName, availabilityWatchDescription, availabilityWatchDefinition())
	if err != nil {
		return availabilityWatchRunResult{}, err
	}
	result := availabilityWatchRunResult{Status: "queued", TargetCount: len(targets), NewlyAvailableCodes: []string{}, ReadyCodes: []string{}, Failures: []string{}}
	input := map[string]any{"source_id": payload.SourceID, "target_count": len(targets), workflowRunRequesterKey: request.userID}
	if subset {
		input["target_ids"] = targetIDs
	}
	runID, err := workflow.InsertRun(ctx, tx, definitionID, "availability_watch", availabilityWatchDisplayName, "queued", trigger.Type, trigger.Reason, input, result)
	if err != nil {
		return availabilityWatchRunResult{}, err
	}
	if trigger.ID > 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE workflow_run SET trigger_id = ? WHERE id = ?", trigger.ID, runID); err != nil {
			return availabilityWatchRunResult{}, err
		}
	}
	selectName := "Snapshot monitoring pool"
	if subset {
		selectName = "Snapshot selected targets"
	}
	if _, err := workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{
		NodeID: "targets", NodeType: "select_works", DisplayName: selectName, Position: 1,
		Status: "succeeded", Output: map[string]any{"target_count": len(targets)},
	}); err != nil {
		return availabilityWatchRunResult{}, err
	}
	metadataNodeID, err := workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{
		NodeID: "metadata", NodeType: "sync_metadata", DisplayName: "Refresh family metadata", Position: 2,
		Status: "queued", Input: map[string]any{"target_count": len(targets)},
	})
	if err != nil {
		return availabilityWatchRunResult{}, err
	}
	for _, node := range []workflow.NodeRunSpec{
		{NodeID: "check", NodeType: "check_source_availability", DisplayName: "Check family availability", Position: 3, Status: "queued", Input: map[string]any{"source_id": payload.SourceID, "target_count": len(targets)}},
		{NodeID: "ready", NodeType: "filter_candidates", DisplayName: "Filter available works", Position: 4, Status: "queued"},
	} {
		if _, err := workflow.InsertNodeRun(ctx, tx, runID, node); err != nil {
			return availabilityWatchRunResult{}, err
		}
	}
	jobID, err := workflow.InsertJob(ctx, tx, runID, workflow.JobSpec{
		NodeRunID: metadataNodeID, WorkerType: "availability_watch", Status: "queued",
		Priority: workflow.JobPriorityForTrigger(trigger.Type), ResourceKey: "availability:watch", Payload: payload,
		Checkpoint: map[string]any{"phase": "queued"}, Recoverable: false, MaxRetries: 1, ProgressTotal: len(targets),
	})
	if err != nil {
		return availabilityWatchRunResult{}, err
	}
	if err := s.workflowStore.CommitQueuedJob(tx); err != nil {
		return availabilityWatchRunResult{}, err
	}
	result.RunID = runID
	result.JobID = jobID
	return result, nil
}

func availabilityWatchDefinition() map[string]any {
	return map[string]any{"nodes": availabilityWatchNodes()}
}

func availabilityWatchNodes() []map[string]string {
	return []map[string]string{
		{"id": "targets", "type": "select_works", "displayName": "Monitoring pool"},
		{"id": "metadata", "type": "sync_metadata", "displayName": "Refresh family metadata"},
		{"id": "check", "type": "check_source_availability", "displayName": "Check family availability"},
		{"id": "ready", "type": "filter_candidates", "displayName": "Available works"},
	}
}

func (s *Server) executeAvailabilityWatchJob(ctx context.Context, job workflowJobRecord) error {
	defer s.checkUpdatedAvailabilityWatchLists(ctx)
	var payload availabilityWatchJobPayload
	if err := decodeWorkflowJobPayload(job.PayloadJSON, &payload); err != nil {
		s.failJobOrLog(ctx, job, "Availability Watch snapshot is invalid")
		return err
	}
	if payload.RequestedByUserID <= 0 {
		s.failJobOrLog(ctx, job, "Availability Watch requester is unavailable")
		return fmt.Errorf("availability watch requester is unavailable")
	}
	owner, err := s.accountStore.LoadByID(ctx, payload.RequestedByUserID)
	if err != nil {
		s.failJobOrLog(ctx, job, "Availability Watch requester is unavailable")
		return err
	}
	if missing := missingWorkflowGraphPermission(owner.Permissions, availabilityWatchPermissions); missing != "" {
		s.failJobOrLog(ctx, job, "Availability Watch permission is no longer available")
		return fmt.Errorf("availability watch requires permission %s", missing)
	}
	nodeIDs, err := workflow.NodeRunIDs(ctx, s.db, job.RunID)
	if err != nil {
		s.failJobOrLog(ctx, job, err.Error())
		return err
	}
	scope, err := s.availabilityWatchScope(ctx, payload)
	if err != nil {
		s.failJobOrLog(ctx, job, "Availability Watch source health check failed")
		return err
	}
	execution := availabilityWatchExecution{
		result: availabilityWatchRunResult{
			RunID: job.RunID, JobID: job.ID, Status: "succeeded", TargetCount: len(payload.Targets),
			NewlyAvailableCodes: []string{}, ReadyCodes: []string{}, Failures: []string{},
		},
		readySeen: map[string]bool{},
		syncer:    s.newDLsiteMetadataSyncer(ctx),
		listOnly:  payload.ListOnly,
	}
	for index, snapshot := range payload.Targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.executeAvailabilityWatchTarget(ctx, job, snapshot, scope, &execution); err != nil {
			return err
		}
		s.checkpointJobOrLog(ctx, job, "checking", execution.result, index+1, len(payload.Targets))
	}
	execution.result.Ready = len(execution.result.ReadyCodes)
	if len(execution.result.Failures) > 0 {
		execution.result.Status = "partial"
	}
	if err := s.finishAvailabilityWatchJob(ctx, job, nodeIDs, execution); err != nil {
		s.failJobOrLog(ctx, job, "Availability Watch run could not be finalized")
		return err
	}
	return nil
}

// finishAvailabilityWatchJob records the watch's result. What the watch found
// available is true whatever became of the run, so a cancelled run still
// notifies about it.
func (s *Server) finishAvailabilityWatchJob(ctx context.Context, job workflowJobRecord, nodeIDs map[string]int64, execution availabilityWatchExecution) error {
	result, metadata := execution.result, execution.metadata
	// Metadata failures fall back to the known family, so they mark only
	// their own node partial.
	metadataStatus, checkStatus := "succeeded", "succeeded"
	if len(metadata.Failed) > 0 {
		metadataStatus = "partial"
	}
	if execution.listOnly {
		metadataStatus = "skipped"
	}
	if len(result.Failures) > 0 {
		checkStatus = "partial"
	}
	errorMessage := strings.Join(result.Failures, "\n")
	tx, err := beginTxWithDatabaseBusyRetry(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := workflow.FinishJobTx(ctx, tx, job.lease(), workflow.JobResult{
		Status: result.Status, ErrorMessage: errorMessage, TriggerError: "Availability Watch completed with some failures",
		Nodes: []workflow.NodeResult{
			{NodeRunID: nodeIDs["metadata"], Status: metadataStatus, Output: map[string]any{"synced": len(metadata.Synced), "fresh": metadata.Skipped, "failures": metadata.Failed}, ErrorMessage: strings.Join(metadata.Failed, "\n")},
			{NodeRunID: nodeIDs["check"], Status: checkStatus, Output: map[string]any{"checked": result.Checked, "failures": result.Failures}, ErrorMessage: errorMessage},
			{NodeRunID: nodeIDs["ready"], Status: "succeeded", Output: map[string]any{"ready": result.Ready, "ready_codes": result.ReadyCodes, "newly_available_codes": result.NewlyAvailableCodes}},
		},
		Progress: &workflow.JobProgress{Current: result.TargetCount, Total: result.TargetCount}, Summary: result,
	}); err != nil {
		return err
	}
	if len(result.NewlyAvailableCodes) > 0 {
		if err := createAvailabilityWatchNotifications(ctx, tx, job.RunID, result.NewlyAvailableCodes); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// availabilityWatchRecipients are the enabled accounts that can open the
// watch pool.
func availabilityWatchRecipients(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, role FROM user_account WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	recipients := []int64{}
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if userHasPermission(currentUser{Permissions: account.PermissionsForRole(role)}, "workflows:run") {
			recipients = append(recipients, id)
		}
	}
	return recipients, rows.Close()
}

// createAvailabilityWatchNotifications notifies every account that can open
// the watch pool and adds each newly available work to its release feed.
func createAvailabilityWatchNotifications(ctx context.Context, tx *sql.Tx, runID int64, codes []string) error {
	message := fmt.Sprintf("%d watched works are now available.", len(codes))
	if len(codes) == 1 {
		message = codes[0] + " is now available."
	}
	recipients, err := availabilityWatchRecipients(ctx, tx)
	if err != nil {
		return err
	}
	for _, userID := range recipients {
		for _, code := range codes {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO user_release_feed_item (user_id, primary_code, event_type, subject_kind, workflow_run_id)
				VALUES (?, ?, 'available', 'watch', ?)
				ON CONFLICT(user_id, primary_code, event_type) DO UPDATE SET
					created_at = CURRENT_TIMESTAMP,
					workflow_run_id = excluded.workflow_run_id
			`, userID, strings.ToUpper(code), runID); err != nil {
				return err
			}
		}
	}
	for _, userID := range recipients {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workflow_notification (
				user_id, workflow_run_id, notification_type, status, work_code, message
			)
			VALUES (?, ?, 'availability_watch_ready', 'succeeded', ?, ?)
			ON CONFLICT(user_id, workflow_run_id, notification_type) DO UPDATE SET
				status = excluded.status,
				work_code = excluded.work_code,
				message = excluded.message
		`, userID, runID, codes[0], message); err != nil {
			return err
		}
	}
	return nil
}
