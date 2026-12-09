package workflow

import (
	"context"
	"database/sql"
	"errors"
)

// JobSlot is what scheduling reads of a queued or running job.
type JobSlot struct {
	JobID        int64
	WorkflowCode string
	WorkerType   string
	ResourceKey  string
}

// SchedulePolicy decides which queued jobs may run beside the running ones.
//
// At most Capacity jobs run at once. Two jobs that share a scheduling key
// never run at once, and an exclusive job runs only while no other job runs.
// Queue order is kept among the jobs that may start: the executor claims the
// first queued job the running jobs admit, and a waiting exclusive job holds
// back every job queued after it, so a stream of later jobs cannot starve it.
type SchedulePolicy struct {
	// Capacity is the most jobs that run at once; below 1 means 1.
	Capacity int
	// Keys returns the scheduling keys a job holds while it runs.
	Keys func(JobSlot) []string
	// Exclusive reports a job that runs only while no other job runs.
	Exclusive func(JobSlot) bool
}

// Fill returns the jobs the executor starts, in order, when every free job
// worker claims one now.
func (p SchedulePolicy) Fill(running, queued []JobSlot) []JobSlot {
	running = append([]JobSlot{}, running...)
	queued = append([]JobSlot{}, queued...)
	started := []JobSlot{}
	for {
		next, ok := p.Pick(running, queued)
		if !ok {
			return started
		}
		started = append(started, next)
		running = append(running, next)
		queued = withoutJob(queued, next.JobID)
	}
}

// Yields reports whether the running job self holds back a queued job: a job
// the executor would start next were self not running, and that self's slot
// or keys keep waiting. A job that works in steps gives up its slot between
// steps only then, since a queued job that may already start needs no slot of
// its own.
func (p SchedulePolicy) Yields(running []JobSlot, self int64, queued []JobSlot) bool {
	next, ok := p.Pick(withoutJob(running, self), withoutJob(queued, self))
	return ok && !p.Admits(running, next)
}

func withoutJob(jobs []JobSlot, jobID int64) []JobSlot {
	kept := make([]JobSlot, 0, len(jobs))
	for _, job := range jobs {
		if job.JobID != jobID {
			kept = append(kept, job)
		}
	}
	return kept
}

// Pick returns the first job in queue order that may start beside running.
func (p SchedulePolicy) Pick(running, queued []JobSlot) (JobSlot, bool) {
	if !p.hasRoom(running) {
		return JobSlot{}, false
	}
	for _, candidate := range queued {
		if p.Admits(running, candidate) {
			return candidate, true
		}
		if p.exclusive(candidate) {
			return JobSlot{}, false
		}
	}
	return JobSlot{}, false
}

// Admits reports whether candidate may start beside running.
func (p SchedulePolicy) Admits(running []JobSlot, candidate JobSlot) bool {
	if !p.hasRoom(running) {
		return false
	}
	if p.exclusive(candidate) {
		return len(running) == 0
	}
	held := map[string]bool{}
	for _, job := range running {
		if p.exclusive(job) {
			return false
		}
		for _, key := range p.keys(job) {
			held[key] = true
		}
	}
	for _, key := range p.keys(candidate) {
		if held[key] {
			return false
		}
	}
	return true
}

func (p SchedulePolicy) hasRoom(running []JobSlot) bool {
	return len(running) < max(p.Capacity, 1)
}

func (p SchedulePolicy) keys(job JobSlot) []string {
	if p.Keys == nil {
		return nil
	}
	return p.Keys(job)
}

func (p SchedulePolicy) exclusive(job JobSlot) bool {
	return p.Exclusive != nil && p.Exclusive(job)
}

// ClaimedJob is a job a runner claimed, with what its executor reads.
type ClaimedJob struct {
	JobSlot
	RunID          int64
	NodeRunID      int64
	PayloadJSON    string
	CheckpointJSON string
	ResumeCount    int
	RetryCount     int
	MaxRetries     int
	Priority       int
}

// QueuedJobFilter selects the queued jobs scheduling considers.
type QueuedJobFilter struct {
	// LayoutScanRunOnly keeps only the scan job of the library layout
	// migration's scan run, while the migration holds every other job.
	LayoutScanRunOnly bool
	Limit             int
}

const claimableQueuedJobCondition = `job.status = 'queued'
	AND run.status = 'queued'
	AND (job.available_at IS NULL OR job.available_at <= CURRENT_TIMESTAMP)`

