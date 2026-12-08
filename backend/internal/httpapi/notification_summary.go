package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

// notificationAttentionPreviewSize is how many runs needing attention the
// bell's panel lists; the rest are counted and linked to Workflows.
const notificationAttentionPreviewSize = 5

// notificationAttention is the workflow half of the bell: the runs that need a
// person's attention and the newest queued or running run.
type notificationAttention struct {
	// Total counts every run needing attention; Runs lists the newest few.
	Total int64                `json:"total"`
	Runs  []workflow.RunRecord `json:"runs"`
	// Running counts the queued and running runs; RunningRun is the newest.
	Running    int64               `json:"running"`
	RunningRun *workflow.RunRecord `json:"runningRun"`
}

// notificationSummary is everything the header bell shows, decided here: the
// badge count, one page of notifications, and the workflow attention state.
type notificationSummary struct {
	// UnreadCount is the badge: undismissed notifications plus runs needing
	// attention.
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
	canNotify, canListRuns := s.notificationSummaryAccess(actor)
	var summary notificationSummary
	if canNotify {
		page, pageSize := notificationPageParams(r)
		notifications, err := s.loadNotificationsPage(r.Context(), actor.ID, page, pageSize)
		if err != nil {
			return notificationSummary{}, err
		}
		summary.Notifications = &notifications
		summary.UnreadCount += notifications.Total
	}
	if canListRuns {
		attention, err := s.loadNotificationAttention(r, actor)
		if err != nil {
			return notificationSummary{}, err
		}
		summary.Attention = &attention
		summary.UnreadCount += attention.Total
	}
	return summary, nil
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
}

func markNotificationRun(run workflow.RunRecord) notificationRunMark {
	return notificationRunMark{
		ID: run.ID, Status: run.Status, FinishedAt: run.FinishedAt, ReviewedAt: run.ReviewedAt,
		PendingCandidates: run.PendingCandidates, PendingMetadata: run.PendingMetadata,
		PendingFailedMetadata: run.PendingFailedMetadata,
	}
}

// notificationSummaryVersion changes whenever the bell would show something
// else: its badge, its notifications page, or which runs need attention or
// run. A running job's progress leaves it unchanged.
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
	}{UnreadCount: summary.UnreadCount, Notifications: summary.Notifications}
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

func (s *Server) loadNotificationAttention(r *http.Request, actor currentUser) (notificationAttention, error) {
	options := workflow.ListRunsOptions{
		Page: 1, PageSize: notificationAttentionPreviewSize, View: "attention",
		ViewerUserID: actor.ID, CanViewAll: canViewAllWorkflowRuns(actor), DemoShowcase: s.cfg.IsDemo(),
	}
	ctx := r.Context()
	page, err := s.workflowStore.ListRuns(ctx, options)
	if err != nil {
		return notificationAttention{}, err
	}
	redactor := s.remoteAddressRedactorFor(ctx)
	redactor.runs(page.Runs)
	attention := notificationAttention{Total: page.Total, Runs: page.Runs, Running: page.ViewTotals.Running}
	if attention.Running > 0 {
		options.View, options.PageSize = "running", 1
		running, err := s.workflowStore.ListRuns(ctx, options)
		if err != nil {
			return notificationAttention{}, err
		}
		redactor.runs(running.Runs)
		if len(running.Runs) > 0 {
			attention.RunningRun = &running.Runs[0]
		}
	}
	return attention, nil
}
