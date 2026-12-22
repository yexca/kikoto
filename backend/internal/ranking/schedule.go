package ranking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// Each list keeps its own pull schedule. Two workflows pull them: one DLsite
// run takes every due DLsite list, and one remote run takes the due lists of
// one source. Each workflow keeps one ownerless schedule trigger as its
// dispatcher, whose next run is the earliest time one of its lists is due.

const (
	DLsiteWorkflowCode = "dlsite_popular_collection"
	RemoteWorkflowCode = "remote_popular_collection"

	// DispatchRetryDelay spaces out dispatch attempts that could not queue a
	// run, so a failing dispatcher does not hold the scheduler.
	DispatchRetryDelay = 5 * time.Minute
)

var workflowCodes = []string{DLsiteWorkflowCode, RemoteWorkflowCode}

// IsWorkflowCode reports whether a workflow pulls rankings.
func IsWorkflowCode(code string) bool {
	return code == DLsiteWorkflowCode || code == RemoteWorkflowCode
}

// workflowCodeFor names the workflow that pulls a provider's lists.
func workflowCodeFor(provider string) string {
	if provider == ProviderRemote {
		return RemoteWorkflowCode
	}
	return DLsiteWorkflowCode
}

// WorkflowSpec defines a workflow that pulls lists.
type WorkflowSpec struct {
	Code        string
	Name        string
	Description string
	Nodes       []map[string]string
}

// WorkflowSpecFor is the definition of one of the two pulling workflows.
// Neither adds works to the library, syncs metadata, tracks, fetches, or tags.
func WorkflowSpecFor(code string) WorkflowSpec {
	spec := WorkflowSpec{
		Code:        DLsiteWorkflowCode,
		Name:        "Pull DLsite rankings",
		Description: "Pull the due DLsite voice rankings in each of their orders and record how they changed. Works are not added to the library.",
		Nodes: []map[string]string{
			{"id": pullNodeID, "type": "pull_rankings", "displayName": "Pull rankings"},
			{"id": recordNodeID, "type": "record_rankings", "displayName": "Record changes"},
		},
	}
	if code == RemoteWorkflowCode {
		spec.Code = RemoteWorkflowCode
		spec.Name = "Pull remote source rankings"
		spec.Description = "Pull the due popular list of a compatible remote source and record how it changed. Works are not added to the library."
	}
	return spec
}

func (spec WorkflowSpec) ensureTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	return workflow.EnsureDefinition(ctx, tx, spec.Code, spec.Name, spec.Description, map[string]any{"nodes": spec.Nodes})
}

// intervalRange is the standard interval and the choice of intervals, in
// minutes, for one kind of list.
type intervalRange struct {
	standard, shortest, longest int
}

// intervalRangeFor follows how often each ranking changes: DLsite updates its
// 24-hour ranking every 20 minutes, its 7-day ranking hourly, and its 30-day
// ranking daily; the annual and all-time rankings change slowly.
func intervalRangeFor(provider, period string) intervalRange {
	switch {
	case provider == ProviderRemote:
		return intervalRange{standard: 24 * 60, shortest: 60, longest: 7 * 24 * 60}
	case period == "day":
		return intervalRange{standard: 60, shortest: 20, longest: 24 * 60}
	case period == "week":
		return intervalRange{standard: 6 * 60, shortest: 60, longest: 7 * 24 * 60}
	case period == "month":
		return intervalRange{standard: 24 * 60, shortest: 6 * 60, longest: 7 * 24 * 60}
	default: // year and total
		return intervalRange{standard: 7 * 24 * 60, shortest: 24 * 60, longest: 30 * 24 * 60}
	}
}

func (limits intervalRange) validate(minutes int) error {
	if minutes < limits.shortest || minutes > limits.longest {
		return fmt.Errorf("refreshIntervalMinutes must be between %d and %d", limits.shortest, limits.longest)
	}
	return nil
}

// finalPullAt is when an annual list's year is settled: from 3 January in
// Japan after the year, one last pull records the final order.
func finalPullAt(year int) time.Time {
	// Midnight in Japan is 15:00 UTC on the day before.
	return time.Date(year+1, time.January, 2, 15, 0, 0, 0, time.UTC)
}

// nextPullAfter is when a list is next due after a pull at from, or nil when
// nothing schedules it. An annual list is always pulled once more after its
// year, even with automatic pulls off.
func nextPullAfter(list List, from time.Time) *time.Time {
	if list.FinalAt != nil {
		return nil
	}
	var next *time.Time
	if list.AutoRefresh {
		at := from.Add(time.Duration(list.RefreshIntervalMinutes) * time.Minute).UTC()
		next = &at
	}
	if list.Period == "year" {
		final := finalPullAt(list.Year)
		if next == nil || final.Before(*next) {
			next = &final
		}
	}
	return next
}

