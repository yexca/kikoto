package workflow

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

type Store struct {
	db *sqlutil.DB
	// jobWake holds at most one pending wake for the job workers.
	jobWake chan struct{}
}

const DemoShowcaseTriggerReason = "Demo example"

func NewStore(db *sqlutil.DB) *Store {
	return &Store{db: db, jobWake: make(chan struct{}, 1)}
}

type ListRunsOptions struct {
	Page         int
	PageSize     int
	View         string
	Status       string
	WorkflowCode string
	Query        string
	ViewerUserID int64
	CanViewAll   bool
	DemoShowcase bool
}

func (s *Store) ListRuns(ctx context.Context, options ListRunsOptions) (RunsPage, error) {
	if options.Page < 1 {
		options.Page = 1
	}
	if options.PageSize < 1 || options.PageSize > 100 {
		options.PageSize = 25
	}
	baseWhereSQL, whereSQL, args := buildRunListConditions(options)
	seen := visibleRunSQL("other", options.ViewerUserID, options.CanViewAll)
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_run AS run WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return RunsPage{}, err
	}
	var viewTotals RunViewTotals
	if err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN `+runningRunCondition+` THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN `+reviewRunCondition+` THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN `+failedRunCondition+` THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN `+completedRunCondition+` THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN `+attentionRunCondition(options.ViewerUserID, seen)+` THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN `+historyRunCondition(options.ViewerUserID, seen)+` THEN 1 ELSE 0 END), 0)
		FROM workflow_run AS run
		WHERE `+baseWhereSQL, args...).Scan(&viewTotals.Running, &viewTotals.Review, &viewTotals.Failed, &viewTotals.Completed, &viewTotals.Attention, &viewTotals.History); err != nil {
		return RunsPage{}, err
	}
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, options.PageSize, (options.Page-1)*options.PageSize)
	selectSQL := runSelectSQL(" AND review.user_id = " + strconv.FormatInt(options.ViewerUserID, 10))
	// The page is chosen first: SQLite works out every selected column of each
	// row it sorts, also of those the limit leaves out.
	const newestFirst = ` ORDER BY run.created_at DESC, run.id DESC`
	rows, err := s.db.QueryContext(ctx, selectSQL+` FROM workflow_run AS run WHERE run.id IN (
		SELECT run.id FROM workflow_run AS run WHERE `+whereSQL+newestFirst+` LIMIT ? OFFSET ?)`+newestFirst, queryArgs...)
	if err != nil {
		return RunsPage{}, err
	}
	runs, err := scanRuns(rows)
	if err != nil {
		return RunsPage{}, err
	}
	page := RunsPage{Runs: runs, Page: options.Page, PageSize: options.PageSize, Total: total, ViewTotals: viewTotals}
	if options.View == "attention" && total > 0 {
		err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_run AS run WHERE "+baseWhereSQL+" AND "+dismissibleRunCondition(options.ViewerUserID, seen), args...).
			Scan(&page.Dismissible)
	}
	return page, err
}

func buildRunListConditions(options ListRunsOptions) (string, string, []any) {
	conditions := []string{"1 = 1"}
	args := []any{}
	if options.DemoShowcase {
		conditions = append(conditions, "run.trigger_reason = ?")
		args = append(args, DemoShowcaseTriggerReason)
	}
	if options.Status != "" && options.Status != "all" {
		conditions = append(conditions, "run.status = ?")
		args = append(args, options.Status)
	}
	if options.WorkflowCode != "" && options.WorkflowCode != "all" {
		conditions = append(conditions, "run.workflow_code = ?")
		args = append(args, options.WorkflowCode)
	}
	if query := strings.ToLower(strings.TrimSpace(options.Query)); query != "" {
		conditions = append(conditions, "(LOWER(run.workflow_code) LIKE ? OR LOWER(run.display_name) LIKE ? OR LOWER(run.trigger_reason) LIKE ? OR LOWER("+runSubjectSQL+") LIKE ?)")
		like := "%" + query + "%"
		args = append(args, like, like, like, like)
	}
	conditions = append(conditions, visibleRunSQL("run", options.ViewerUserID, options.CanViewAll))
	baseWhereSQL := strings.Join(conditions, " AND ")
	viewConditions := appendRunViewCondition(append([]string{}, conditions...), options)
	return baseWhereSQL, strings.Join(viewConditions, " AND "), args
}

const runningRunCondition = `run.status IN ('queued', 'running')`
const failedRunCondition = `run.status = 'failed'`
const reviewRunCondition = `(run.status NOT IN ('queued', 'running', 'failed') AND
	EXISTS (SELECT 1 FROM workflow_candidate WHERE workflow_candidate.workflow_run_id = run.id AND workflow_candidate.status NOT IN ('accepted', 'rejected', 'ignored', 'resolved')))`
const completedRunCondition = `(run.status NOT IN ('queued', 'running', 'failed') AND NOT ` + reviewRunCondition + `)`

func appendRunViewCondition(conditions []string, options ListRunsOptions) []string {
	seen := visibleRunSQL("other", options.ViewerUserID, options.CanViewAll)
	switch options.View {
	case "running":
		return append(conditions, runningRunCondition)
	case "failed":
		return append(conditions, failedRunCondition)
	case "review":
		return append(conditions, reviewRunCondition)
	case "attention":
		return append(conditions, attentionRunCondition(options.ViewerUserID, seen))
	case "history":
		return append(conditions, historyRunCondition(options.ViewerUserID, seen))
	case "completed", "logs":
		return append(conditions, completedRunCondition)
	default:
		return conditions
	}
}

// visibleRunSQL is the condition under which an account's workflow access shows
// it the run with the given alias: any but the private runs of others.
func visibleRunSQL(alias string, viewerUserID int64, canViewAll bool) string {
	if canViewAll || viewerUserID <= 0 {
		return "1"
	}
	viewer := strconv.FormatInt(viewerUserID, 10)
	return `(
		(
			NOT EXISTS (
				SELECT 1
				FROM workflow_definition AS private_definition
				WHERE private_definition.id = ` + alias + `.workflow_definition_id
					AND private_definition.scope = 'user'
			)
			AND NOT (` + alias + `.workflow_definition_id IS NULL AND ` + alias + `.trigger_reason = 'custom_definition')
		)
		OR EXISTS (
			SELECT 1
			FROM workflow_definition AS owned_definition
			WHERE owned_definition.id = ` + alias + `.workflow_definition_id
				AND owned_definition.scope = 'user'
				AND owned_definition.owner_user_id = ` + viewer + `
		)
		OR COALESCE(CAST(json_extract(` + alias + `.input_json, '$.requested_by_user_id') AS INTEGER), 0) = ` + viewer + `
	)`
}

func (s *Store) LoadRun(ctx context.Context, id int64) (RunRecord, error) {
	return loadRunFrom(ctx, s.db, id)
}

func (s *Store) LoadRunTx(ctx context.Context, tx *sql.Tx, id int64) (RunRecord, error) {
	return loadRunFrom(ctx, tx, id)
}

func (s *Store) LoadRunDetail(ctx context.Context, id int64) (RunDetail, error) {
	run, err := s.LoadRun(ctx, id)
	if err != nil {
		return RunDetail{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, node_id, node_type, display_name, position, status, input_json, output_json,
			error_message, COALESCE(started_at, ''), COALESCE(finished_at, ''), created_at
		FROM workflow_node_run WHERE workflow_run_id = ? ORDER BY position ASC, id ASC
	`, id)
	if err != nil {
		return RunDetail{}, err
	}
	defer func() { _ = rows.Close() }()
	detail := RunDetail{RunRecord: run, NodeRuns: []NodeRunRecord{}, GraphJSON: "{}"}
	for rows.Next() {
		var node NodeRunRecord
		if err := rows.Scan(&node.ID, &node.NodeID, &node.NodeType, &node.DisplayName, &node.Position, &node.Status, &node.InputJSON, &node.OutputJSON, &node.ErrorMessage, &node.StartedAt, &node.FinishedAt, &node.CreatedAt); err != nil {
			return RunDetail{}, err
		}
		detail.NodeRuns = append(detail.NodeRuns, node)
	}
	return detail, rows.Err()
}

