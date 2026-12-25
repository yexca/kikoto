package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/localfs"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workcode"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

func (s *Server) createLocalScanRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "workflows:run"); !ok {
		return
	}
	if _, ok := s.requirePermission(w, r, "metadata:sync"); !ok {
		return
	}
	var request localScanRunRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid local scan request", false)
		return
	}
	result, err := s.enqueueLocalScanWithOptions(r.Context(), "manual", "manual", 0)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, result)
}

// localScanRunRequest takes no options: a manual scan always walks the whole
// library, and what follows it is up to the other operations' After triggers.
// FollowUpRun is accepted and ignored, because clients from before the After
// triggers, such as an installed app's bundled pages, still send it.
type localScanRunRequest struct {
	FollowUpRun *bool `json:"followUpRun"`
}

type localScanResult struct {
	RunID            int64    `json:"runId"`
	JobID            int64    `json:"jobId"`
	FileSourceID     int64    `json:"fileSourceId"`
	Status           string   `json:"status"`
	DetectedWorks    int      `json:"detectedWorks"`
	ScannedFiles     int      `json:"scannedFiles"`
	UpdatedLocations int      `json:"updatedLocations"`
	SkippedLocations int      `json:"skippedLocations"`
	NewWorkCodes     []string `json:"newWorkCodes"`
	Failures         []string `json:"failures"`

	// causes is why the failures happened.
	causes workflow.FailureTally
}

func (s *Server) configuredLocalScanDepth(ctx context.Context) int {
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT value_json FROM app_setting WHERE key = 'local_scan_depth'").Scan(&raw); err != nil {
		return s.cfg.LocalScanDepth
	}
	var value int
	if err := json.Unmarshal([]byte(raw), &value); err != nil || value <= 0 {
		return s.cfg.LocalScanDepth
	}
	return value
}

// EnsureLocalSource initializes the deployment-owned local source before the
// HTTP server starts. Settings reads can then remain strictly read-only.
func (s *Server) EnsureLocalSource(ctx context.Context) error {
	scanDepth := s.configuredLocalScanDepth(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := s.upsertLocalFileSource(ctx, tx, scanDepth); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) upsertLocalFileSource(ctx context.Context, tx *sql.Tx, scanDepth int) (int64, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('main_local_library', 'Main local library', 'local_folder', 1, 1, ?)
		ON CONFLICT(code) DO UPDATE SET
			display_name = excluded.display_name,
			source_type = excluded.source_type,
			priority = excluded.priority,
			enabled = excluded.enabled,
			config_json = excluded.config_json,
			updated_at = CURRENT_TIMESTAMP
	`, mustJSON(map[string]any{
		"root":             s.cfg.DataRoot,
		"scan_depth":       scanDepth,
		"code_patterns":    workcode.Prefixes(),
		"audio_extensions": audioFileExtensions,
	})); err != nil {
		return 0, err
	}

	return sqlutil.SelectID(ctx, tx, "SELECT id FROM file_source WHERE code = ?", "main_local_library")
}

func localDuplicateGroupSummaries(groups []localfs.DuplicateGroup) []map[string]any {
	summaries := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		summaries = append(summaries, map[string]any{
			"code":    group.Code,
			"folders": localDuplicateFolderSummaries(group.Folders),
		})
	}
	return summaries
}

func localDuplicateFolderSummaries(folders []localfs.WorkFolder) []map[string]any {
	summaries := make([]map[string]any, 0, len(folders))
	for _, folder := range folders {
		var totalSize int64
		audioFiles := 0
		for _, file := range folder.Files {
			totalSize += file.SizeBytes
			if localFileKind(file.WorkRelPath) == "audio" {
				audioFiles++
			}
		}
		summaries = append(summaries, map[string]any{
			"code":        folder.Code,
			"title":       folder.Title,
			"rel_path":    filepath.ToSlash(folder.RelPath),
			"depth":       folder.Depth,
			"files":       len(folder.Files),
			"audio_files": audioFiles,
			"size_bytes":  totalSize,
		})
	}
	return summaries
}

func (s *Server) probeMediaMetadataSeconds(ctx context.Context, path string) (int64, bool, bool) {
	duration, hasAudio, err := s.probeMediaMetadata(ctx, path)
	return duration, hasAudio, err == nil
}

// probeMediaMetadata returns a file's duration and whether it has audio. An
// error wrapping errMediaProbeRejected means FFprobe read the file and could
// not use it; any other error, such as a timeout, says nothing about the file.
func (s *Server) probeMediaMetadata(ctx context.Context, path string) (int64, bool, error) {
	output, err := s.runBoundedFFprobe(ctx, path, "format=duration:stream=codec_type")
	if err != nil {
		return 0, false, err
	}
	duration, hasAudio, ok := parseMediaProbeOutput(output)
	if !ok {
		return 0, false, fmt.Errorf("%w: invalid output", errMediaProbeRejected)
	}
	return duration, hasAudio, nil
}

func parseMediaProbeOutput(output []byte) (int64, bool, bool) {
	var payload struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(output, &payload); err != nil {
		return 0, false, false
	}
	hasAudio := false
	for _, stream := range payload.Streams {
		if strings.EqualFold(strings.TrimSpace(stream.CodecType), "audio") {
			hasAudio = true
			break
		}
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(payload.Format.Duration), 64)
	if err != nil || seconds <= 0 {
		return 0, hasAudio, true
	}
	return int64(seconds + 0.5), hasAudio, true
}

func upsertDetectedWork(ctx context.Context, tx *sql.Tx, folder localfs.WorkFolder) (int64, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO work (primary_code, work_type, title, description)
		VALUES (?, 'audio', ?, ?)
		ON CONFLICT(primary_code) DO UPDATE SET
			description = excluded.description,
			updated_at = CURRENT_TIMESTAMP
		WHERE (work.description = '' OR work.description LIKE 'Detected from local folder %')
			AND work.description IS NOT excluded.description
	`, folder.Code, folder.Title, fmt.Sprintf("Detected from local folder %s.", filepath.ToSlash(folder.RelPath))); err != nil {
		return 0, err
	}

	return sqlutil.SelectID(ctx, tx, "SELECT id FROM work WHERE primary_code = ?", folder.Code)
}

