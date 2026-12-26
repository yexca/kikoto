package workflow

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
)

// NotificationWorkflowRun is the notification type of a run its requester
// follows. A Fetch and a Track keep types of their own, which older clients
// show and the Track status endpoint authorizes by.
const NotificationWorkflowRun = "workflow_run"

// followedNotificationTypesSQL are the types that report how a run ended. The
// others are news a run produced, which no outcome changes.
const followedNotificationTypesSQL = `('remote_fetch', 'remote_track', 'metadata_onboarding', '` + NotificationWorkflowRun + `')`

// nextNotificationSequenceSQL is the next message number of the account that
// userColumn names. Writers are serialized, so a reader that has seen a number
// has seen every message up to it. Database cleanup and a deleted run take
// rows with their numbers away, so a number is at least the current time in
// milliseconds: a client that saw the deleted message must not take the next
// one for it.
func nextNotificationSequenceSQL(userColumn string) string {
	return `(SELECT MAX(COALESCE(MAX(numbered.sequence), 0) + 1, CAST(unixepoch('subsec') * 1000 AS INTEGER)) FROM workflow_notification AS numbered WHERE numbered.user_id = ` + userColumn + `)`
}

// unfinishedBatchSQL holds a message back while the request behind it still
// has a run that has not ended once, so a batch is one message, not one that
// grows. A run retried later has a sequence and holds nothing back.
const unfinishedBatchSQL = `(notification.batch_key != '' AND EXISTS (
	SELECT 1 FROM workflow_notification AS sibling
	INNER JOIN workflow_run AS sibling_run ON sibling_run.id = sibling.workflow_run_id
	WHERE sibling.batch_key = notification.batch_key AND sibling.batch_key != '' AND sibling.user_id = notification.user_id
		AND sibling.sequence = 0 AND sibling_run.status IN ('queued', 'running')))`

type notificationExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type runRequester struct {
	userID   int64
	batchKey string
}

type runRequesterContextKey struct{}

// WithRequester marks ctx as one request made by an account. A manual run
// queued under it notifies that account when it ends, and every run queued
// under the same ctx is one message.
func WithRequester(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, runRequesterContextKey{}, runRequester{userID: userID, batchKey: rand.Text()})
}

// FollowRequestedRun lets the account that made the current request follow a
// run: InsertRun does so for a run it queues, and a caller does for a run the
// request joined or resumed. Without a requester, as for a schedule or a run
// another job starts, it does nothing.
func FollowRequestedRun(ctx context.Context, execer notificationExecer, runID int64) error {
	requester, ok := ctx.Value(runRequesterContextKey{}).(runRequester)
	if !ok || requester.userID <= 0 {
		return nil
	}
	return followRunFrom(ctx, execer, runID,
		`SELECT ? AS user_id, NULL AS notification_type, ? AS batch_key`, requester.userID, requester.batchKey)
}

// FollowRequeuedRun follows a run queued again. A retry by hand is the
// requester's to follow. Any other is part of the same attempt, whose passing
// failure nobody was told about, so its followers wait again.
func FollowRequeuedRun(ctx context.Context, execer notificationExecer, runID int64) error {
	if requester, ok := ctx.Value(runRequesterContextKey{}).(runRequester); ok && requester.userID > 0 {
		return FollowRequestedRun(ctx, execer, runID)
	}
	_, err := execer.ExecContext(ctx, `
		UPDATE workflow_notification SET status = 'pending', sequence = 0
		WHERE workflow_run_id = ? AND status = 'failed' AND notification_type IN `+followedNotificationTypesSQL, runID)
	return err
}

// FollowRetriedRun hands a failed run's followers to the run a retry queued
// for it, along with whoever retried. The failure itself stays until a run of
// its task ends: the retry may be cancelled, or have joined a run that covers
// less. A retry that resumes the run itself only adds the requester.
func FollowRetriedRun(ctx context.Context, execer notificationExecer, failedRunID, retryRunID int64) error {
	if err := FollowRequestedRun(ctx, execer, retryRunID); err != nil || retryRunID == failedRunID {
		return err
	}
	return FollowChildRun(ctx, execer, failedRunID, retryRunID)
}

