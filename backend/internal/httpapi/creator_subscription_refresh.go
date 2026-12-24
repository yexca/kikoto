package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

// The subscription refresh is one system run for every subscription: it
// refreshes each subscribed catalog once, synchronizes the metadata of codes
// that appeared since the baseline, adds them to the subscribers' feeds, and
// then checks Availability Watch.

const (
	creatorSubscriptionDisplayName = "Refresh subscriptions"
	creatorSubscriptionWorkerType  = "creator_subscription_refresh"
	// creatorSubscriptionMaxNewWorks bounds the metadata requests of one run;
	// codes beyond it stay unseen for the next run.
	creatorSubscriptionMaxNewWorks = 60
	// creatorSubscriptionRecentPull skips a catalog pull when a detail refresh
	// or another run pulled the catalog this recently.
	creatorSubscriptionRecentPull = 6 * time.Hour
	// creatorSubscriptionReleaseGrace bounds the age of a release at refresh
	// time. Older works discovered later count as seen without a feed entry.
	creatorSubscriptionReleaseGrace = 30 * 24 * time.Hour
)

var errCreatorSubscriptionRunActive = errors.New("a subscription refresh is already active")

type creatorSubscriptionJobPayload struct {
	RequestedByUserID int64 `json:"requestedByUserId,omitempty"`
	AvailabilityWatch bool  `json:"availabilityWatch"`
}

type creatorSubscriptionRunResult struct {
	RunID      int64    `json:"runId"`
	JobID      int64    `json:"jobId"`
	Status     string   `json:"status"`
	Circles    int      `json:"circles"`
	Voices     int      `json:"voices"`
	Refreshed  int      `json:"refreshed"`
	NewWorks   int      `json:"newWorks"`
	FeedItems  int      `json:"feedItems"`
	Deferred   int      `json:"deferred"`
	WatchRunID int64    `json:"watchRunId,omitempty"`
	Failures   []string `json:"failures"`
}

func creatorSubscriptionNodes() []map[string]string {
	return []map[string]string{
		{"id": "catalogs", "type": "creator_catalogs", "displayName": "Refresh subscribed catalogs"},
		{"id": "metadata", "type": "sync_metadata", "displayName": "Sync new work metadata"},
		{"id": "feed", "type": "release_feed", "displayName": "Add new works to feeds"},
		{"id": "watch", "type": "dispatch_child_workflows", "displayName": "Check Availability Watch"},
	}
}

