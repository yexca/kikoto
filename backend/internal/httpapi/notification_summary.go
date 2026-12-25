package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

// notificationAttention is the workflow half of the bell for clients before
// API level 2: the runs that need a person's attention and one queued or
// running run.
type notificationAttention struct {
	// Total counts every run needing attention; Runs lists the newest few.
	Total int64                `json:"total"`
	Runs  []workflow.RunRecord `json:"runs"`
	// Running counts the queued and running runs; RunningRun is one of them.
	Running    int64               `json:"running"`
	RunningRun *workflow.RunRecord `json:"runningRun"`
}

// notificationSummary is everything the header bell shows, decided here. Bell
// holds the panel's sections; the other fields are what clients before API
// level 2 show instead.
type notificationSummary struct {
	Bell workflow.Bell `json:"bell"`
	// UnreadCount is undismissed notifications plus runs needing attention.
	UnreadCount int64 `json:"unreadCount"`
	// Notifications is null for an account without library access.
	Notifications *workflowNotificationsPage `json:"notifications"`
	// Attention is null for an account that cannot list workflow runs.
	Attention *notificationAttention `json:"attention"`
}

// notificationSummary answers one read of the header bell. The notification
// page takes the same page and pageSize as the notification list.
func (s *Server) notificationSummary(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireNotificationSummaryAccess(w, r)
	if !ok {
		return
	}
	summary, err := s.loadNotificationSummary(r, actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// requireNotificationSummaryAccess admits an account that may see either half
// of the bell.
func (s *Server) requireNotificationSummaryAccess(w http.ResponseWriter, r *http.Request) (currentUser, bool) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "authentication_required", "login required", false)
		return currentUser{}, false
	}
	canNotify, canListRuns := s.notificationSummaryAccess(actor)
	if !canNotify && !canListRuns {
		writeAPIError(w, http.StatusForbidden, "permission_denied", "permission denied", false)
		return currentUser{}, false
	}
	return actor, true
}

// notificationSummaryAccess reports which halves of the bell an account sees.
// A demo reads every list, as the lists themselves do.
func (s *Server) notificationSummaryAccess(actor currentUser) (canNotify, canListRuns bool) {
	allowed := func(permission string) bool { return s.cfg.IsDemo() || userHasPermission(actor, permission) }
	return allowed("library:read"), allowed("workflows:run")
}

func (s *Server) loadNotificationSummary(r *http.Request, actor currentUser) (notificationSummary, error) {
	ctx := r.Context()
	canNotify, canListRuns := s.notificationSummaryAccess(actor)
	bell, err := s.workflowStore.LoadBell(ctx, workflow.BellViewer{
		UserID: actor.ID, CanNotify: canNotify, CanListRuns: canListRuns,
		CanViewAll:   canViewAllWorkflowRuns(actor),
		DemoShowcase: s.cfg.IsDemo(),
	})
	if err != nil {
		return notificationSummary{}, err
	}
	if err := s.markRetryableBellRuns(ctx, actor, &bell); err != nil {
		return notificationSummary{}, err
	}
	redactor := s.remoteAddressRedactorFor(ctx)
	for _, section := range []workflow.BellRuns{bell.NeedsAction, bell.Running} {
		for index := range section.Items {
			redactor.run(&section.Items[index].Run)
		}
	}
	summary := notificationSummary{Bell: bell}
	if canNotify {
		page, pageSize := notificationPageParams(r)
		notifications, err := s.loadNotificationsPage(ctx, actor.ID, canListRuns, page, pageSize)
		if err != nil {
			return notificationSummary{}, err
		}
		summary.Notifications = &notifications
		summary.UnreadCount += notifications.Total
	}
	if canListRuns {
		attention := notificationAttention{
			Total: bell.Attention.Total, Runs: bell.Attention.Runs,
			Running: bell.Attention.Running, RunningRun: bell.Attention.RunningRun,
		}
		redactor.runs(attention.Runs)
		if attention.RunningRun != nil {
			redactor.run(attention.RunningRun)
		}
		summary.Attention = &attention
		summary.UnreadCount += attention.Total
	}
	return summary, nil
}