func (s *Store) ListEvents(ctx context.Context, runID int64) ([]EventRecord, error) {
	return s.ListEventsAfter(ctx, runID, 0)
}

func (s *Store) ListEventsAfter(ctx context.Context, runID int64, afterID int64) ([]EventRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, workflow_run_id, workflow_node_run_id, workflow_job_id, level, event_type, message, detail_json, created_at FROM workflow_event WHERE workflow_run_id = ? AND id > ? ORDER BY id ASC`, runID, afterID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	events := []EventRecord{}
	for rows.Next() {
		var item EventRecord
		var nodeRunID, jobID sql.NullInt64
		if err := rows.Scan(&item.ID, &item.RunID, &nodeRunID, &jobID, &item.Level, &item.EventType, &item.Message, &item.DetailJSON, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.NodeRunID, item.JobID = sqlutil.Int64(nodeRunID), sqlutil.Int64(jobID)
		events = append(events, item)
	}
	return events, rows.Err()
}

func (s *Store) ListCandidates(ctx context.Context, runID int64) ([]CandidateRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workflow_run_id, workflow_node_run_id, candidate_type, external_key, status, payload_json, decision_json, created_at, updated_at
		FROM workflow_candidate WHERE workflow_run_id = ? ORDER BY updated_at DESC, id DESC
	`, runID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	candidates := []CandidateRecord{}
	for rows.Next() {
		var item CandidateRecord
		var nodeRunID sql.NullInt64
		if err := rows.Scan(&item.ID, &item.RunID, &nodeRunID, &item.Type, &item.ExternalKey, &item.Status, &item.PayloadJSON, &item.DecisionJSON, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.NodeRunID = sqlutil.Int64(nodeRunID)
		candidates = append(candidates, item)
	}
	return candidates, rows.Err()
}

func (s *Store) ListDefinitions(ctx context.Context) ([]DefinitionRecord, error) {
	rows, err := s.db.QueryContext(ctx, definitionSelectSQL()+" ORDER BY definition.display_name ASC")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	definitions := []DefinitionRecord{}
	for rows.Next() {
		item, err := scanDefinition(rows)
		if err != nil {
			return nil, err
		}
		definitions = append(definitions, item)
	}
	return definitions, rows.Err()
}

func (s *Store) LoadDefinition(ctx context.Context, id int64) (DefinitionRecord, error) {
	return scanDefinition(s.db.QueryRowContext(ctx, definitionSelectSQL()+" WHERE definition.id = ?", id))
}

func (s *Store) ListTriggers(ctx context.Context) ([]TriggerRecord, error) {
	rows, err := s.db.QueryContext(ctx, triggerSelectSQL()+" ORDER BY trigger.enabled DESC, trigger.display_name ASC")
	if err != nil {
		return nil, err
	}
	return scanTriggers(rows)
}

// AfterWorkflowTriggerType starts an operation after the upstream run its
// schedule names, {"after": "<workflow code>"}, finishes.
const AfterWorkflowTriggerType = "after_workflow"

// ListEnabledAfterTriggers returns the enabled system After triggers that
// follow the upstream workflow, in creation order.
func (s *Store) ListEnabledAfterTriggers(ctx context.Context, upstream string) ([]TriggerRecord, error) {
	rows, err := s.db.QueryContext(ctx, triggerSelectSQL()+`
		WHERE trigger.enabled = 1 AND trigger.trigger_type = ? AND definition.scope = 'system'
			AND json_valid(trigger.schedule_json) AND json_extract(trigger.schedule_json, '$.after') = ?
		ORDER BY trigger.id`, AfterWorkflowTriggerType, upstream)
	if err != nil {
		return nil, err
	}
	return scanTriggers(rows)
}

func scanTriggers(rows *sql.Rows) ([]TriggerRecord, error) {
	defer func() { _ = rows.Close() }()
	triggers := []TriggerRecord{}
	for rows.Next() {
		item, err := scanTrigger(rows)
		if err != nil {
			return nil, err
		}
		triggers = append(triggers, item)
	}
	return triggers, rows.Err()
}

func (s *Store) LoadTrigger(ctx context.Context, id int64) (TriggerRecord, error) {
	return scanTrigger(s.db.QueryRowContext(ctx, triggerSelectSQL()+" WHERE trigger.id = ?", id))
}

func (s *Store) RecordEvent(ctx context.Context, runID int64, level string, eventType string, message string, detail any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := InsertEvent(ctx, tx, runID, EventSpec{Level: level, Type: eventType, Message: message, Detail: detail}); err != nil {
		return err
	}
	return tx.Commit()
}

type rowScanner interface {
	Scan(...any) error
}

type runQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadRunFrom(ctx context.Context, db runQuerier, id int64) (RunRecord, error) {
	return scanRun(db.QueryRowContext(ctx, runSelectSQL("")+" FROM workflow_run AS run WHERE run.id = ?", id))
}

func scanRuns(rows *sql.Rows) ([]RunRecord, error) {
	defer func() { _ = rows.Close() }()
	runs := []RunRecord{}
	for rows.Next() {
		item, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, item)
	}
	return runs, rows.Err()
}

