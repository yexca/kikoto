package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

func (env subscriptionTestEnv) schedule(t *testing.T, code string) workflow.IntervalSchedule {
	t.Helper()
	schedule, err := env.server.workflowStore.IntervalSchedule(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return schedule
}

// The subscription refresh and Availability Watch each have a schedule that
// the Discover settings alone change, one without the other.
func TestDiscoverSchedulesChangeIndependently(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	if err := env.server.ensureDiscoverSchedules(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{creatorSubscriptionWorkflowCode, availabilityWatchWorkflowCode} {
		schedule := env.schedule(t, code)
		if schedule.TriggerID == 0 || !schedule.Enabled || schedule.IntervalHours != 24 || schedule.NextRunAt == nil {
			t.Fatalf("default schedule of %s = %+v", code, schedule)
		}
		deleted := env.request(t, env.adminID, http.MethodDelete, "/api/workflow-triggers/x", nil, env.server.deleteWorkflowTrigger, "id", jsonNumber(schedule.TriggerID))
		if deleted.Code != http.StatusConflict {
			t.Fatalf("generic delete of the %s schedule = %d %s", code, deleted.Code, deleted.Body.String())
		}
	}

	env.exec(t, "UPDATE workflow_trigger SET next_run_at = '2026-10-02 03:00:00' WHERE next_run_at IS NOT NULL")
	response := env.request(t, env.adminID, http.MethodPut, "/api/availability-watch/schedule", map[string]any{"intervalHours": 6}, env.server.updateAvailabilityWatchSchedule)
	var view availabilityWatchView
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil || response.Code != http.StatusOK {
		t.Fatalf("watch schedule update = %d %s", response.Code, response.Body.String())
	}
	if !view.Schedule.Enabled || view.Schedule.IntervalHours != 6 || view.Schedule.NextRunAt == nil || *view.Schedule.NextRunAt == "2026-10-02 03:00:00" {
		t.Fatalf("watch schedule after an interval change = %+v", view.Schedule)
	}
	if refresh := env.schedule(t, creatorSubscriptionWorkflowCode); refresh.IntervalHours != 24 || *refresh.NextRunAt != "2026-10-02 03:00:00" {
		t.Fatalf("subscription schedule after a watch change = %+v", refresh)
	}

	// Saving what is stored keeps the planned run.
	saved := env.request(t, env.adminID, http.MethodPut, "/api/subscriptions/schedule", map[string]any{"enabled": true, "intervalHours": 24}, env.server.updateCreatorSubscriptionSchedule)
	if refresh := env.schedule(t, creatorSubscriptionWorkflowCode); saved.Code != http.StatusOK || *refresh.NextRunAt != "2026-10-02 03:00:00" {
		t.Fatalf("subscription schedule saved unchanged = %d %+v", saved.Code, refresh)
	}

	// Clients of API level 1 switch the watch's checks in the subscription
	// schedule.
	older := env.request(t, env.adminID, http.MethodPut, "/api/subscriptions/schedule", map[string]any{"availabilityWatch": false}, env.server.updateCreatorSubscriptionSchedule)
	var answer struct {
		Enabled           bool `json:"enabled"`
		AvailabilityWatch bool `json:"availabilityWatch"`
	}
	if err := json.Unmarshal(older.Body.Bytes(), &answer); err != nil || older.Code != http.StatusOK || !answer.Enabled || answer.AvailabilityWatch {
		t.Fatalf("availabilityWatch switched off = %d %s", older.Code, older.Body.String())
	}
	if watch := env.schedule(t, availabilityWatchWorkflowCode); watch.Enabled || watch.IntervalHours != 6 || watch.NextRunAt != nil {
		t.Fatalf("watch schedule switched off = %+v", watch)
	}

	invalid := env.request(t, env.adminID, http.MethodPut, "/api/availability-watch/schedule", map[string]any{"intervalHours": 0}, env.server.updateAvailabilityWatchSchedule)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("interval of 0 hours = %d", invalid.Code)
	}
	listener := insertWorkflowGraphAPIUser(t, env.db, "listener")
	env.exec(t, "UPDATE user_account SET role = 'user' WHERE username = 'listener'")
	for target, handler := range map[string]http.HandlerFunc{
		"/api/subscriptions/schedule":      env.server.updateCreatorSubscriptionSchedule,
		"/api/availability-watch/schedule": env.server.updateAvailabilityWatchSchedule,
	} {
		if forbidden := env.request(t, listener, http.MethodPut, target, map[string]any{"intervalHours": 2}, handler); forbidden.Code != http.StatusForbidden {
			t.Fatalf("listener change of %s = %d", target, forbidden.Code)
		}
	}
}

// A due check waits for an active subscription refresh, which may still add
// works to the pool, and then runs for the account that configured the watch.
func TestScheduledAvailabilityWatchCheckWaitsForTheSubscriptionRefresh(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	ctx := context.Background()
	if err := env.server.ensureDiscoverSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	triggerID := env.schedule(t, availabilityWatchWorkflowCode).TriggerID
	const due = "2000-01-01 00:00:00"
	makeDue := func() {
		t.Helper()
		if _, err := env.db.Exec("UPDATE workflow_trigger SET next_run_at = ? WHERE id = ?", due, triggerID); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.server.persistAvailabilityWatchTargets(ctx, env.adminID, []string{"RJ00000001"}, false); err != nil {
		t.Fatal(err)
	}

	env.exec(t, `INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type) VALUES (900, 'creator_subscription_refresh', 'Refresh subscriptions', 'running', 'schedule')`)
	makeDue()
	if err := env.server.dispatchDueScheduledWorkflowTrigger(ctx); err != nil {
		t.Fatal(err)
	}
	retryBy := formatWorkflowTimestamp(time.Now().UTC().Add(workflowTriggerDispatchRetryDelay + time.Minute))
	if state := loadScheduledDispatchTrigger(t, env.db, triggerID); state.runs != 0 || state.nextRunAt == due || state.nextRunAt > retryBy || state.lastError != "" {
		t.Fatalf("watch trigger during a subscription refresh = %+v, want a retry after the delay", state)
	}

	env.exec(t, "UPDATE workflow_run SET status = 'succeeded' WHERE id = 900")
	makeDue()
	if err := env.server.dispatchDueScheduledWorkflowTrigger(ctx); err != nil {
		t.Fatal(err)
	}
	waitForTrackedDispatches(t, env.server)
	if state := loadScheduledDispatchTrigger(t, env.db, triggerID); state.runs != 1 || state.nextRunAt <= retryBy {
		t.Fatalf("watch trigger after the subscription refresh = %+v, want one run and the next an interval later", state)
	}
	var runType string
	var requester, targets int64
	if err := env.db.QueryRow(`
		SELECT trigger_type, CAST(json_extract(input_json, '$.requested_by_user_id') AS INTEGER), CAST(json_extract(input_json, '$.target_count') AS INTEGER)
		FROM workflow_run WHERE trigger_id = ?
	`, triggerID).Scan(&runType, &requester, &targets); err != nil {
		t.Fatal(err)
	}
	if runType != "schedule" || requester != env.adminID || targets != 1 {
		t.Fatalf("scheduled check = type %q requester %d targets %d", runType, requester, targets)
	}
}

func TestScheduledAvailabilityWatchCheckNeedsTargetsAndAnAllowedAccount(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	ctx := context.Background()
	check := func() (int, error) {
		t.Helper()
		_, _, err := env.server.executeAvailabilityWatchSystemTrigger(ctx, workflowTriggerRecord{}, "schedule", "scheduled_interval")
		var runs int
		if scanErr := env.db.QueryRow("SELECT COUNT(*) FROM workflow_run WHERE workflow_code = 'availability_watch'").Scan(&runs); scanErr != nil {
			t.Fatal(scanErr)
		}
		return runs, err
	}
	if runs, err := check(); err != nil || runs != 0 {
		t.Fatalf("check of an unused watch = %d runs, %v", runs, err)
	}
	if err := env.server.persistAvailabilityWatchTargets(ctx, env.adminID, []string{"RJ00000001"}, false); err != nil {
		t.Fatal(err)
	}
	if err := env.server.persistAvailabilityWatchTargets(ctx, env.adminID, []string{}, true); err != nil {
		t.Fatal(err)
	}
	if runs, err := check(); err != nil || runs != 0 {
		t.Fatalf("check of an emptied pool = %d runs, %v", runs, err)
	}
	if err := env.server.persistAvailabilityWatchTargets(ctx, env.adminID, []string{"RJ00000002"}, false); err != nil {
		t.Fatal(err)
	}
	env.exec(t, "UPDATE user_account SET role = 'user' WHERE username = 'subscriber-one'")
	if runs, err := check(); err == nil || runs != 0 {
		t.Fatalf("check for an account without the permissions = %d runs, %v", runs, err)
	}

	// Another administrator who saves the schedule takes the checks over.
	successor := insertWorkflowGraphAPIUser(t, env.db, "subscriber-two")
	if err := env.server.ensureDiscoverSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	if saved := env.request(t, successor, http.MethodPut, "/api/availability-watch/schedule", map[string]any{"enabled": true}, env.server.updateAvailabilityWatchSchedule); saved.Code != http.StatusOK {
		t.Fatalf("schedule saved by another administrator = %d %s", saved.Code, saved.Body.String())
	}
	if runs, err := check(); err != nil || runs != 1 {
		t.Fatalf("check for the new account = %d runs, %v", runs, err)
	}
}