// retryPullAt spaces out the retries after failed pulls: one hour after the
// first failure, two after the second, and so on, never longer than the list's
// interval. A list without automatic pulls is not retried until its scheduled
// final pull.
func retryPullAt(list List, failures int, now time.Time) *time.Time {
	natural := nextPullAfter(list, now)
	if natural == nil {
		return nil
	}
	retry := now.Add(min(time.Duration(failures)*time.Hour, time.Duration(list.RefreshIntervalMinutes)*time.Minute)).UTC()
	if natural.After(now) && (natural.Before(retry) || !list.AutoRefresh) {
		return natural
	}
	return &retry
}

// dueGroup is the earliest time any list of one target is due.
type dueGroup struct {
	target Target
	dueAt  time.Time
	// later is the earliest due time after now, used while a run is active.
	later  *time.Time
	active bool
}

// loadDueGroups reads the due times of a workflow's enabled lists per target.
// A requested pull is due at once; a list of a disabled or incompatible source
// is not dispatched. A target whose latest run failed before it took its lists
// waits DispatchRetryDelay after that failure.
func loadDueGroups(ctx context.Context, db querier, code string, now time.Time) ([]dueGroup, error) {
	provider := ProviderDLsite
	if code == RemoteWorkflowCode {
		provider = ProviderRemote
	}
	rows, err := db.QueryContext(ctx, `
		SELECT COALESCE(list.file_source_id, 0), list.pull_requested_at,
			CASE WHEN list.final_at IS NULL THEN list.next_pull_at END
		FROM ranking_list AS list
		LEFT JOIN file_source AS source ON source.id = list.file_source_id
		WHERE list.enabled = 1 AND list.provider = ?
			AND (list.pull_requested_at IS NOT NULL OR (list.final_at IS NULL AND list.next_pull_at IS NOT NULL))
			AND (list.provider = 'dlsite' OR (source.enabled = 1 AND source.source_type IN (?, ?)))
	`, provider, filesource.TypeKikoeruCompatible, filesource.TypeKikoeruCompatible178)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	groups := map[int64]*dueGroup{}
	order := []int64{}
	for rows.Next() {
		var sourceID int64
		var requestedAt, nextPullAt sql.NullString
		if err := rows.Scan(&sourceID, &requestedAt, &nextPullAt); err != nil {
			return nil, err
		}
		group := groups[sourceID]
		if group == nil {
			group = &dueGroup{target: Target{Provider: provider, SourceID: sourceID}}
			groups[sourceID] = group
			order = append(order, sourceID)
		}
		group.add(requestedAt, now)
		group.add(nextPullAt, now)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]dueGroup, 0, len(order))
	for _, sourceID := range order {
		group := groups[sourceID]
		if group.dueAt.IsZero() {
			continue
		}
		active, err := activeRun(ctx, db, group.target)
		if err != nil {
			return nil, err
		}
		group.active = active.RunID > 0
		if !group.active {
			hold, err := unclaimedFailureHold(ctx, db, group.target)
			if err != nil {
				return nil, err
			}
			if hold.After(group.dueAt) {
				group.dueAt = hold
			}
		}
		result = append(result, *group)
	}
	return result, nil
}

func (group *dueGroup) add(raw sql.NullString, now time.Time) {
	at, ok := sqlutil.ParseTimestamp(raw.String)
	if !raw.Valid || !ok {
		return
	}
	if group.dueAt.IsZero() || at.Before(group.dueAt) {
		group.dueAt = at
	}
	if at.After(now) && (group.later == nil || at.Before(*group.later)) {
		group.later = &at
	}
}