func (s *Server) enqueueCreatorSubscriptionRefresh(ctx context.Context, trigger workflowRunTrigger, requestedBy int64, availabilityWatch bool) (creatorSubscriptionRunResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return creatorSubscriptionRunResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var active int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM workflow_run WHERE workflow_code = ? AND status IN ('queued', 'running')
	`, creatorSubscriptionWorkflowCode).Scan(&active); err != nil {
		return creatorSubscriptionRunResult{}, err
	}
	if active > 0 {
		return creatorSubscriptionRunResult{}, errCreatorSubscriptionRunActive
	}
	definitionID, err := workflow.EnsureDefinition(ctx, tx, creatorSubscriptionWorkflowCode, creatorSubscriptionDisplayName, creatorSubscriptionDescription, map[string]any{"nodes": creatorSubscriptionNodes()})
	if err != nil {
		return creatorSubscriptionRunResult{}, err
	}
	result := creatorSubscriptionRunResult{Status: "queued", Failures: []string{}}
	input := map[string]any{"availability_watch": availabilityWatch}
	if requestedBy > 0 {
		input[workflowRunRequesterKey] = requestedBy
	}
	runID, err := workflow.InsertRun(ctx, tx, definitionID, creatorSubscriptionWorkflowCode, creatorSubscriptionDisplayName, "queued", trigger.Type, trigger.Reason, input, result)
	if err != nil {
		return creatorSubscriptionRunResult{}, err
	}
	if trigger.ID > 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE workflow_run SET trigger_id = ? WHERE id = ?", trigger.ID, runID); err != nil {
			return creatorSubscriptionRunResult{}, err
		}
	}
	var catalogNodeID int64
	for index, node := range creatorSubscriptionNodes() {
		id, err := workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{
			NodeID: node["id"], NodeType: node["type"], DisplayName: node["displayName"], Position: index + 1, Status: "queued",
		})
		if err != nil {
			return creatorSubscriptionRunResult{}, err
		}
		if index == 0 {
			catalogNodeID = id
		}
	}
	jobID, err := workflow.InsertJob(ctx, tx, runID, workflow.JobSpec{
		NodeRunID: catalogNodeID, WorkerType: creatorSubscriptionWorkerType, Status: "queued",
		Priority: workflow.JobPriorityForTrigger(trigger.Type), ResourceKey: "metadata:provider",
		Payload:    creatorSubscriptionJobPayload{RequestedByUserID: requestedBy, AvailabilityWatch: availabilityWatch},
		Checkpoint: map[string]any{"phase": "queued"}, Recoverable: false, MaxRetries: 1,
	})
	if err != nil {
		return creatorSubscriptionRunResult{}, err
	}
	if err := s.workflowStore.CommitQueuedJob(tx); err != nil {
		return creatorSubscriptionRunResult{}, err
	}
	result.RunID, result.JobID = runID, jobID
	return result, nil
}

const creatorSubscriptionDescription = "Refresh subscribed circle and voice actor catalogs, sync the metadata of new works, add them to subscribers' feeds, and check Availability Watch."

func (s *Server) executeCreatorSubscriptionRefreshJob(ctx context.Context, job workflowJobRecord) error {
	var payload creatorSubscriptionJobPayload
	if err := decodeWorkflowJobPayload(job.PayloadJSON, &payload); err != nil {
		s.failJobOrLog(ctx, job, "Subscription refresh input is invalid")
		return err
	}
	nodeIDs, err := workflow.NodeRunIDs(ctx, s.db, job.RunID)
	if err != nil {
		s.failJobOrLog(ctx, job, err.Error())
		return err
	}
	execution := &creatorSubscriptionExecution{
		result: creatorSubscriptionRunResult{RunID: job.RunID, JobID: job.ID, Status: "succeeded", Failures: []string{}},
		feed:   map[int64][]string{},
	}
	if err := s.activateCreatorSubscriptions(ctx); err != nil {
		s.failJobOrLog(ctx, job, "Subscriptions could not be loaded")
		return err
	}
	if err := s.refreshSubscribedCreatorCatalogs(ctx, job, execution); err != nil {
		if ctx.Err() == nil {
			s.failJobOrLog(ctx, job, "Subscribed catalogs could not be refreshed")
		}
		return err
	}
	if err := s.activateCreatorSubscriptions(ctx); err != nil {
		s.failJobOrLog(ctx, job, "Subscriptions could not be loaded")
		return err
	}
	s.checkpointJobOrLog(ctx, job, "new_works", execution.result, 0, 0)
	if err := s.processCreatorReleaseCandidates(ctx, job.RunID, s.newDLsiteMetadataSyncer(ctx), execution); err != nil {
		if ctx.Err() == nil {
			s.failJobOrLog(ctx, job, "New works could not be added to feeds")
		}
		return err
	}
	if payload.AvailabilityWatch {
		s.dispatchSubscriptionAvailabilityWatch(ctx, job.RunID, execution)
	} else {
		execution.watch = "skipped"
	}
	if len(execution.result.Failures) > 0 {
		execution.result.Status = "partial"
	}
	if err := s.finishCreatorSubscriptionJob(ctx, job, nodeIDs, execution); err != nil {
		s.failJobOrLog(ctx, job, "Subscription refresh could not be finalized")
		return err
	}
	return nil
}

type subscribedCircle struct {
	partyID  int64
	circleID string
	name     string
}

// refreshSubscribedCreatorCatalogs pulls each subscribed catalog once,
// including the catalogs of pending subscriptions, whose first successful
// pull sets their baseline.
func (s *Server) refreshSubscribedCreatorCatalogs(ctx context.Context, job workflowJobRecord, execution *creatorSubscriptionExecution) error {
	circles, err := s.subscribedCircles(ctx)
	if err != nil {
		return err
	}
	persons, err := s.subscribedVoices(ctx)
	if err != nil {
		return err
	}
	result := &execution.result
	result.Circles, result.Voices = len(circles), len(persons)
	total := len(circles) + len(persons)
	recent := time.Now().UTC().Add(-creatorSubscriptionRecentPull)
	client := s.newDLsiteClient()
	for index, circle := range circles {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.creatorCatalogPulledSince(ctx, circle.partyID, 0, recent) {
			continue
		}
		if circle.circleID == "" {
			execution.fail("catalogs", circle.name+": circle has no DLsite id")
			continue
		}
		mode, err := s.creatorSubjectPullMode(ctx, circle.partyID, 0)
		if err != nil {
			return err
		}
		pulled, err := s.runCircleCatalogRefresh(ctx, circle.partyID, circle.circleID, mode, client)
		if err != nil {
			if shutdownInterrupted(ctx) || ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("subscription circle catalog refresh failed", "circle_id", circle.circleID, "error", err)
			s.recordCircleCatalogRefreshFailure(context.WithoutCancel(ctx), circle.partyID, mode, job.RunID)
			execution.fail("catalogs", circle.circleID+": catalog refresh failed")
			continue
		}
		execution.failSeries(circle.circleID, pulled.FailedSeries())
		result.Refreshed++
		execution.catalogs = append(execution.catalogs, circle.circleID)
		s.checkpointJobOrLog(ctx, job, "catalogs", result, index+1, total)
	}
	sourceIDs, err := s.compatibleRemoteSourceIDs(ctx)
	if err != nil {
		return err
	}
	for index, personID := range persons {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.creatorCatalogPulledSince(ctx, 0, personID, recent) {
			continue
		}
		label := fmt.Sprintf("voice %d", personID)
		if name, err := s.loadPersonName(ctx, personID); err == nil && name != "" {
			label = name
		}
		if len(sourceIDs) == 0 {
			execution.fail("catalogs", label+": no compatible remote source")
			continue
		}
		mode, err := s.creatorSubjectPullMode(ctx, 0, personID)
		if err != nil {
			return err
		}
		outcome, err := s.refreshVoiceCatalogRemote(ctx, voiceCatalogProgress{runID: job.RunID}, personID, sourceIDs, mode)
		if err != nil {
			if shutdownInterrupted(ctx) || ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("subscription voice catalog refresh failed", "person_id", personID, "error", err)
			execution.fail("catalogs", label+": catalog refresh failed")
			continue
		}
		if outcome.status == "failed" || outcome.status == "partial" {
			execution.fail("catalogs", label+": some sources failed")
		}
		result.Refreshed++
		execution.catalogs = append(execution.catalogs, label)
		s.checkpointJobOrLog(ctx, job, "catalogs", result, len(circles)+index+1, total)
	}
	return nil
}

func (s *Server) creatorCatalogPulledSince(ctx context.Context, partyID, personID int64, since time.Time) bool {
	lastSuccess, err := s.creatorSubjectLastSuccess(ctx, partyID, personID)
	if err != nil || lastSuccess == "" {
		return false
	}
	parsed, err := parseSQLiteTime(lastSuccess)
	return err == nil && parsed.After(since)
}

func (s *Server) subscribedCircles(ctx context.Context) ([]subscribedCircle, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT party.id, party.display_name, COALESCE((
			SELECT external.external_id FROM party_external_id AS external
			INNER JOIN metadata_provider AS provider ON provider.id = external.provider_id AND provider.code = 'dlsite'
			WHERE external.party_id = party.id AND external.id_type = 'maker_id'
			ORDER BY external.is_primary DESC, external.id
			LIMIT 1
		), '')
		FROM party
		WHERE party.id IN (SELECT party_id FROM creator_subscription WHERE party_id IS NOT NULL)
		ORDER BY party.id
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	circles := []subscribedCircle{}
	for rows.Next() {
		var circle subscribedCircle
		if err := rows.Scan(&circle.partyID, &circle.name, &circle.circleID); err != nil {
			return nil, err
		}
		circle.circleID = normalizeMakerID(circle.circleID)
		circles = append(circles, circle)
	}
	return circles, rows.Err()
}

func (s *Server) subscribedVoices(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT person_id FROM creator_subscription WHERE person_id IS NOT NULL ORDER BY person_id
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// addSubscriptionReleasesToAvailabilityWatch adds new works to the shared
// Availability Watch pool for subscriptions that ask for it, on behalf of a
// subscriber who may edit the pool.
func (s *Server) addSubscriptionReleasesToAvailabilityWatch(ctx context.Context, codesByUser map[int64][]string, execution *creatorSubscriptionExecution) {
	if len(codesByUser) == 0 {
		return
	}
	userIDs := make([]int64, 0, len(codesByUser))
	for userID := range codesByUser {
		userIDs = append(userIDs, userID)
	}
	sort.Slice(userIDs, func(i, j int) bool { return userIDs[i] < userIDs[j] })
	for _, userID := range userIDs {
		owner, err := s.accountStore.LoadByID(ctx, userID)
		if err != nil || missingWorkflowGraphPermission(owner.Permissions, availabilityWatchPermissions) != "" {
			continue
		}
		codes, err := normalizeGraphWorkCodes(codesByUser[userID], 1000)
		if err != nil || len(codes) == 0 {
			continue
		}
		if err := s.persistAvailabilityWatchTargets(ctx, userID, codes, false); err != nil {
			execution.fail("watch", "new works could not be added to Availability Watch")
		}
	}
}

// dispatchSubscriptionAvailabilityWatch queues the Availability Watch check
// with the account that configured the watch.
func (s *Server) dispatchSubscriptionAvailabilityWatch(ctx context.Context, runID int64, execution *creatorSubscriptionExecution) {
	var ownerID sql.NullInt64
	var targets int
	err := s.db.QueryRowContext(ctx, `
		SELECT watch.configured_by_user_id, (
			SELECT COUNT(*) FROM availability_watch_target AS target WHERE target.watch_id = watch.id AND target.active = 1
		)
		FROM availability_watch AS watch WHERE watch.id = ?
	`, availabilityWatchID).Scan(&ownerID, &targets)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && targets == 0) {
		execution.watch = "empty"
		return
	}
	if err != nil {
		execution.watch = "failed"
		execution.fail("watch", "Availability Watch could not be read")
		return
	}
	owner, err := s.loadSystemWorkflowTriggerOwner(ctx, ownerID.Int64, availabilityWatchPermissions)
	if err != nil {
		execution.watch = "failed"
		execution.fail("watch", "Availability Watch: "+err.Error())
		return
	}
	watchRun, err := s.enqueueAvailabilityWatch(ctx, owner.ID, workflowRunTrigger{Type: "follow_up", Reason: fmt.Sprintf("subscription_refresh:%d", runID)})
	if errors.Is(err, errAvailabilityWatchRunActive) {
		execution.watch = "active"
		return
	}
	if err != nil {
		execution.watch = "failed"
		execution.fail("watch", "Availability Watch could not be queued")
		return
	}
	execution.watch = "queued"
	execution.result.WatchRunID = watchRun.RunID
}

// finishCreatorSubscriptionJob records the refresh's result. The works it
// found are in the feeds whatever became of the run, so a cancelled run still
// notifies their subscribers.
func (s *Server) finishCreatorSubscriptionJob(ctx context.Context, job workflowJobRecord, nodeIDs map[string]int64, execution *creatorSubscriptionExecution) error {
	result := execution.result
	node := func(id string, output map[string]any, failures []string) workflow.NodeResult {
		status := "succeeded"
		if len(failures) > 0 {
			status = "partial"
		}
		return workflow.NodeResult{NodeRunID: nodeIDs[id], Status: status, Output: output, ErrorMessage: strings.Join(failures, "\n")}
	}
	watch := node("watch", map[string]any{"state": execution.watch, "run_id": result.WatchRunID}, execution.failures["watch"])
	if execution.watch == "skipped" || execution.watch == "empty" {
		watch.Status = "skipped"
	}
	tx, err := beginTxWithDatabaseBusyRetry(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := workflow.FinishJobTx(ctx, tx, job.lease(), workflow.JobResult{
		Status: result.Status, ErrorMessage: strings.Join(result.Failures, "\n"), TriggerError: "Subscription refresh completed with some failures",
		Nodes: []workflow.NodeResult{
			node("catalogs", map[string]any{"circles": result.Circles, "voices": result.Voices, "refreshed": result.Refreshed, "catalogs": execution.catalogs}, execution.failures["catalogs"]),
			node("metadata", map[string]any{"synced": len(execution.metadata), "deferred": result.Deferred, "codes": execution.metadata}, execution.failures["metadata"]),
			node("feed", map[string]any{"new_works": result.NewWorks, "feed_items": result.FeedItems, "users": len(execution.feed)}, nil),
			watch,
		},
		Progress: &workflow.JobProgress{}, Summary: result,
	}); err != nil {
		return err
	}
	for userID, codes := range execution.feed {
		if err := createSubscriptionReleaseNotification(ctx, tx, userID, job.RunID, codes); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// createSubscriptionReleaseNotification sends one notification per run to an
// account whose feed received new works; the feed itself lists them.
func createSubscriptionReleaseNotification(ctx context.Context, tx *sql.Tx, userID, runID int64, codes []string) error {
	if len(codes) == 0 {
		return nil
	}
	message := fmt.Sprintf("%d new works from your subscriptions.", len(codes))
	if len(codes) == 1 {
		message = codes[0] + " is new from your subscriptions."
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO workflow_notification (user_id, workflow_run_id, notification_type, status, work_code, message)
		VALUES (?, ?, 'subscription_release', 'succeeded', ?, ?)
		ON CONFLICT(user_id, workflow_run_id, notification_type) DO UPDATE SET
			work_code = excluded.work_code,
			message = excluded.message
	`, userID, runID, codes[0], message)
	return err
}
