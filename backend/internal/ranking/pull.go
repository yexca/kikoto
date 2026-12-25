package ranking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/textvalue"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// WorkerType is the worker type of the job that pulls lists.
const WorkerType = "ranking_pull"

// The nodes of a pull run.
const (
	pullNodeID   = "pull"
	recordNodeID = "record"
)

var (
	ErrRunActive     = errors.New("a ranking pull is already active")
	ErrNothingToPull = errors.New("no enabled ranking to refresh")
	// ErrSourceUnavailable marks a remote list whose source is disabled,
	// removed, or no longer compatible; its last snapshot stays readable.
	ErrSourceUnavailable = workflow.NewCodedFailure(workflow.FailureSourceMisconfigured, "remote source is unavailable")
)

// Target is what one pull run covers: every DLsite list, or the lists of one
// remote source.
type Target struct {
	Provider string `json:"provider"`
	SourceID int64  `json:"sourceId,omitempty"`
}

// runCondition selects the target's runs from workflow_run.
func (target Target) runCondition() (string, []any) {
	condition, args := "workflow_code = ?", []any{workflowCodeFor(target.Provider)}
	if target.Provider == ProviderRemote {
		condition += " AND json_valid(input_json) AND CAST(json_extract(input_json, '$.source_id') AS INTEGER) = ?"
		args = append(args, target.SourceID)
	}
	return condition, args
}

type jobPayload struct {
	Target
	RequestedByUserID int64 `json:"requestedByUserId,omitempty"`
}

// Outcome is what one pull of one variant recorded.
type Outcome struct {
	ListID             int64  `json:"listId"`
	VariantID          int64  `json:"variantId"`
	ReleaseWindow      string `json:"releaseWindow"`
	Sort               string `json:"sort"`
	Status             string `json:"status"`
	Items              int    `json:"items"`
	Changed            bool   `json:"changed"`
	New                int    `json:"new"`
	Reentered          int    `json:"reentered"`
	Dropped            int    `json:"dropped"`
	SkippedWithoutCode int    `json:"skippedWithoutCode"`
	// Final marks the last pull of an annual list after its year.
	Final bool `json:"final,omitempty"`
}

// RunResult is a pull run as its request returns it and its summary keeps it.
type RunResult struct {
	RunID        int64     `json:"runId"`
	JobID        int64     `json:"jobId"`
	WorkflowCode string    `json:"workflowCode"`
	Status       string    `json:"status"`
	Lists        []Outcome `json:"lists"`
	Failures     []string  `json:"failures"`
}

func newRunResult(target Target) RunResult {
	return RunResult{WorkflowCode: workflowCodeFor(target.Provider), Lists: []Outcome{}, Failures: []string{}}
}

// activeRun returns the queued or running pull of a target, if any: one per
// workflow for DLsite and one per source for remote lists.
func activeRun(ctx context.Context, db querier, target Target) (RunResult, error) {
	result := newRunResult(target)
	condition, args := target.runCondition()
	err := db.QueryRowContext(ctx, "SELECT id, status FROM workflow_run WHERE "+condition+" AND status IN ('queued', 'running') ORDER BY id DESC LIMIT 1", args...).
		Scan(&result.RunID, &result.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return RunResult{}, nil
	}
	return result, err
}