func scanRun(row rowScanner) (RunRecord, error) {
	var item RunRecord
	var definitionID, triggerID, reviewedByUserID sql.NullInt64
	err := row.Scan(
		&item.ID, &item.WorkflowCode, &item.DisplayName, &item.Status, &item.TriggerType, &item.TriggerReason,
		&item.CreatedAt, &item.StartedAt, &item.FinishedAt, &item.SummaryJSON,
		&item.NodeRunCount, &item.CompletedNodeRuns, &item.FailedNodeRuns, &item.SkippedNodeRuns,
		&item.JobCount, &item.CompletedJobs, &item.FailedJobs, &item.SkippedJobs,
		&item.ProgressBytesCurrent, &item.ProgressBytesTotal, &item.ProgressBytesUnknownItems,
		&item.CandidateCount, &item.PendingCandidates, &item.AcceptedCandidates, &item.RejectedCandidates,
		&item.ReviewedAt, &reviewedByUserID, &definitionID, &triggerID, &item.PendingMetadata, &item.PendingFailedMetadata, &item.Subject,
		&item.FailureCode, &item.FailureCount, &item.Retryable,
	)
	item.ReviewedByUserID, item.DefinitionID, item.TriggerID = sqlutil.Int64(reviewedByUserID), sqlutil.Int64(definitionID), sqlutil.Int64(triggerID)
	return item, err
}

