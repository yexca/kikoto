package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/storage"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// The bell's version follows what the bell shows, not how far a running job
// has come, so a long job does not wake every open page.
func TestNotificationSummaryVersionIgnoresRunningProgress(t *testing.T) {
	t.Parallel()
	summary := func(progress, notifications int64) notificationSummary {
		return notificationSummary{
			UnreadCount:   notifications,
			Notifications: &workflowNotificationsPage{Notifications: []workflowNotificationRecord{}, Page: 1, PageSize: 50, Total: notifications, TotalPages: 1},
			Bell: workflow.Bell{Running: workflow.BellRuns{Total: 1, Items: []workflow.BellRun{{Run: workflow.RunRecord{
				ID: 3, Status: "running", ProgressBytesCurrent: progress, ProgressBytesTotal: 100, CompletedJobs: progress / 10,
			}}}}},
		}
	}
	version := func(value notificationSummary) string {
		t.Helper()
		result, err := notificationSummaryVersion(value)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if version(summary(10, 0)) != version(summary(90, 0)) {
		t.Fatal("a running job's progress changed the bell's version")
	}
	if version(summary(10, 0)) == version(summary(10, 1)) {
		t.Fatal("a new notification left the bell's version unchanged")
	}
}

func TestServerEventsStreamSendsTheBellVersionWhenItChanges(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	userResult, err := db.Exec(`INSERT INTO user_account (username, display_name, role) VALUES ('events-user', 'Events User', 'user')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	runResult, err := db.Exec(`INSERT INTO workflow_run (workflow_code, display_name, status, trigger_type, input_json) VALUES ('remote_work_fetch', 'Fetch remote work', 'succeeded', 'manual', '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	runID, _ := runResult.LastInsertId()
	server := NewServer(db, config.Config{})
	server.commits = storage.NewCommitWatcher(db, 20*time.Millisecond)
	server.serverEvents = serverEventTiming{Spacing: 20 * time.Millisecond, Fallback: time.Hour, Heartbeat: time.Hour, Lifetime: time.Minute}
	actor := currentUser{ID: userID, Permissions: []string{"library:read"}}

	refused := httptest.NewRecorder()
	server.streamServerEvents(refused, httptest.NewRequest(http.MethodGet, "/api/events", nil).WithContext(
		context.WithValue(context.Background(), currentUserKey, currentUser{ID: userID})))
	if refused.Code != http.StatusForbidden {
		t.Fatalf("a stream without either permission = %d", refused.Code)
	}

	stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.streamServerEvents(w, r.WithContext(context.WithValue(r.Context(), currentUserKey, actor)))
	}))
	defer stream.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, stream.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := stream.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream = %d %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	versions := make(chan string, 8)
	go func() {
		defer close(versions)
		scanner := bufio.NewScanner(response.Body)
		event := ""
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: ") && event == "notifications":
				var payload struct {
					Version string `json:"version"`
				}
				if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload) == nil {
					versions <- payload.Version
				}
			}
		}
	}()
	next := func(wait time.Duration) (string, bool) {
		select {
		case version, ok := <-versions:
			return version, ok
		case <-time.After(wait):
			return "", false
		}
	}

	first, ok := next(5 * time.Second)
	if !ok || first == "" {
		t.Fatal("the stream did not open with the bell's version")
	}
	// A commit that leaves the bell as it was sends nothing.
	if _, err := db.Exec(`INSERT INTO workflow_event (workflow_run_id, level, event_type, message, detail_json) VALUES (?, 'info', 'synthetic.note', 'note', '{}')`, runID); err != nil {
		t.Fatal(err)
	}
	if version, ok := next(300 * time.Millisecond); ok {
		t.Fatalf("an unrelated commit sent version %q", version)
	}
	followTestRun(t, db, userID, runID)
	second, ok := next(5 * time.Second)
	if !ok || second == first {
		t.Fatalf("a new notification sent %q after %q", second, first)
	}
	// Another device of the account learns that it was read.
	bell, err := server.workflowStore.LoadBell(context.Background(), workflow.BellViewer{UserID: userID, CanNotify: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.workflowStore.MarkNotificationsRead(context.Background(), userID, bell.News.Sequence); err != nil {
		t.Fatal(err)
	}
	if third, ok := next(5 * time.Second); !ok || third == second {
		t.Fatalf("a read notification sent %q after %q", third, second)
	}
}