// Enqueue queues one pull run for a target. A run picks the due and requested
// lists when it starts. While one is queued or running, the request returns it
// with ErrRunActive.
func (s *Store) Enqueue(ctx context.Context, target Target, trigger workflow.RunTrigger, requestedBy int64) (RunResult, error) {
	resourceKey := "metadata:provider"
	if target.Provider == ProviderRemote {
		var err error
		if resourceKey, err = s.remoteResourceKey(ctx, target.SourceID); err != nil {
			return RunResult{}, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RunResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	active, err := activeRun(ctx, tx, target)
	if err != nil {
		return RunResult{}, err
	}
	if active.RunID > 0 {
		return active, ErrRunActive
	}
	spec := WorkflowSpecFor(workflowCodeFor(target.Provider))
	definitionID, err := spec.ensureTx(ctx, tx)
	if err != nil {
		return RunResult{}, err
	}
	result := newRunResult(target)
	result.Status = "queued"
	input := map[string]any{"provider": target.Provider}
	if target.Provider == ProviderRemote {
		input["source_id"] = target.SourceID
	}
	if requestedBy > 0 {
		input[workflow.RunRequesterKey] = requestedBy
	}
	runID, err := workflow.InsertRun(ctx, tx, definitionID, spec.Code, spec.Name, "queued", trigger.Type, trigger.Reason, input, result)
	if err != nil {
		return RunResult{}, err
	}
	if trigger.ID > 0 {
		if err := workflow.SetRunTrigger(ctx, tx, runID, trigger.ID); err != nil {
			return RunResult{}, err
		}
	}
	var firstNodeID int64
	for index, node := range spec.Nodes {
		id, err := workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{
			NodeID: node["id"], NodeType: node["type"], DisplayName: node["displayName"], Position: index + 1, Status: "queued",
		})
		if err != nil {
			return RunResult{}, err
		}
		if index == 0 {
			firstNodeID = id
		}
	}
	jobID, err := workflow.InsertJob(ctx, tx, runID, workflow.JobSpec{
		NodeRunID: firstNodeID, WorkerType: WorkerType, Status: "queued",
		Priority: workflow.JobPriorityForTrigger(trigger.Type), ResourceKey: resourceKey,
		Payload:    jobPayload{Target: target, RequestedByUserID: requestedBy},
		Checkpoint: map[string]any{"phase": "queued"}, Recoverable: false, MaxRetries: 1,
	})
	if err != nil {
		return RunResult{}, err
	}
	if err := s.workflows.CommitQueuedJob(tx); err != nil {
		return RunResult{}, err
	}
	result.RunID, result.JobID = runID, jobID
	return result, nil
}

// RequestPulls asks for a pull of each named enabled list, or of every enabled
// list when listIDs is empty, and queues the run of each target. A target
// whose run is already active keeps the request for that run when it is still
// queued, and for the next run otherwise. Lists of a disabled or incompatible
// source wait until the source is available again. With no list to pull it
// returns ErrNothingToPull.
func (s *Store) RequestPulls(ctx context.Context, listIDs []int64, requestedBy int64, reason string) ([]RunResult, error) {
	targets, err := s.recordPullRequests(ctx, listIDs)
	if err != nil {
		return nil, err
	}
	runs := make([]RunResult, 0, len(targets))
	var firstErr error
	for _, target := range targets {
		run, err := s.Enqueue(ctx, target, workflow.RunTrigger{Type: "manual", Reason: reason}, requestedBy)
		if err != nil && !errors.Is(err, ErrRunActive) {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err != nil {
			if err := workflow.FollowRequestedRun(ctx, s.db, run.RunID); err != nil {
				return nil, err
			}
		}
		runs = append(runs, run)
	}
	s.PlanDispatch(ctx)
	if len(runs) == 0 {
		return nil, firstErr
	}
	return runs, nil
}

// recordPullRequests marks the lists a request names and returns the targets
// that pull them.
func (s *Store) recordPullRequests(ctx context.Context, listIDs []int64) ([]Target, error) {
	where := `enabled = 1 AND (provider = 'dlsite' OR file_source_id IN (
		SELECT id FROM file_source WHERE enabled = 1 AND source_type IN (` + catalogSourceTypesSQL + `)
	))`
	args := []any{}
	if len(listIDs) > 0 {
		named, ids := sqlutil.Int64InQuery(" AND id IN (%s)", listIDs)
		where, args = where+named, ids
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT provider, COALESCE(file_source_id, 0) FROM ranking_list WHERE "+where+" ORDER BY provider, 2", args...)
	if err != nil {
		return nil, err
	}
	targets := []Target{}
	for rows.Next() {
		var target Target
		if err := rows.Scan(&target.Provider, &target.SourceID); err != nil {
			_ = rows.Close()
			return nil, err
		}
		targets = append(targets, target)
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, ErrNothingToPull
	}
	if _, err := tx.ExecContext(ctx, "UPDATE ranking_list SET pull_requested_at = COALESCE(pull_requested_at, ?) WHERE "+where,
		append([]any{sqlutil.Timestamp(time.Now())}, args...)...); err != nil {
		return nil, err
	}
	return targets, tx.Commit()
}

// PulledItem is one ranked work as its provider returned it.
type PulledItem struct {
	Code         string
	Title        string
	Maker        string
	RemoteWorkID int64
	CoverURL     string
}

// Pull is one order of one list as its provider returned it, best rank first.
type Pull struct {
	Items              []PulledItem
	SkippedWithoutCode int
}

// Puller asks a list's provider for one of its orders. A remote list whose
// source cannot be asked fails with ErrSourceUnavailable.
type Puller interface {
	Pull(ctx context.Context, list List, variant Variant) (Pull, error)
}

// pullTask is one variant of one list a run pulls.
type pullTask struct {
	list    List
	variant Variant
	pull    Pull
	err     error
}

func (task *pullTask) outcome(status string) Outcome {
	return Outcome{ListID: task.list.ID, VariantID: task.variant.ID, ReleaseWindow: task.variant.ReleaseWindow, Sort: task.variant.Sort, Status: status}
}

// RunPull executes a claimed pull job: it takes the lists due now, asks puller
// for each of their orders, and records the snapshots, the next pulls, and the
// run's result. An order that fails keeps its last snapshot.
func (s *Store) RunPull(ctx context.Context, lease workflow.JobLease, payloadJSON string, puller Puller, now func() time.Time) error {
	var payload jobPayload
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return s.failBeforeClaim(ctx, lease, "Ranking pull input is invalid", err)
	}
	nodeIDs, err := workflow.NodeRunIDs(ctx, s.db, lease.RunID)
	if err != nil {
		return s.failBeforeClaim(ctx, lease, err.Error(), err)
	}
	if err := s.workflows.StartNode(ctx, lease, nodeIDs[pullNodeID]); err != nil {
		return s.failBeforeClaim(ctx, lease, "Rankings could not be loaded", err)
	}
	lists, err := s.claimLists(ctx, lease.JobID, payload.Target, now().UTC())
	if err != nil {
		return s.failBeforeClaim(ctx, lease, "Rankings could not be loaded", err)
	}
	tasks := []*pullTask{}
	listIDs := make([]int64, 0, len(lists))
	for _, list := range lists {
		listIDs = append(listIDs, list.ID)
		for _, variant := range list.Variants {
			tasks = append(tasks, &pullTask{list: list, variant: variant})
		}
	}
	pullFailures := []string{}
	for index, task := range tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		task.pull, task.err = puller.Pull(ctx, task.list, task.variant)
		if task.err != nil {
			message := fmt.Sprintf("%s: %s", variantLabel(task.list, task.variant), task.err.Error())
			pullFailures = append(pullFailures, message)
			logProgressWrite(ctx, "record workflow run event ranking_pull_failed", lease, s.workflows.RecordEvent(ctx, lease.RunID, "warning", "ranking_pull_failed", message,
				map[string]any{"list_id": task.list.ID, "variant_id": task.variant.ID}))
		}
		logProgressWrite(ctx, "checkpoint ranking pull", lease, s.updatePullCheckpoint(ctx, lease.JobID, listIDs, index+1, len(tasks)))
	}
	if err := s.workflows.StartNode(ctx, lease, nodeIDs[recordNodeID]); err != nil {
		return err
	}
	recorded, err := s.recordTasks(ctx, lease.RunID, lists, tasks, now)
	if err != nil {
		return err
	}
	result := newRunResult(payload.Target)
	result.RunID, result.JobID, result.Lists = lease.RunID, lease.JobID, recorded.outcomes
	result.Failures = append(append(result.Failures, pullFailures...), recorded.failures...)
	err = s.finishPull(ctx, lease, nodeIDs, result, pullFailures, recorded)
	s.PlanDispatch(ctx)
	return err
}

// recordedTasks is what the record step of a run did.
type recordedTasks struct {
	outcomes []Outcome
	failures []string
	// causes is why the variants without a snapshot failed.
	causes workflow.FailureTally
	// schedulesSettled is false when a list's next pull could not be written.
	schedulesSettled bool
}

func (s *Store) recordTasks(ctx context.Context, runID int64, lists []List, tasks []*pullTask, now func() time.Time) (recordedTasks, error) {
	recorded := recordedTasks{outcomes: []Outcome{}, failures: []string{}, schedulesSettled: true}
	failedByList := map[int64][]*pullTask{}
	for _, task := range tasks {
		if task.err == nil {
			outcome, err := s.RecordPull(ctx, task.variant, runID, task.pull, now().UTC())
			if err == nil {
				outcome.ListID = task.list.ID
				recorded.outcomes = append(recorded.outcomes, outcome)
				continue
			}
			if ctx.Err() != nil {
				return recorded, ctx.Err()
			}
			task.err = err
			recorded.failures = append(recorded.failures, fmt.Sprintf("%s: %s", variantLabel(task.list, task.variant), err.Error()))
			slog.Warn("ranking snapshot could not be recorded", "list_id", task.list.ID, "variant_id", task.variant.ID, "error", err)
		}
		recorded.causes.Add(runfailure.Classify(task.err))
		status := pullFailureStatus(task.err)
		recorded.outcomes = append(recorded.outcomes, task.outcome(status))
		failedByList[task.list.ID] = append(failedByList[task.list.ID], task)
		if err := s.recordVariantFailure(ctx, task.variant, status, task.err.Error()); err != nil {
			slog.Warn("ranking pull failure could not be recorded", "variant_id", task.variant.ID, "error", err)
		}
	}
	for _, list := range lists {
		failed := failedByList[list.ID]
		status, message := "succeeded", ""
		if len(failed) > 0 {
			status, message = pullFailureStatus(failed[0].err), failed[0].err.Error()
			if len(failed) < len(list.Variants) {
				status = "partial"
			}
		}
		final, err := s.recordListPull(ctx, list, status, message, now().UTC())
		if err != nil {
			recorded.schedulesSettled = false
			slog.Warn("ranking schedule could not be recorded", "list_id", list.ID, "error", err)
			recorded.failures = append(recorded.failures, fmt.Sprintf("%s schedule: %s", variantLabel(list, Variant{}), err.Error()))
			continue
		}
		for index := range recorded.outcomes {
			if final && recorded.outcomes[index].ListID == list.ID {
				recorded.outcomes[index].Final = true
			}
		}
	}
	return recorded, nil
}

// finishPull records the run's result. The run is failed only when no variant
// was recorded: its failures mix variants that were not pulled or recorded
// with lists whose schedule was not written.
func (s *Store) finishPull(ctx context.Context, lease workflow.JobLease, nodeIDs map[string]int64, result RunResult, pullFailures []string, record recordedTasks) error {
	succeeded, changed := 0, 0
	for _, outcome := range result.Lists {
		if outcome.Status == "succeeded" {
			succeeded++
		}
		if outcome.Changed {
			changed++
		}
	}
	result.Status = stepStatus(result.Failures, succeeded)
	node := func(id string, output map[string]any, failures []string, succeeded int) workflow.NodeResult {
		return workflow.NodeResult{NodeRunID: nodeIDs[id], Status: stepStatus(failures, succeeded), Output: output, ErrorMessage: strings.Join(failures, "\n")}
	}
	_, err := s.workflows.FinishJob(ctx, lease, workflow.JobResult{
		Status: result.Status, ErrorMessage: strings.Join(result.Failures, "\n"), TriggerError: "Ranking pull completed with some failures",
		FailureCode: record.causes.Code(len(result.Failures)),
		Nodes: []workflow.NodeResult{
			node(pullNodeID, map[string]any{"variants": len(result.Lists), "failed": len(pullFailures)}, pullFailures, len(result.Lists)-len(pullFailures)),
			node(recordNodeID, map[string]any{"recorded": succeeded, "changed": changed, "lists": result.Lists}, record.failures, succeeded),
		},
		Summary: result,
	}, func(tx *sql.Tx) error { return markScheduleSettledTx(ctx, tx, lease.JobID, record.schedulesSettled) })
	return err
}

func stepStatus(failures []string, succeeded int) string {
	switch {
	case len(failures) == 0:
		return "succeeded"
	case succeeded > 0:
		return "partial"
	default:
		return "failed"
	}
}

// failBeforeClaim fails a run that stopped before it took its lists. It
// consumed no request and no due pull, so its schedule settlement has nothing
// to do; the dispatcher waits DispatchRetryDelay before it queues the target
// again. A stop or cancellation settles the job itself.
func (s *Store) failBeforeClaim(ctx context.Context, lease workflow.JobLease, message string, runErr error) error {
	if ctx.Err() != nil {
		return runErr
	}
	if _, settleErr := s.db.ExecContext(ctx, `UPDATE workflow_job
		SET checkpoint_json = json_set(checkpoint_json, '$.rankingScheduleSettled', 1) WHERE id = ? AND status = 'running'`, lease.JobID); settleErr != nil {
		slog.Warn("ranking pull without lists could not be marked settled", "job_id", lease.JobID, "error", settleErr)
	}
	workflow.LogWriteError(ctx, slog.LevelError, "fail workflow job", s.workflows.FailJob(ctx, lease, message, runfailure.Classify(runErr)), leaseLogAttrs(lease)...)
	s.PlanDispatch(ctx)
	return runErr
}

// logProgressWrite logs a failed write of the run's progress, which a later
// write replaces.
func logProgressWrite(ctx context.Context, write string, lease workflow.JobLease, err error) {
	workflow.LogWriteError(ctx, slog.LevelWarn, write, err, leaseLogAttrs(lease)...)
}

func leaseLogAttrs(lease workflow.JobLease) []any {
	return []any{"run_id", lease.RunID, "job_id", lease.JobID, "worker_type", WorkerType}
}

func pullFailureStatus(err error) string {
	if errors.Is(err, ErrSourceUnavailable) {
		return "source_unavailable"
	}
	return "failed"
}

// variantLabel names a list's order in run logs.
func variantLabel(list List, variant Variant) string {
	if list.Provider == ProviderRemote {
		return "remote source " + textvalue.FirstNonBlankTrimmed(list.SourceName, "ranking")
	}
	label := "DLsite " + list.Period
	if list.Period == "year" {
		label = fmt.Sprintf("DLsite year %d", list.Year)
	}
	if variant.ReleaseWindow != "" {
		label += " (" + variant.ReleaseWindow + ")"
	}
	if variant.Sort != "" {
		label += " by " + variant.Sort
	}
	return label
}
