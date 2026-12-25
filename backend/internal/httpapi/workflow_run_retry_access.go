package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

// repeatRunPermission is what a retry that starts a new run of the workflow
// requires, as starting the workflow does.
func repeatRunPermission(workflowCode string) (string, bool) {
	switch workflowCode {
	case "local_library_scan", localMediaIndexWorkflowCode, "metadata_sync":
		return "metadata:sync", true
	case recordProbeWorkflowCode:
		// Reading record media details changes what the library shows, as a
		// record scan does.
		return "library:write", true
	case sourcePresenceCheckWorkflowCode, databaseBackupWorkflowCode:
		return "sources:write", true
	default:
		return "", false
	}
}

// markRetryableRuns decides which of the runs the actor may retry, by the
// checks retryWorkflowRun makes. Runs that reach a client without it offer no
// retry.
func (s *Server) markRetryableRuns(ctx context.Context, actor currentUser, runs []workflowRunRecord) error {
	for index := range runs {
		if !runs[index].Retryable {
			continue
		}
		allowed, err := s.canRetryWorkflowRun(ctx, actor, runs[index])
		if err != nil {
			return err
		}
		runs[index].CanRetry = allowed
	}
	return nil
}

func (s *Server) canRetryWorkflowRun(ctx context.Context, actor currentUser, run workflowRunRecord) (bool, error) {
	if s.cfg.IsDemo() || !userHasPermission(actor, "workflows:run") {
		return false, nil
	}
	if managed, err := canManageWorkflowRun(ctx, s.db, actor, run.ID); err != nil || !managed {
		return false, err
	}
	if permission, repeats := repeatRunPermission(run.WorkflowCode); repeats {
		return userHasPermission(actor, permission), nil
	}
	job, err := s.resumableWorkflowJob(ctx, run.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if missingWorkflowGraphPermission(actor.Permissions, workflowJobRetryPermissions(job)) != "" {
		return false, nil
	}
	allowed, err := s.canRetryWorkflowGraphRun(ctx, actor, run.ID)
	if errors.Is(err, errWorkflowRetryNoRecoverableJob) {
		return false, nil
	}
	return allowed, err
}

// reviewWorkflowRuns dismisses several runs from the viewer's Needs attention
// at once: the named ones, or every run the viewer can dismiss. Unlike the
// review of one run, a run that cannot be dismissed is no error; the answer
// counts what still needs attention.
func (s *Server) reviewWorkflowRuns(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "workflows:run")
	if !ok {
		return
	}
	var payload struct {
		RunIDs []int64 `json:"runIds"`
	}
	if !decodeOptionalJSON(w, json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)), &payload) {
		return
	}
	result, err := s.workflowStore.ReviewRuns(r.Context(), workflow.ReviewOptions{
		ViewerUserID: user.ID, CanViewAll: canViewAllWorkflowRuns(user), RunIDs: payload.RunIDs,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
