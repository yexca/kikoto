package ranking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage"
)

// A run takes its lists when it starts: it consumes their requests and
// reserves their next automatic pulls, and its job's checkpoint keeps which
// lists it took and whether their schedules are settled. A run that ends
// without settling them, cancelled or interrupted, is settled from that
// checkpoint.

const settleTimeout = 10 * time.Second

type pullCheckpoint struct {
	Phase           string       `json:"phase"`
	Detail          pullProgress `json:"detail"`
	ProgressCurrent int          `json:"progressCurrent"`
	ProgressTotal   int          `json:"progressTotal"`
	ScheduleSettled int          `json:"rankingScheduleSettled"`
}

type pullProgress struct {
	// ListIDs is null until the run took its lists.
	ListIDs []int64 `json:"listIds"`
	Pulled  int     `json:"pulled"`
}

func encodePullCheckpoint(listIDs []int64, pulled, total int) (string, error) {
	encoded, err := json.Marshal(pullCheckpoint{
		Phase: "pull", Detail: pullProgress{ListIDs: listIDs, Pulled: pulled}, ProgressCurrent: pulled, ProgressTotal: total,
	})
	return string(encoded), err
}

// dueListsWhere selects a target's requests and automatic pulls due when its
// executor starts. Requests made after that claim belong to its next run,
// including requests within the same timestamp second.
func dueListsWhere(target Target, now time.Time) (string, []any) {
	where := `list.enabled = 1 AND list.provider = ?
		AND (list.pull_requested_at IS NOT NULL OR (list.final_at IS NULL AND list.next_pull_at IS NOT NULL AND list.next_pull_at <= ?))`
	args := []any{target.Provider, sqlutil.Timestamp(now)}
	if target.Provider == ProviderRemote {
		where += " AND list.file_source_id = ?"
		args = append(args, target.SourceID)
	}
	return where, args
}

// interruptedPullAt reserves the list's next automatic opportunity before
// outbound work. Cancelling the current pull does not replay it at once,
// including a final annual pull whose due date is already past.
func interruptedPullAt(list List, now time.Time) *time.Time {
	next := nextPullAfter(list, now)
	if next != nil && !next.After(now) {
		at := now.Add(time.Duration(list.RefreshIntervalMinutes) * time.Minute)
		next = &at
	}
	return next
}

// claimLists commits the selected lists, consumed requests, and a fallback
// schedule together. The checkpoint survives a process stop after a request
// was consumed; a retry reuses the claim without taking new requests.
func (s *Store) claimLists(ctx context.Context, jobID int64, target Target, now time.Time) ([]List, error) {
	tx, err := storage.BeginTxWithBusyRetry(ctx, s.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT job.checkpoint_json FROM workflow_job AS job
		JOIN workflow_run AS run ON run.id = job.workflow_run_id
		WHERE job.id = ? AND job.status = 'running' AND run.status = 'running'`, jobID).Scan(&raw); err != nil {
		return nil, err
	}
	var checkpoint pullCheckpoint
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
		return nil, err
	}
	if checkpoint.Detail.ListIDs != nil {
		lists, err := loadListsByID(ctx, tx, checkpoint.Detail.ListIDs)
		if err != nil {
			return nil, err
		}
		return lists, tx.Commit()
	}
	where, args := dueListsWhere(target, now)
	lists, err := loadLists(ctx, tx, 0, where, args...)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(lists))
	total := 0
	for _, list := range lists {
		ids = append(ids, list.ID)
		total += len(list.Variants)
		if _, err := tx.ExecContext(ctx, `UPDATE ranking_list SET pull_requested_at = NULL, next_pull_at = ? WHERE id = ?`,
			sqlutil.OptionalTimestamp(interruptedPullAt(list, now)), list.ID); err != nil {
			return nil, err
		}
	}
	encoded, err := encodePullCheckpoint(ids, 0, total)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_job SET checkpoint_json = ?, progress_current = 0, progress_total = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		encoded, total, jobID); err != nil {
		return nil, err
	}
	// The run names the lists it pulls, so its result is compared with other
	// runs of the same lists only.
	listIDs, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_run SET input_json = json_set(input_json, '$.list_ids', json(?))
		WHERE id = (SELECT workflow_run_id FROM workflow_job WHERE id = ?)`, string(listIDs), jobID); err != nil {
		return nil, err
	}
	return lists, tx.Commit()
}

