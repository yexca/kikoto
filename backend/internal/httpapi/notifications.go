package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

type workflowNotificationRecord struct {
	ID            int64  `json:"id"`
	WorkflowRunID int64  `json:"workflowRunId"`
	Type          string `json:"type"`
	Status        string `json:"status"`
	WorkID        *int64 `json:"workId"`
	FileSourceID  *int64 `json:"fileSourceId"`
	WorkCode      string `json:"workCode"`
	Message       string `json:"message"`
	CreatedAt     string `json:"createdAt"`
}

// workflowNotificationsPage is the flat list clients before API level 2 show.
type workflowNotificationsPage struct {
	Notifications  []workflowNotificationRecord `json:"notifications"`
	Page           int                          `json:"page"`
	PageSize       int                          `json:"pageSize"`
	Total          int64                        `json:"total"`
	TotalPages     int                          `json:"totalPages"`
	ClearableTotal int64                        `json:"clearableTotal"`
}

const (
	defaultNotificationPageSize = 50
	maxNotificationPageSize     = 100
	maxNotificationPage         = 100000
)

type remoteTrackRunStatus struct {
	RunID       int64  `json:"runId"`
	Status      string `json:"status"`
	SummaryJSON string `json:"summaryJson"`
}

func (s *Server) getRemoteTrackRunStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	runID, err := parseInt64PathValue(r, "id")
	if err != nil || runID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid track run id", false)
		return
	}
	var result remoteTrackRunStatus
	err = s.db.QueryRowContext(r.Context(), `
		SELECT run.id, run.status, run.summary_json
		FROM workflow_run AS run
		INNER JOIN workflow_notification AS notification
			ON notification.workflow_run_id = run.id
			AND notification.user_id = ?
			AND notification.notification_type = 'remote_track'
		WHERE run.id = ? AND run.workflow_code = 'remote_source_sync'
	`, actor.ID, runID).Scan(&result.RunID, &result.Status, &result.SummaryJSON)
	if errors.Is(err, sql.ErrNoRows) {
		writeAPIError(w, http.StatusNotFound, "not_found", "track run not found", false)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	result.SummaryJSON = s.remoteAddressRedactorFor(r.Context()).json(result.SummaryJSON)
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	page, pageSize := notificationPageParams(r)
	_, canListRuns := s.notificationSummaryAccess(actor)
	result, err := s.loadNotificationsPage(r.Context(), actor.ID, canListRuns, page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// loadNotificationsPage reads one page of the flat notification list. The
// clients that show it count a failure among the runs needing attention when
// the account sees those, so it is not listed here as well, and they have no
// text for the plain message of a run.
func (s *Server) loadNotificationsPage(ctx context.Context, userID int64, canListRuns bool, page, pageSize int) (workflowNotificationsPage, error) {
	const listedSQL = `
		FROM workflow_notification AS notification
		INNER JOIN workflow_run AS run ON run.id = notification.workflow_run_id
		WHERE notification.user_id = ? AND notification.dismissed_at IS NULL
			AND notification.notification_type != '` + workflow.NotificationWorkflowRun + `'
			AND (notification.status = 'succeeded' OR (? AND notification.status = 'failed' AND run.status NOT IN ('queued', 'running')))`
	result := workflowNotificationsPage{Notifications: []workflowNotificationRecord{}, Page: page, PageSize: pageSize}
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(notification.status = 'succeeded'), 0)`+listedSQL, userID, !canListRuns,
	).Scan(&result.Total, &result.ClearableTotal); err != nil {
		return workflowNotificationsPage{}, err
	}
	result.TotalPages = max(1, (int(result.Total)+pageSize-1)/pageSize)
	result.Page = min(page, result.TotalPages)
	// Read before the rows are open, which hold a connection.
	redactor := s.remoteAddressRedactorFor(ctx)
	rows, err := s.db.QueryContext(ctx, `
		SELECT notification.id, notification.workflow_run_id, notification.notification_type,
			notification.status, notification.work_id,
			NULLIF(CAST(json_extract(run.input_json, '$.source_id') AS INTEGER), 0),
			notification.work_code, notification.message, notification.created_at`+listedSQL+`
		ORDER BY notification.sequence DESC, notification.id DESC
		LIMIT ? OFFSET ?
	`, userID, !canListRuns, pageSize, (result.Page-1)*pageSize)
	if err != nil {
		return workflowNotificationsPage{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item workflowNotificationRecord
		var workID, fileSourceID sql.NullInt64
		if err := rows.Scan(&item.ID, &item.WorkflowRunID, &item.Type, &item.Status, &workID, &fileSourceID, &item.WorkCode, &item.Message, &item.CreatedAt); err != nil {
			return workflowNotificationsPage{}, err
		}
		if workID.Valid {
			item.WorkID = &workID.Int64
		}
		if fileSourceID.Valid {
			item.FileSourceID = &fileSourceID.Int64
		}
		if redactor != nil {
			item.Message = redactor.text(item.Message)
		}
		result.Notifications = append(result.Notifications, item)
	}
	return result, rows.Err()
}

func notificationPageParams(r *http.Request) (int, int) {
	page := 1
	pageSize := defaultNotificationPageSize
	if parsed, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page"))); err == nil && parsed > 0 {
		page = min(parsed, maxNotificationPage)
	}
	pageSizeValue := strings.TrimSpace(r.URL.Query().Get("pageSize"))
	if pageSizeValue == "" {
		// limit is accepted as an alias of pageSize.
		pageSizeValue = strings.TrimSpace(r.URL.Query().Get("limit"))
	}
	if parsed, err := strconv.Atoi(pageSizeValue); err == nil && parsed > 0 {
		pageSize = min(parsed, maxNotificationPageSize)
	}
	return page, pageSize
}

// dismissNotification takes one notification off the caller's bell, or with
// ?batch=true every one its entry folds.
func (s *Server) dismissNotification(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid notification id", false)
		return
	}
	dismissed, err := s.workflowStore.DismissNotification(r.Context(), actor.ID, id, r.URL.Query().Get("batch") == "true")
	if err != nil {
		writeError(w, err)
		return
	}
	if !dismissed {
		writeAPIError(w, http.StatusNotFound, "not_found", "notification not found", false)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// decodeNotificationsThrough reads the newest message the caller had been
// shown, which bounds an action on all of them.
func decodeNotificationsThrough(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var body struct {
		Through int64 `json:"through"`
	}
	if !decodeOptionalJSONBody(w, r, &body) {
		return 0, false
	}
	if body.Through < 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid notification sequence", false)
		return 0, false
	}
	return body.Through, true
}

// markNotificationsRead records that the caller saw its messages.
func (s *Server) markNotificationsRead(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	through, ok := decodeNotificationsThrough(w, r)
	if !ok {
		return
	}
	read, err := s.workflowStore.MarkNotificationsRead(r.Context(), actor.ID, through)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "read": read})
}

// clearSucceededNotifications dismisses the caller's messages. Failures stay.
func (s *Server) clearSucceededNotifications(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	through, ok := decodeNotificationsThrough(w, r)
	if !ok {
		return
	}
	dismissed, err := s.workflowStore.ClearNews(r.Context(), actor.ID, through)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dismissed": dismissed})
}

// commitJoinedRun commits a request that joined a run already queued or
// running, so its account hears of the run like one it queued itself.
func commitJoinedRun(ctx context.Context, tx *sql.Tx, runID int64) error {
	if err := workflow.FollowRequestedRun(ctx, tx, runID); err != nil {
		return err
	}
	return tx.Commit()
}

type contextExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