// QueuedJobSlots lists the queued jobs that are due, in queue order: highest
// priority first, then by creation time and id. It lists only the first job of
// each workflow, worker type, and resource key. The jobs after it hold the
// same scheduling keys, one of which names their workflow, so none of them
// starts before it, and a long queue of one kind of job, such as a bulk Fetch,
// cannot push the other jobs past the limit.
func (s *Store) QueuedJobSlots(ctx context.Context, filter QueuedJobFilter) ([]JobSlot, error) {
	limit := filter.Limit
	if limit < 1 {
		limit = 1
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workflow_code, worker_type, resource_key
		FROM (
			SELECT job.id, run.workflow_code, job.worker_type, job.resource_key,
				job.priority, job.created_at,
				ROW_NUMBER() OVER (
					PARTITION BY run.workflow_code, job.worker_type, job.resource_key
					ORDER BY job.priority DESC, job.created_at ASC, job.id ASC
				) AS group_position
			FROM workflow_job AS job
			INNER JOIN workflow_run AS run ON run.id = job.workflow_run_id
			WHERE `+claimableQueuedJobCondition+`
				AND (? = 0 OR (job.worker_type = 'local_library_scan' AND
					job.workflow_run_id = (SELECT scan_run_id FROM library_layout_migration WHERE id = 1)))
		)
		WHERE group_position = 1
		ORDER BY priority DESC, created_at ASC, id ASC
		LIMIT ?
	`, filter.LayoutScanRunOnly, limit)
	if err != nil {
		return nil, err
	}
	return scanJobSlots(rows)
}

// RunningJobSlots lists every running job, including one whose executor
// stopped without settling it: until the orphan sweep settles such a job, it
// keeps its keys.
func (s *Store) RunningJobSlots(ctx context.Context) ([]JobSlot, error) {
	return runningJobSlots(ctx, s.db)
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func runningJobSlots(ctx context.Context, db rowsQuerier) ([]JobSlot, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT job.id, run.workflow_code, job.worker_type, job.resource_key
		FROM workflow_job AS job
		INNER JOIN workflow_run AS run ON run.id = job.workflow_run_id
		WHERE job.status = 'running'
	`)
	if err != nil {
		return nil, err
	}
	return scanJobSlots(rows)
}

func scanJobSlots(rows *sql.Rows) ([]JobSlot, error) {
	defer func() { _ = rows.Close() }()
	slots := []JobSlot{}
	for rows.Next() {
		var slot JobSlot
		if err := rows.Scan(&slot.JobID, &slot.WorkflowCode, &slot.WorkerType, &slot.ResourceKey); err != nil {
			return nil, err
		}
		slots = append(slots, slot)
	}
	return slots, rows.Err()
}

// ClaimJob claims a due queued job for runnerID when policy admits it beside
// the jobs running when the claim commits, and marks its run and node running.
// It reports false, without error, when the job is no longer due and queued
// or the running jobs do not admit it.
func (s *Store) ClaimJob(ctx context.Context, runnerID string, jobID int64, policy SchedulePolicy) (ClaimedJob, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ClaimedJob{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var job ClaimedJob
	err = tx.QueryRowContext(ctx, `
		SELECT job.id, run.workflow_code, job.worker_type, job.resource_key,
			job.workflow_run_id, COALESCE(job.workflow_node_run_id, 0), job.payload_json, job.checkpoint_json,
			job.resume_count, job.retry_count, job.max_retries, job.priority
		FROM workflow_job AS job
		INNER JOIN workflow_run AS run ON run.id = job.workflow_run_id
		WHERE job.id = ? AND `+claimableQueuedJobCondition,
		jobID).Scan(&job.JobID, &job.WorkflowCode, &job.WorkerType, &job.ResourceKey,
		&job.RunID, &job.NodeRunID, &job.PayloadJSON, &job.CheckpointJSON,
		&job.ResumeCount, &job.RetryCount, &job.MaxRetries, &job.Priority)
	if errors.Is(err, sql.ErrNoRows) {
		return ClaimedJob{}, false, tx.Commit()
	}
	if err != nil {
		return ClaimedJob{}, false, err
	}
	running, err := runningJobSlots(ctx, tx)
	if err != nil {
		return ClaimedJob{}, false, err
	}
	if !policy.Admits(running, job.JobSlot) {
		return ClaimedJob{}, false, tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE workflow_job
		SET status = 'running',
			locked_by = ?,
			locked_at = CURRENT_TIMESTAMP,
			heartbeat_at = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
			AND status = 'queued'
	`, runnerID, job.JobID)
	if err != nil {
		return ClaimedJob{}, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return ClaimedJob{}, false, err
	}
	if rows == 0 {
		return ClaimedJob{}, false, tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_run
		SET status = 'running',
			started_at = COALESCE(started_at, CURRENT_TIMESTAMP)
		WHERE id = ?
			AND status = 'queued'
	`, job.RunID); err != nil {
		return ClaimedJob{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_node_run
		SET status = 'running',
			started_at = COALESCE(started_at, CURRENT_TIMESTAMP)
		WHERE id = ?
			AND status = 'queued'
	`, job.NodeRunID); err != nil {
		return ClaimedJob{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return ClaimedJob{}, false, err
	}
	return job, true, nil
}
