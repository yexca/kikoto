package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
)

// Both the sections and the flat lists of older clients count notifications
// and runs only for an account that may see them, and a failure only once.
func TestNotificationSummaryCountsNotificationsAndAttentionPerPermission(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	userResult, err := db.Exec(`INSERT INTO user_account (username, display_name, role) VALUES ('summary-user', 'Summary User', 'user')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	fetchRun, err := db.Exec(`INSERT INTO workflow_run (workflow_code, display_name, status, trigger_type, input_json) VALUES ('remote_work_fetch', 'Fetch remote work', 'succeeded', 'manual', '{"work_code":"RJ00000001"}')`)
	if err != nil {
		t.Fatal(err)
	}
	fetchRunID, _ := fetchRun.LastInsertId()
	failedFetch, err := db.Exec(`INSERT INTO workflow_run (workflow_code, display_name, status, trigger_type, input_json, summary_json)
		VALUES ('remote_work_fetch', 'Failed fetch', 'failed', 'manual', '{"work_code":"RJ00000002"}', '{"error":"private diagnostic"}')`)
	if err != nil {
		t.Fatal(err)
	}
	failedRunID, _ := failedFetch.LastInsertId()
	for _, statement := range []string{
		`INSERT INTO workflow_run (workflow_code, display_name, status, trigger_type) VALUES ('local_library_scan', 'Running scan', 'running', 'manual')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	server := NewServer(db, config.Config{})
	followTestRun(t, db, userID, fetchRunID)
	followTestRun(t, db, userID, failedRunID)

	summaryFor := func(permissions ...string) (int, notificationSummary) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/notifications/summary", nil)
		request = request.WithContext(context.WithValue(request.Context(), currentUserKey, currentUser{ID: userID, Permissions: permissions}))
		response := httptest.NewRecorder()
		server.notificationSummary(response, request)
		var summary notificationSummary
		if response.Code == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &summary); err != nil {
				t.Fatal(err)
			}
		}
		return response.Code, summary
	}

	code, full := summaryFor("library:read", "workflows:run")
	if code != http.StatusOK || full.UnreadCount != 2 || full.Notifications == nil || full.Notifications.Total != 1 ||
		full.Attention == nil || full.Attention.Total != 1 || len(full.Attention.Runs) != 1 ||
		full.Attention.Running != 1 || full.Attention.RunningRun == nil || full.Attention.RunningRun.DisplayName != "Running scan" ||
		full.Bell.NeedsAction.Total != 1 || full.Bell.Running.Total != 1 || full.Bell.News.Unread != 1 {
		t.Fatalf("summary = %d %+v", code, full)
	}
	code, library := summaryFor("library:read")
	if code != http.StatusOK || library.UnreadCount != 2 || library.Attention != nil || library.Notifications == nil ||
		library.Bell.NeedsAction.Total != 1 || library.Bell.Running.Total != 0 || library.Bell.News.Total != 1 {
		t.Fatalf("library-only summary = %d %+v", code, library)
	}
	if run := library.Bell.NeedsAction.Items[0]; run.Run.CanRetry || run.Run.SummaryJSON != "{}" {
		t.Fatalf("a run shown without workflow access = %+v", run)
	}
	code, operator := summaryFor("workflows:run")
	if code != http.StatusOK || operator.UnreadCount != 1 || operator.Notifications != nil || operator.Attention == nil || operator.Bell.News.Total != 0 {
		t.Fatalf("workflow-only summary = %d %+v", code, operator)
	}
	if code, _ := summaryFor(); code != http.StatusForbidden {
		t.Fatalf("summary without either permission = %d", code)
	}
}
