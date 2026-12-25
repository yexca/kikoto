package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

type NodeRunSpec struct {
	NodeID      string
	NodeType    string
	DisplayName string
	Position    int
	Status      string
	Input       any
	Output      any
	Error       string
}

type JobSpec struct {
	NodeRunID                 int64
	WorkerType                string
	Status                    string
	Priority                  int
	ResourceKey               string
	Payload                   any
	Checkpoint                any
	Recoverable               bool
	MaxRetries                int
	ProgressCurrent           int
	ProgressTotal             int
	ProgressBytesCurrent      int64
	ProgressBytesTotal        int64
	ProgressBytesUnknownItems int
	Error                     string
}

const (
	JobPriorityBackground    = 0
	JobPriorityUserInitiated = 50
	JobPriorityPlayback      = 100
)

// JobPriorityForTrigger ranks a run's jobs by what started the run.
func JobPriorityForTrigger(triggerType string) int {
	switch strings.ToLower(strings.TrimSpace(triggerType)) {
	case "playback":
		return JobPriorityPlayback
	case "manual":
		return JobPriorityUserInitiated
	default:
		return JobPriorityBackground
	}
}

// RunTrigger is what started a run. ID is zero unless a stored trigger did.
type RunTrigger struct {
	Type   string
	Reason string
	ID     int64
}

// RunRequesterKey is the run input field that records the account that started
// a run, directly or as the owner of the trigger that fired it.
const RunRequesterKey = "requested_by_user_id"

type EventSpec struct {
	NodeRunID int64
	JobID     int64
	Level     string
	Type      string
	Message   string
	Detail    any
}

func EnsureDefinition(ctx context.Context, tx *sql.Tx, code string, displayName string, description string, definition any) (int64, error) {
	definitionJSON, err := marshal(definition)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO workflow_definition (code, display_name, description, definition_json)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(code) DO UPDATE SET
			display_name = excluded.display_name,
			description = excluded.description,
			definition_json = excluded.definition_json,
			updated_at = CURRENT_TIMESTAMP
	`, code, displayName, description, definitionJSON); err != nil {
		return 0, err
	}
	return sqlutil.SelectID(ctx, tx, "SELECT id FROM workflow_definition WHERE code = ?", code)
}

func InsertRun(ctx context.Context, tx *sql.Tx, definitionID int64, code string, displayName string, status string, triggerType string, triggerReason string, input any, summary any) (int64, error) {
	inputJSON, err := marshal(input)
	if err != nil {
		return 0, err
	}
	summaryJSON, err := marshal(summary)
	if err != nil {
		return 0, err
	}
	runID, err := sqlutil.InsertID(ctx, tx, `
		INSERT INTO workflow_run (
			workflow_definition_id,
			workflow_code,
			display_name,
			status,
			trigger_type,
			trigger_reason,
			input_json,
			summary_json,
			started_at,
			finished_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CASE WHEN ? THEN CURRENT_TIMESTAMP ELSE NULL END)
	`, definitionID, code, displayName, status, triggerType, triggerReason, inputJSON, summaryJSON, workflowStatusFinished(status))
	if err != nil {
		return 0, err
	}
	if err := InsertEvent(ctx, tx, runID, EventSpec{
		Level:   eventLevelForStatus(status),
		Type:    "run.recorded",
		Message: displayName + " " + status,
		Detail:  map[string]any{"workflow_code": code, "status": status, "trigger_type": triggerType, "trigger_reason": triggerReason},
	}); err != nil {
		return 0, err
	}
	if triggerType == "manual" && !workflowStatusFinished(status) {
		if err := FollowRequestedRun(ctx, tx, runID); err != nil {
			return 0, err
		}
	}
	return runID, nil
}

// SetRunTrigger names the trigger that queued a run, so the trigger records
// how the run ends.
func SetRunTrigger(ctx context.Context, tx *sql.Tx, runID, triggerID int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE workflow_run SET trigger_id = ? WHERE id = ?", triggerID, runID)
	return err
}

func InsertNodeRun(ctx context.Context, tx *sql.Tx, runID int64, spec NodeRunSpec) (int64, error) {
	inputJSON, err := marshal(spec.Input)
	if err != nil {
		return 0, err
	}
	outputJSON, err := marshal(spec.Output)
	if err != nil {
		return 0, err
	}
	nodeRunID, err := sqlutil.InsertID(ctx, tx, `
		INSERT INTO workflow_node_run (
			workflow_run_id,
			node_id,
			node_type,
			display_name,
			position,
			status,
			input_json,
			output_json,
			error_message,
			started_at,
			finished_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CASE WHEN ? THEN CURRENT_TIMESTAMP ELSE NULL END)
	`, runID, spec.NodeID, spec.NodeType, spec.DisplayName, spec.Position, spec.Status, inputJSON, outputJSON, spec.Error, workflowStatusFinished(spec.Status))
	if err != nil {
		return 0, err
	}
	detail := map[string]any{"node_id": spec.NodeID, "node_type": spec.NodeType, "status": spec.Status}
	if spec.Error != "" {
		detail["error"] = spec.Error
	}
	if err := InsertEvent(ctx, tx, runID, EventSpec{
		NodeRunID: nodeRunID,
		Level:     eventLevelForStatus(spec.Status),
		Type:      "node.recorded",
		Message:   spec.DisplayName + " " + spec.Status,
		Detail:    detail,
	}); err != nil {
		return 0, err
	}
	return nodeRunID, nil
}

func InsertJob(ctx context.Context, tx *sql.Tx, runID int64, spec JobSpec) (int64, error) {
	payloadJSON, err := marshal(spec.Payload)
	if err != nil {
		return 0, err
	}
	checkpointJSON, err := marshal(spec.Checkpoint)
	if err != nil {
		return 0, err
	}
	maxRetries := spec.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	jobID, err := sqlutil.InsertID(ctx, tx, `
		INSERT INTO workflow_job (
			workflow_run_id,
			workflow_node_run_id,
			worker_type,
			status,
			priority,
			resource_key,
			payload_json,
			checkpoint_json,
			recoverable,
			max_retries,
			progress_current,
			progress_total,
			progress_bytes_current,
			progress_bytes_total,
			progress_bytes_unknown_items,
			error_message
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, runID, spec.NodeRunID, spec.WorkerType, spec.Status, spec.Priority, strings.TrimSpace(spec.ResourceKey), payloadJSON, checkpointJSON, spec.Recoverable, maxRetries, spec.ProgressCurrent, spec.ProgressTotal, spec.ProgressBytesCurrent, spec.ProgressBytesTotal, spec.ProgressBytesUnknownItems, spec.Error)
	if err != nil {
		return 0, err
	}
	detail := map[string]any{"worker_type": spec.WorkerType, "status": spec.Status, "priority": spec.Priority, "resource_key": strings.TrimSpace(spec.ResourceKey), "recoverable": spec.Recoverable, "progress_current": spec.ProgressCurrent, "progress_total": spec.ProgressTotal, "progress_bytes_current": spec.ProgressBytesCurrent, "progress_bytes_total": spec.ProgressBytesTotal, "progress_bytes_unknown_items": spec.ProgressBytesUnknownItems}
	if spec.Error != "" {
		detail["error"] = spec.Error
	}
	if err := InsertEvent(ctx, tx, runID, EventSpec{
		NodeRunID: spec.NodeRunID,
		JobID:     jobID,
		Level:     eventLevelForStatus(spec.Status),
		Type:      "job.recorded",
		Message:   spec.WorkerType + " " + spec.Status,
		Detail:    detail,
	}); err != nil {
		return 0, err
	}
	return jobID, nil
}