// FollowRunAs lets an account follow a run whose message has a type of its
// own.
func FollowRunAs(ctx context.Context, execer notificationExecer, userID, runID int64, notificationType string) error {
	return followRunFrom(ctx, execer, runID,
		`SELECT ? AS user_id, ? AS notification_type, '' AS batch_key`, userID, notificationType)
}

// FollowChildRun passes a run's followers on to a run it started, as part of
// the same batch. A parent nobody started by hand has none.
func FollowChildRun(ctx context.Context, execer notificationExecer, parentRunID, runID int64) error {
	return followRunFrom(ctx, execer, runID,
		`SELECT user_id, NULL AS notification_type, MAX(batch_key) AS batch_key FROM workflow_notification
		WHERE workflow_run_id = ? AND notification_type IN `+followedNotificationTypesSQL+` GROUP BY user_id`, parentRunID)
}

// followRunFrom adds a run's followers. It reads the run's current state, so a
// run that ended meanwhile is reported at once.
func followRunFrom(ctx context.Context, execer notificationExecer, runID int64, followersSQL string, args ...any) error {
	_, err := execer.ExecContext(ctx, `
		INSERT INTO workflow_notification (user_id, workflow_run_id, notification_type, status, work_code, batch_key, sequence)
		SELECT follower.user_id, run.id,
			COALESCE(follower.notification_type, CASE run.workflow_code
				WHEN 'remote_work_fetch' THEN 'remote_fetch'
				WHEN 'remote_source_sync' THEN 'remote_track'
				ELSE '`+NotificationWorkflowRun+`' END),
			CASE WHEN run.status IN ('queued', 'running') THEN 'pending'
				WHEN run.status IN ('succeeded', 'cancelled', 'skipped') THEN run.status ELSE 'failed' END,
			CASE WHEN run.workflow_code IN ('remote_work_fetch', 'remote_source_sync') AND json_valid(run.input_json)
				THEN UPPER(COALESCE(json_extract(run.input_json, '$.work_code'), '')) ELSE '' END,
			follower.batch_key,
			CASE WHEN run.status IN ('queued', 'running') THEN 0 ELSE `+nextNotificationSequenceSQL("follower.user_id")+` END
		FROM (`+followersSQL+`) AS follower
		INNER JOIN workflow_run AS run ON run.id = ?
		WHERE true
		ON CONFLICT(user_id, workflow_run_id, notification_type) DO NOTHING
	`, append(args, runID)...)
	return err
}

// settleRunNotificationsTx tells a run's followers how it ended. The outcome
// is new to everyone: it takes back what they had seen or dismissed of an
// earlier one, and a review that acknowledged an earlier failure.
func settleRunNotificationsTx(ctx context.Context, tx *sql.Tx, runID int64, status string) error {
	switch status {
	case "succeeded", "cancelled", "skipped":
	default:
		status = "failed"
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_notification
		SET status = ?, read_at = NULL, dismissed_at = NULL, created_at = CURRENT_TIMESTAMP,
			sequence = `+nextNotificationSequenceSQL("workflow_notification.user_id")+`,
			work_code = COALESCE((SELECT NULLIF(UPPER(json_extract(run.summary_json, '$.primary_code')), '')
				FROM workflow_run AS run WHERE run.id = workflow_run_id AND json_valid(run.summary_json)), work_code)
		WHERE workflow_run_id = ? AND notification_type IN `+followedNotificationTypesSQL, status, runID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM workflow_run_review WHERE workflow_run_id = ?", runID)
	return err
}

// NotificationSpec is news a run brings one user, apart from how it ended.
type NotificationSpec struct {
	UserID   int64
	RunID    int64
	Type     string
	Status   string
	WorkID   int64
	WorkCode string
	// Count is how many works the news is about; WorkCode names the first.
	Count int
}

// InsertNotification adds news from a run, once per user, run, and type; the
// same news written again is new again. It goes with the run when the run is
// deleted.
func InsertNotification(ctx context.Context, tx *sql.Tx, spec NotificationSpec) error {
	var workID any
	if spec.WorkID > 0 {
		workID = spec.WorkID
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO workflow_notification (user_id, workflow_run_id, notification_type, status, work_id, work_code, item_count, sequence)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, `+nextNotificationSequenceSQL("?1")+`
		WHERE true
		ON CONFLICT(user_id, workflow_run_id, notification_type) DO UPDATE SET
			status = excluded.status, work_id = excluded.work_id, work_code = excluded.work_code,
			item_count = excluded.item_count, sequence = excluded.sequence,
			read_at = NULL, dismissed_at = NULL, created_at = CURRENT_TIMESTAMP
	`, spec.UserID, spec.RunID, spec.Type, spec.Status, workID, spec.WorkCode, spec.Count)
	return err
}