// markMissingLocalPresence marks works the scan did not find. A work whose
// recorded root lies outside the scan's reach, in an offline pool or deeper
// than the scan depth, keeps its state: the scan could not have seen it.
func markMissingLocalPresence(ctx context.Context, tx *sql.Tx, fileSourceID int64, seenWorkIDs map[int64]bool, inScope func(string) bool) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT work_id, source_url
		FROM work_source_presence
		WHERE file_source_id = ?
			AND presence_type = 'local'
	`, fileSourceID)
	if err != nil {
		return nil, err
	}
	missingWorkIDs := []int64{}
	for rows.Next() {
		var workID int64
		var root string
		if err := rows.Scan(&workID, &root); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if !seenWorkIDs[workID] && (normalizeFolderRootPath(root) == "" || inScope(root)) {
			missingWorkIDs = append(missingWorkIDs, workID)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, workID := range missingWorkIDs {
		if _, err := tx.ExecContext(ctx, `
			UPDATE work_source_presence
			SET availability = 'missing',
				last_checked_at = CURRENT_TIMESTAMP,
				updated_at = CURRENT_TIMESTAMP
			WHERE file_source_id = ?
				AND presence_type = 'local'
				AND work_id = ?
				AND availability != 'missing'
		`, fileSourceID, workID); err != nil {
			return nil, err
		}
	}
	return missingWorkIDs, nil
}

// localScanNodeResults is what a scan that recorded its findings reports on
// each of its nodes.
func localScanNodeResults(nodeIDs map[string]int64, fileSourceID int64, summary localfs.Summary, state localScanPersistState) []workflow.NodeResult {
	return []workflow.NodeResult{
		{NodeRunID: nodeIDs["discover"], Status: "succeeded", Output: map[string]any{
			"candidate_folders": summary.CandidateFolders, "detected_works": summary.DetectedWorks,
			"scanned_files": summary.ScannedFiles, "ambiguous_folders": summary.AmbiguousFolders,
			"skipped_locations": state.skippedLocations, "missing_locations": state.missingLocations,
		}},
		{NodeRunID: nodeIDs["match"], Status: "succeeded", Input: map[string]any{"detected_works": summary.DetectedWorks}, Output: map[string]any{
			"matched_works": summary.DetectedWorks, "duplicate_groups": len(summary.DuplicateGroups),
		}},
		{NodeRunID: nodeIDs["sync"], Status: "succeeded", Input: map[string]any{"file_source_id": fileSourceID}, Output: map[string]any{
			"updated_locations": state.updatedLocations, "skipped_locations": state.skippedLocations,
			"missing_locations": state.missingLocations, "new_work_codes": state.newWorkCodes,
		}},
	}
}

// finishQueuedLocalScanJob settles a scan whose findings are recorded. It
// reports false when the run was cancelled before the result; the findings stay
// recorded, and nothing follows the scan.
func (s *Server) finishQueuedLocalScanJob(ctx context.Context, job workflowJobRecord, completedNodeID int64, result localScanResult, runSummary map[string]any, nodes []workflow.NodeResult) (bool, error) {
	runSummary["failures"] = result.Failures
	return s.finishClaimedJob(ctx, job, workflow.JobResult{
		Status: result.Status, ErrorMessage: strings.Join(result.Failures, "\n"), TriggerError: strings.Join(result.Failures, "; "),
		FailureCode: result.causes.Code(len(result.Failures)),
		Progress:    &workflow.JobProgress{Current: result.ScannedFiles, Total: result.ScannedFiles}, Summary: runSummary, Nodes: nodes,
		Checkpoint: map[string]any{"phase": "completed", "detail": runSummary, "progressCurrent": result.ScannedFiles, "progressTotal": result.ScannedFiles},
	}, func(tx *sql.Tx) error {
		return workflow.InsertEvent(ctx, tx, job.RunID, workflow.EventSpec{
			NodeRunID: completedNodeID, JobID: job.ID, Level: eventLevelForWorkflowStatus(result.Status),
			Type: "local_library_scan.completed", Message: "Local library scan " + result.Status, Detail: runSummary,
		})
	})
}