func scanDefinition(row rowScanner) (DefinitionRecord, error) {
	var item DefinitionRecord
	var ownerUserID sql.NullInt64
	err := row.Scan(&item.ID, &item.Code, &item.DisplayName, &item.Description, &item.DefinitionJSON, &item.Scope, &item.Editable, &ownerUserID, &item.TriggerCount, &item.CreatedAt, &item.UpdatedAt)
	item.OwnerUserID = sqlutil.Int64(ownerUserID)
	return item, err
}

func scanTrigger(row rowScanner) (TriggerRecord, error) {
	var item TriggerRecord
	var nextRunAt, lastRunAt, lastSuccessAt sql.NullString
	err := row.Scan(&item.ID, &item.WorkflowDefinitionID, &item.WorkflowCode, &item.DisplayName, &item.TriggerType, &item.Enabled, &item.ScheduleJSON, &item.ConfigJSON, &nextRunAt, &lastRunAt, &lastSuccessAt, &item.LastErrorMessage, &item.CreatedAt, &item.UpdatedAt)
	item.NextRunAt, item.LastRunAt, item.LastSuccessAt = sqlutil.String(nextRunAt), sqlutil.String(lastRunAt), sqlutil.String(lastSuccessAt)
	return item, err
}

func definitionSelectSQL() string {
	return `SELECT definition.id, definition.code, definition.display_name, definition.description, definition.definition_json, definition.scope, definition.editable, definition.owner_user_id, (SELECT COUNT(*) FROM workflow_trigger WHERE workflow_trigger.workflow_definition_id = definition.id), definition.created_at, definition.updated_at FROM workflow_definition AS definition`
}

func triggerSelectSQL() string {
	return `SELECT trigger.id, trigger.workflow_definition_id, definition.code, trigger.display_name, trigger.trigger_type, trigger.enabled, trigger.schedule_json, trigger.config_json, trigger.next_run_at, trigger.last_run_at, trigger.last_success_at, trigger.last_error_message, trigger.created_at, trigger.updated_at FROM workflow_trigger AS trigger INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id`
}