// MarkNotificationsRead records that an account saw its messages up to a
// sequence.
func (s *Store) MarkNotificationsRead(ctx context.Context, userID, through int64) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE workflow_notification AS notification SET read_at = CURRENT_TIMESTAMP
		WHERE user_id = ? AND read_at IS NULL AND sequence > 0 AND sequence <= ? AND NOT `+unfinishedBatchSQL, userID, through)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// ClearNews dismisses an account's messages up to a sequence, or all of them
// when through is 0. Failures stay until they are resolved or ignored.
func (s *Store) ClearNews(ctx context.Context, userID, through int64) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE workflow_notification AS notification SET dismissed_at = CURRENT_TIMESTAMP
		WHERE user_id = ? AND dismissed_at IS NULL AND status = 'succeeded'
			AND (? = 0 OR sequence <= ?) AND NOT `+unfinishedBatchSQL, userID, through, through)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// DismissNotification takes one notification off an account's bell and
// reports whether it was there. With batch it takes the whole entry the
// notification stands for: the messages, or the failures, of its request.
// Everything else the account was told about the same run goes with it.
// Dismissing a failure also reviews its run for the account, so it stays away
// wherever that account sees the run.
func (s *Store) DismissNotification(ctx context.Context, userID, id int64, batch bool) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var succeeded bool
	var runID int64
	var batchKey, workflowCode string
	err = tx.QueryRowContext(ctx, `
		SELECT notification.workflow_run_id, notification.status = 'succeeded', notification.batch_key, run.workflow_code
		FROM workflow_notification AS notification
		INNER JOIN workflow_run AS run ON run.id = notification.workflow_run_id
		WHERE notification.id = ? AND notification.user_id = ? AND notification.dismissed_at IS NULL
	`, id, userID).Scan(&runID, &succeeded, &batchKey, &workflowCode)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !batch {
		batchKey = ""
	}
	const entrySQL = `notification.user_id = ? AND notification.dismissed_at IS NULL
		AND (notification.status = 'succeeded') = ? AND (notification.workflow_run_id = ?
		OR (? != '' AND notification.batch_key = ? AND EXISTS (
			SELECT 1 FROM workflow_run AS run WHERE run.id = notification.workflow_run_id
				AND run.status NOT IN ('queued', 'running') AND run.workflow_code IN (?, '` + bulkWorkflowCode + `'))))`
	args := []any{userID, succeeded, runID, batchKey, batchKey, workflowCode}
	if !succeeded {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workflow_run_review (workflow_run_id, user_id, status, reviewed_at)
			SELECT DISTINCT notification.workflow_run_id, notification.user_id, 'reviewed', CURRENT_TIMESTAMP
			FROM workflow_notification AS notification WHERE `+entrySQL+`
			ON CONFLICT(workflow_run_id, user_id) DO UPDATE SET status = 'reviewed', reviewed_at = CURRENT_TIMESTAMP
		`, args...); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE workflow_notification AS notification SET dismissed_at = CURRENT_TIMESTAMP WHERE `+entrySQL, args...); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