// unclaimedFailureHold is when a target may be dispatched again after its
// latest run failed before it took any list. A run whose lists could not be
// taken consumed no request and no due pull, so its lists stay due; the delay
// keeps a persistent failure from queueing a failing run on every dispatch.
func unclaimedFailureHold(ctx context.Context, db querier, target Target) (time.Time, error) {
	runs, args := target.runCondition()
	args = append(args, WorkerType)
	var failedAt string
	err := db.QueryRowContext(ctx, `WITH latest AS (SELECT id, finished_at FROM workflow_run WHERE `+runs+` ORDER BY id DESC LIMIT 1)
		SELECT COALESCE(latest.finished_at, job.updated_at, '') FROM latest
		INNER JOIN workflow_job AS job ON job.workflow_run_id = latest.id AND job.worker_type = ?
		WHERE job.status = 'failed' AND json_valid(job.checkpoint_json)
			AND json_extract(job.checkpoint_json, '$.detail.listIds') IS NULL
		ORDER BY job.id DESC LIMIT 1`, args...).Scan(&failedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	at, ok := sqlutil.ParseTimestamp(failedAt)
	if !ok {
		return time.Time{}, nil
	}
	return at.Add(DispatchRetryDelay), nil
}

// nextDispatchAt is when a workflow's dispatcher should run next: the earliest
// due list of a target without an active run, or, while a target's run is
// active, its earliest later due time. A finished run plans again.
func nextDispatchAt(groups []dueGroup) *time.Time {
	var next *time.Time
	for _, group := range groups {
		candidate := &group.dueAt
		if group.active {
			candidate = group.later
		}
		if candidate != nil && (next == nil || candidate.Before(*next)) {
			at := *candidate
			next = &at
		}
	}
	return next
}

// EnsureDispatchers keeps one dispatch trigger for each pulling workflow,
// settles the pulls a stop interrupted, and plans the triggers from the lists.
func (s *Store) EnsureDispatchers(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, code := range workflowCodes {
		spec := WorkflowSpecFor(code)
		definitionID, err := spec.ensureTx(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workflow_trigger (workflow_definition_id, trigger_type, display_name, enabled, schedule_json, config_json)
			SELECT ?, 'schedule', ?, 1, '{}', '{}'
			WHERE NOT EXISTS (SELECT 1 FROM workflow_trigger WHERE workflow_definition_id = ?)
		`, definitionID, spec.Name, definitionID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.settleEndedPulls(ctx); err != nil {
		return err
	}
	return s.planDispatch(ctx)
}

// planDispatch replans both dispatchers. Every change to a list's schedule and
// every finished pull calls it. The lists are read and the plan written in one
// write transaction, so a replan that read the lists before a request cannot
// overwrite the plan of one that read them after it.
func (s *Store) planDispatch(ctx context.Context) error {
	tx, err := storage.BeginTxWithBusyRetry(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	for _, code := range workflowCodes {
		groups, err := loadDueGroups(ctx, tx, code, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE workflow_trigger
			SET next_run_at = ?, updated_at = CURRENT_TIMESTAMP
			WHERE trigger_type = 'schedule'
				AND workflow_definition_id IN (SELECT id FROM workflow_definition WHERE code = ?)
		`, sqlutil.OptionalTimestamp(nextDispatchAt(groups)), code); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PlanDispatch replans when the dispatchers run next after the lists or their
// runs changed. The change itself stands, so a failure is only logged.
func (s *Store) PlanDispatch(ctx context.Context) {
	if err := s.planDispatch(context.WithoutCancel(ctx)); err != nil {
		slog.Warn("ranking dispatch could not be planned", "error", err)
	}
}

// Dispatch queues one run for each target of a workflow with a due list and no
// active run, then plans the next dispatch. A run picks its lists when it
// starts, so a queued run also takes the lists that become due meanwhile.
func (s *Store) Dispatch(ctx context.Context, workflowCode string, triggerID int64) error {
	now := time.Now().UTC()
	claim, err := s.db.ExecContext(ctx, `
		UPDATE workflow_trigger SET last_run_at = ?, last_error_message = '', updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND enabled = 1 AND next_run_at IS NOT NULL AND next_run_at <= ?
	`, sqlutil.Timestamp(now), triggerID, sqlutil.Timestamp(now))
	if err != nil {
		return err
	}
	if claimed, err := claim.RowsAffected(); err != nil || claimed == 0 {
		return err
	}
	groups, err := loadDueGroups(ctx, s.db, workflowCode, now)
	if err != nil {
		return err
	}
	var dispatchErr error
	for _, group := range groups {
		if group.active || group.dueAt.After(now) {
			continue
		}
		_, err := s.Enqueue(ctx, group.target, workflow.RunTrigger{Type: "schedule", Reason: "rankings_due", ID: triggerID}, 0)
		if err != nil && !errors.Is(err, ErrRunActive) && dispatchErr == nil {
			dispatchErr = err
		}
	}
	if err := s.planDispatch(ctx); err != nil {
		return err
	}
	if dispatchErr != nil {
		_, err := s.db.ExecContext(ctx, `
			UPDATE workflow_trigger SET next_run_at = ?, last_error_message = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?
		`, sqlutil.Timestamp(now.Add(DispatchRetryDelay)), dispatchErr.Error(), triggerID)
		if err != nil {
			return err
		}
		return dispatchErr
	}
	return nil
}

// WorkflowState is one pulling workflow's latest run and next automatic
// dispatch, for the settings' links.
type WorkflowState struct {
	Code      string     `json:"code"`
	NextRunAt *string    `json:"nextRunAt"`
	LatestRun *LatestRun `json:"latestRun"`
}

type LatestRun struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// LoadWorkflowStates reads the state of both pulling workflows.
func (s *Store) LoadWorkflowStates(ctx context.Context) ([]WorkflowState, error) {
	states := make([]WorkflowState, 0, len(workflowCodes))
	for _, code := range workflowCodes {
		state := WorkflowState{Code: code}
		var nextRunAt sql.NullString
		err := s.db.QueryRowContext(ctx, `
			SELECT trigger.next_run_at FROM workflow_trigger AS trigger
			INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
			WHERE definition.code = ? AND trigger.trigger_type = 'schedule' AND trigger.enabled = 1
			ORDER BY trigger.id LIMIT 1
		`, code).Scan(&nextRunAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		state.NextRunAt = sqlutil.String(nextRunAt)
		var latest LatestRun
		err = s.db.QueryRowContext(ctx, `SELECT id, status FROM workflow_run WHERE workflow_code = ? ORDER BY id DESC LIMIT 1`, code).Scan(&latest.ID, &latest.Status)
		if err == nil {
			state.LatestRun = &latest
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		states = append(states, state)
	}
	return states, nil
}