func runSelectSQL(reviewFilter string) string {
	return `SELECT run.id, run.workflow_code, run.display_name, run.status, run.trigger_type, run.trigger_reason, run.created_at, COALESCE(run.started_at, ''), COALESCE(run.finished_at, ''), run.summary_json,
		(SELECT COUNT(*) FROM workflow_node_run WHERE workflow_node_run.workflow_run_id = run.id),
		(SELECT COUNT(*) FROM workflow_node_run WHERE workflow_node_run.workflow_run_id = run.id AND workflow_node_run.status = 'succeeded'),
		(SELECT COUNT(*) FROM workflow_node_run WHERE workflow_node_run.workflow_run_id = run.id AND workflow_node_run.status = 'failed'),
		(SELECT COUNT(*) FROM workflow_node_run WHERE workflow_node_run.workflow_run_id = run.id AND workflow_node_run.status = 'skipped'),
		(SELECT COUNT(*) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id),
		(SELECT COUNT(*) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id AND workflow_job.status = 'succeeded'),
		(SELECT COUNT(*) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id AND workflow_job.status = 'failed'),
		(SELECT COUNT(*) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id AND workflow_job.status = 'skipped'),
		COALESCE((SELECT SUM(workflow_job.progress_bytes_current) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id), 0),
		COALESCE((SELECT SUM(workflow_job.progress_bytes_total) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id), 0),
		COALESCE((SELECT SUM(workflow_job.progress_bytes_unknown_items) FROM workflow_job WHERE workflow_job.workflow_run_id = run.id), 0),
		(SELECT COUNT(*) FROM workflow_candidate WHERE workflow_candidate.workflow_run_id = run.id),
		(SELECT COUNT(*) FROM workflow_candidate WHERE workflow_candidate.workflow_run_id = run.id AND workflow_candidate.status NOT IN ('accepted', 'rejected', 'ignored', 'resolved')),
		(SELECT COUNT(*) FROM workflow_candidate WHERE workflow_candidate.workflow_run_id = run.id AND workflow_candidate.status = 'accepted'),
		(SELECT COUNT(*) FROM workflow_candidate WHERE workflow_candidate.workflow_run_id = run.id AND workflow_candidate.status = 'rejected'),
		COALESCE((SELECT review.reviewed_at FROM workflow_run_review AS review WHERE review.workflow_run_id = run.id AND review.status = 'reviewed'` + reviewFilter + ` ORDER BY review.reviewed_at DESC, review.id DESC LIMIT 1), ''),
		(SELECT review.user_id FROM workflow_run_review AS review WHERE review.workflow_run_id = run.id AND review.status = 'reviewed'` + reviewFilter + ` ORDER BY review.reviewed_at DESC, review.id DESC LIMIT 1),
		run.workflow_definition_id, run.trigger_id, ` + pendingMetadataSQL + `, ` + pendingFailedMetadataSQL + `, ` + runSubjectSQL + `,
		CASE WHEN run.status IN ('partial', 'failed') THEN run.failure_code ELSE '' END, ` + failureCountSQL + `, ` + retryableRunSQL
}

// runSubjectSQL names the one work, circle, series, voice actor, or remote
// source a run acts on, so Activity can tell runs of one workflow apart and
// search finds a run by it. Runs over many subjects have none.
const runSubjectSQL = `CASE WHEN NOT json_valid(run.input_json) THEN '' ELSE COALESCE(CASE
		WHEN run.workflow_code IN ('remote_work_fetch', 'remote_source_sync', 'asr_transcription', 'work_folder_edit', 'media_cache', 'ai_translation')
			THEN UPPER(json_extract(run.input_json, '$.work_code'))
		WHEN run.workflow_code = 'metadata_family_sync' THEN UPPER(json_extract(run.input_json, '$.primaryCode'))
		WHEN run.workflow_code IN ('llm_translation', 'local_media_delete')
			THEN (SELECT work.primary_code FROM work WHERE work.id = json_extract(run.input_json, '$.work_id'))
		WHEN run.workflow_code = 'circle_catalog_sync' THEN UPPER(json_extract(run.input_json, '$.inputs.circleId'))
		WHEN run.workflow_code = 'series_catalog_sync' THEN UPPER(json_extract(run.input_json, '$.inputs.seriesId'))
		WHEN run.workflow_code = 'voice_catalog_sync'
			THEN (SELECT person.display_name FROM person WHERE person.id = json_extract(run.input_json, '$.inputs.personId'))
		WHEN run.workflow_code = 'metadata_sync' THEN CASE json_extract(run.input_json, '$.scope')
			WHEN 'circle' THEN UPPER(json_extract(run.input_json, '$.circleId'))
			WHEN 'voice' THEN (SELECT person.display_name FROM person WHERE person.id = json_extract(run.input_json, '$.personId'))
			WHEN 'works' THEN CASE WHEN json_array_length(run.input_json, '$.workCodes') = 1
				THEN UPPER(json_extract(run.input_json, '$.workCodes[0]')) END
			END
		WHEN run.workflow_code = 'source_presence_check'
			THEN (SELECT source.display_name FROM file_source AS source WHERE source.id = json_extract(run.input_json, '$.sourceId'))
		WHEN run.workflow_code IN ('remote_popular_collection', 'media_cache_cleanup')
			THEN (SELECT source.display_name FROM file_source AS source WHERE source.id = json_extract(run.input_json, '$.source_id'))
	END, '') END`