// updatePullCheckpoint only advances a live executor's progress. A
// cancellation's durable schedule settlement is never replaced by a late
// progress write.
func (s *Store) updatePullCheckpoint(ctx context.Context, jobID int64, listIDs []int64, pulled, total int) error {
	encoded, err := encodePullCheckpoint(listIDs, pulled, total)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE workflow_job
		SET checkpoint_json = ?, progress_current = ?, progress_total = ?, heartbeat_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND status = 'running'`, encoded, pulled, total, jobID)
	return err
}

func markScheduleSettledTx(ctx context.Context, tx *sql.Tx, jobID int64, settled bool) error {
	_, err := tx.ExecContext(ctx, `UPDATE workflow_job
		SET checkpoint_json = json_set(checkpoint_json, '$.rankingScheduleSettled', ?) WHERE id = ?`, settled, jobID)
	return err
}

// CancelRunTx settles the schedules of a run inside the transaction that
// cancels it. An unstarted run's requests are consumed. A started run has
// already consumed them, so any remaining request is kept for the next run.
func (s *Store) CancelRunTx(ctx context.Context, tx *sql.Tx, runID int64) error {
	return settleRunTx(ctx, tx, runID, time.Now().UTC(), true)
}

// settleRunTx settles a run that ended without settling its schedules. A
// cancelled run that never took its lists consumes their requests as its
// cancellation does; one that failed or was interrupted before it took them
// consumed nothing, so its requests and due pulls stay and the dispatcher
// retries its target after DispatchRetryDelay.
func settleRunTx(ctx context.Context, tx *sql.Tx, runID int64, now time.Time, cancelling bool) error {
	var jobID int64
	var payloadJSON, checkpointJSON, jobStatus string
	err := tx.QueryRowContext(ctx, `SELECT id, payload_json, checkpoint_json, status FROM workflow_job
		WHERE workflow_run_id = ? AND worker_type = ? ORDER BY id DESC LIMIT 1`, runID, WorkerType).
		Scan(&jobID, &payloadJSON, &checkpointJSON, &jobStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var checkpoint pullCheckpoint
	if err := json.Unmarshal([]byte(checkpointJSON), &checkpoint); err != nil {
		return err
	}
	if checkpoint.ScheduleSettled != 0 {
		return nil
	}
	var payload jobPayload
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return err
	}
	// Recovery may also encounter earlier terminal runs. Their target's newer
	// run owns its schedule and must not be changed by the older settlement.
	condition, args := payload.runCondition()
	var newer bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workflow_run WHERE "+condition+" AND id > ?)", append(args, runID)...).Scan(&newer); err != nil {
		return err
	}
	claimed := checkpoint.Detail.ListIDs != nil
	if !newer && (claimed || cancelling || jobStatus == "cancelled") {
		var lists []List
		if claimed {
			lists, err = loadListsByID(ctx, tx, checkpoint.Detail.ListIDs)
		} else {
			where, args := dueListsWhere(payload.Target, now)
			lists, err = loadLists(ctx, tx, 0, where, args...)
		}
		if err != nil {
			return err
		}
		for _, list := range lists {
			if _, err := tx.ExecContext(ctx, `UPDATE ranking_list
				SET pull_requested_at = CASE WHEN ? THEN NULL ELSE pull_requested_at END, next_pull_at = ? WHERE id = ?`,
				!claimed, sqlutil.OptionalTimestamp(interruptedPullAt(list, now)), list.ID); err != nil {
				return err
			}
		}
	}
	return markScheduleSettledTx(ctx, tx, jobID, true)
}

// unsettledPullsSQL selects terminal pulls whose schedules are not settled.
// Its first two terms are those of the partial index
// idx_workflow_job_ranking_unsettled, so a coordinator tick reads only the
// pulls still queued, running, or awaiting settlement, not the job history.
// The unary plus keeps the status terms from choosing the status indexes,
// which cover every job.
const unsettledPullsSQL = `SELECT workflow_run_id FROM workflow_job
	WHERE worker_type = '` + WorkerType + `'
		AND COALESCE(json_extract(checkpoint_json, '$.rankingScheduleSettled'), 0) = 0
		AND (+status IN ('failed', 'cancelled')
			OR (+status IN ('succeeded', 'partial') AND json_extract(checkpoint_json, '$.rankingScheduleSettled') = 0))
	ORDER BY id DESC LIMIT 32`

// settleEndedPulls settles a bounded batch of terminal pulls whose executor or
// cancellation did not finish schedule settlement.
func (s *Store) settleEndedPulls(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, unsettledPullsSQL)
	if err != nil {
		return err
	}
	runIDs := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		runIDs = append(runIDs, id)
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return err
	}
	for _, id := range runIDs {
		if err := s.settleEndedPull(ctx, id); err != nil {
			return err
		}
	}
	if len(runIDs) > 0 {
		return s.planDispatch(ctx)
	}
	return nil
}

func (s *Store) settleEndedPull(ctx context.Context, runID int64) error {
	tx, err := storage.BeginTxWithBusyRetry(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := settleRunTx(ctx, tx, runID, time.Now().UTC(), false); err != nil {
		return err
	}
	return tx.Commit()
}

// SettleEndedPulls settles the pulls that ended without settling their
// schedules. The job runner and the coordinator repeat it, so a failed
// settlement write is retried without resending the cancelled or interrupted
// pull.
func (s *Store) SettleEndedPulls(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	if err := s.settleEndedPulls(ctx); err != nil {
		slog.Warn("ranking interrupted schedules could not be settled", "error", err)
	}
}