// RunWorkerTypes returns the distinct worker types of the jobs a run queued.
func RunWorkerTypes(ctx context.Context, tx *sql.Tx, runID int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT worker_type FROM workflow_job WHERE workflow_run_id = ? ORDER BY worker_type", runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var types []string
	for rows.Next() {
		var workerType string
		if err := rows.Scan(&workerType); err != nil {
			return nil, err
		}
		types = append(types, workerType)
	}
	return types, rows.Err()
}

// NodeRunIDs maps the ids of a run's nodes in its definition to their records.
func NodeRunIDs(ctx context.Context, db rowsQuerier, runID int64) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, "SELECT node_id, id FROM workflow_node_run WHERE workflow_run_id = ?", runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := map[string]int64{}
	for rows.Next() {
		var nodeID string
		var id int64
		if err := rows.Scan(&nodeID, &id); err != nil {
			return nil, err
		}
		result[nodeID] = id
	}
	return result, rows.Err()
}

func InsertEvent(ctx context.Context, tx *sql.Tx, runID int64, spec EventSpec) error {
	detailJSON, err := marshal(spec.Detail)
	if err != nil {
		return err
	}
	level := strings.TrimSpace(spec.Level)
	if level == "" {
		level = "info"
	}
	eventType := strings.TrimSpace(spec.Type)
	if eventType == "" {
		eventType = "workflow.event"
	}
	message := strings.TrimSpace(spec.Message)
	if message == "" {
		message = eventType
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO workflow_event (
			workflow_run_id,
			workflow_node_run_id,
			workflow_job_id,
			level,
			event_type,
			message,
			detail_json
		)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, runID, nullablePositiveID(spec.NodeRunID), nullablePositiveID(spec.JobID), level, eventType, message, detailJSON)
	return err
}

func marshal(value any) (string, error) {
	if value == nil {
		return "{}", nil
	}
	bytes, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

func workflowStatusFinished(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "failed", "partial", "cancelled", "skipped":
		return true
	default:
		return false
	}
}

func eventLevelForStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed":
		return "error"
	case "partial", "skipped", "cancelled":
		return "warn"
	default:
		return "info"
	}
}

// nullablePositiveID binds a non-positive id as SQL NULL.
func nullablePositiveID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}