// markRetryableBellRuns decides which failures the bell offers to retry, as
// the run lists do.
func (s *Server) markRetryableBellRuns(ctx context.Context, actor currentUser, bell *workflow.Bell) error {
	entries := bell.NeedsAction.Items
	runs := make([]workflowRunRecord, len(entries))
	for index := range entries {
		runs[index] = entries[index].Run
	}
	if err := s.markRetryableRuns(ctx, actor, runs); err != nil {
		return err
	}
	for index := range entries {
		entries[index].Run.CanRetry = runs[index].CanRetry
	}
	return s.markRetryableRuns(ctx, actor, bell.Attention.Runs)
}

// notificationRunMark is what a bell version reads of a run: whether it is
// the same run in the same state, not how far a running job has come, which
// the open panel follows on its own.
type notificationRunMark struct {
	ID                    int64  `json:"id"`
	Status                string `json:"status"`
	FinishedAt            string `json:"finishedAt"`
	ReviewedAt            string `json:"reviewedAt"`
	PendingCandidates     int64  `json:"pendingCandidates"`
	PendingMetadata       int64  `json:"pendingMetadata"`
	PendingFailedMetadata int64  `json:"pendingFailedMetadata"`
	FailureCount          int64  `json:"failureCount"`
	CanRetry              bool   `json:"canRetry"`
}

func markNotificationRun(run workflow.RunRecord) notificationRunMark {
	return notificationRunMark{
		ID: run.ID, Status: run.Status, FinishedAt: run.FinishedAt, ReviewedAt: run.ReviewedAt,
		PendingCandidates: run.PendingCandidates, PendingMetadata: run.PendingMetadata,
		PendingFailedMetadata: run.PendingFailedMetadata, FailureCount: run.FailureCount, CanRetry: run.CanRetry,
	}
}

// bellSectionMark is what a bell version reads of a section of runs.
type bellSectionMark struct {
	Total   int64                 `json:"total"`
	Runs    []notificationRunMark `json:"runs"`
	Batches []bellBatchMark       `json:"batches"`
}

type bellBatchMark struct {
	RunIDs   []int64 `json:"runIds"`
	Finished int64   `json:"finished"`
}

func markBellSection(section workflow.BellRuns) bellSectionMark {
	mark := bellSectionMark{Total: section.Total}
	for _, item := range section.Items {
		mark.Runs = append(mark.Runs, markNotificationRun(item.Run))
		mark.Batches = append(mark.Batches, bellBatchMark{RunIDs: item.RunIDs, Finished: item.BatchFinished})
	}
	return mark
}

// notificationSummaryVersion changes whenever the bell would show something
// else: its sections, a message read elsewhere, or, for older clients, its
// flat lists. A running job's progress leaves it unchanged.
func notificationSummaryVersion(summary notificationSummary) (string, error) {
	type attentionMark struct {
		Total      int64                 `json:"total"`
		Running    int64                 `json:"running"`
		Runs       []notificationRunMark `json:"runs"`
		RunningRun *notificationRunMark  `json:"runningRun"`
	}
	mark := struct {
		UnreadCount   int64                      `json:"unreadCount"`
		Notifications *workflowNotificationsPage `json:"notifications"`
		Attention     *attentionMark             `json:"attention"`
		NeedsAction   bellSectionMark            `json:"needsAction"`
		Running       bellSectionMark            `json:"running"`
		News          workflow.BellNews          `json:"news"`
	}{
		UnreadCount: summary.UnreadCount, Notifications: summary.Notifications,
		NeedsAction: markBellSection(summary.Bell.NeedsAction), Running: markBellSection(summary.Bell.Running), News: summary.Bell.News,
	}
	if attention := summary.Attention; attention != nil {
		mark.Attention = &attentionMark{Total: attention.Total, Running: attention.Running, Runs: []notificationRunMark{}}
		for _, run := range attention.Runs {
			mark.Attention.Runs = append(mark.Attention.Runs, markNotificationRun(run))
		}
		if attention.RunningRun != nil {
			running := markNotificationRun(*attention.RunningRun)
			mark.Attention.RunningRun = &running
		}
	}
	data, err := json.Marshal(mark)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16]), nil
}
