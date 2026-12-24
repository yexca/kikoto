package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

// The Discover settings hold one interval schedule for the subscription
// refresh and one for Availability Watch, independent of each other. Each is
// the only trigger of its workflow, so Workflows lists it and does not edit
// or delete it. Rankings plan their own pulls.

func hasDiscoverSchedule(code string) bool {
	return code == creatorSubscriptionWorkflowCode || code == availabilityWatchWorkflowCode
}

func (s *Server) ensureDiscoverSchedules(ctx context.Context) error {
	return errors.Join(
		s.workflowStore.EnsureIntervalSchedule(ctx, creatorSubscriptionWorkflowCode, "Subscription refresh"),
		s.workflowStore.EnsureIntervalSchedule(ctx, availabilityWatchWorkflowCode, availabilityWatchDisplayName),
	)
}

// decodeIntervalScheduleChange reads a schedule change from the request body
// into payload, which holds change, and answers an invalid one.
func decodeIntervalScheduleChange(w http.ResponseWriter, r *http.Request, payload any, change *workflow.IntervalScheduleChange) bool {
	if err := json.NewDecoder(r.Body).Decode(payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return false
	}
	if err := change.Validate(); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return false
	}
	return true
}

func writeIntervalScheduleError(w http.ResponseWriter, err error) {
	if errors.Is(err, workflow.ErrNoIntervalSchedule) {
		writeAPIError(w, http.StatusConflict, "conflict", "the schedule is unavailable", false)
		return
	}
	writeError(w, err)
}

// updateAvailabilityWatchSchedule changes when the watch checks on its own.
// The account that changes it is the one those checks run for.
func (s *Server) updateAvailabilityWatchSchedule(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermissions(w, r, availabilityWatchPermissions...)
	if !ok {
		return
	}
	var change workflow.IntervalScheduleChange
	if !decodeIntervalScheduleChange(w, r, &change, &change) {
		return
	}
	if _, err := s.workflowStore.UpdateIntervalSchedule(r.Context(), availabilityWatchWorkflowCode, change); err != nil {
		writeIntervalScheduleError(w, err)
		return
	}
	if err := s.watchPool.SetUser(r.Context(), actor.ID); err != nil {
		writeError(w, err)
		return
	}
	s.writeAvailabilityWatchView(w, r)
}

// postponeAvailabilityWatchTrigger holds a due check back while a subscription
// refresh or another check is active, and reports whether it did. A check
// takes the pool as it stands when it is queued, so one that waits covers the
// works the refresh adds.
func (s *Server) postponeAvailabilityWatchTrigger(ctx context.Context, triggerID int64, now time.Time) (bool, error) {
	return s.workflowStore.PostponeWhileActive(ctx, triggerID, now.Add(workflowTriggerDispatchRetryDelay),
		creatorSubscriptionWorkflowCode, availabilityWatchWorkflowCode)
}

// executeAvailabilityWatchSystemTrigger queues a check of the pool for the
// account that configured the watch. An empty pool needs none.
func (s *Server) executeAvailabilityWatchSystemTrigger(ctx context.Context, trigger workflowTriggerRecord, triggerType, triggerReason string) (string, []string, error) {
	watch, found, err := s.watchPool.Config(ctx)
	if err != nil {
		return "", nil, err
	}
	if !found || watch.Targets == 0 {
		return "succeeded", nil, nil
	}
	owner, err := s.loadSystemWorkflowTriggerOwner(ctx, watch.UserID, availabilityWatchPermissions)
	if err != nil {
		return "", nil, err
	}
	_, err = s.enqueueAvailabilityWatch(ctx, owner.ID, workflowRunTrigger{Type: triggerType, Reason: triggerReason, ID: trigger.ID})
	if errors.Is(err, errAvailabilityWatchRunActive) {
		return "succeeded", nil, nil
	}
	return "succeeded", nil, err
}
