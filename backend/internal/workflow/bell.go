package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	// bellRunPreviewSize is how many entries each run section of the bell
	// lists; the rest are counted and linked to Workflows.
	bellRunPreviewSize = 5
	// bellNewsSize is how many messages the bell lists, newest first.
	bellNewsSize = 50
	// bellScanLimit bounds the rows a section is folded from.
	bellScanLimit = 2000
	// bulkWorkflowCode is the workflow whose runs only start others, so the
	// message is about those and not about the run itself.
	bulkWorkflowCode = "remote_bulk_action"
)

// BellViewer is the account a bell is read for and what it may see.
type BellViewer struct {
	UserID int64
	// CanNotify admits the account's own notifications.
	CanNotify bool
	// CanListRuns admits every run the account's workflow access shows. An
	// account without it sees the runs it started by hand.
	CanListRuns bool
	// CanViewAll lifts the limit to the private runs the account may see.
	CanViewAll   bool
	DemoShowcase bool
}

// Bell is what the header bell shows an account.
type Bell struct {
	NeedsAction BellRuns `json:"needsAction"`
	Running     BellRuns `json:"running"`
	News        BellNews `json:"news"`
	// Attention is the same runs one by one, for clients that predate the
	// sections.
	Attention BellAttention `json:"-"`
}

// BellAttention counts the runs behind the run sections and holds the newest.
type BellAttention struct {
	Total, Running int64
	Runs           []RunRecord
	RunningRun     *RunRecord
}

// BellRuns is a section of runs. Total counts entries, not runs.
type BellRuns struct {
	Total int64     `json:"total"`
	Items []BellRun `json:"items"`
}

// BellRun is one entry of a run section: a run, or the runs of one workflow
// that one request queued together.
type BellRun struct {
	// Run is the entry's newest run, or a running one in the running section.
	Run RunRecord `json:"run"`
	// RunIDs are the runs the entry stands for, newest first.
	RunIDs []int64 `json:"runIds"`
	// BatchTotal and BatchFinished count every run of the request, whatever
	// its state, as the progress of a running batch.
	BatchTotal    int64 `json:"batchTotal"`
	BatchFinished int64 `json:"batchFinished"`
	// NotificationID is the viewer's own notification of Run, 0 without one.
	NotificationID int64 `json:"notificationId"`
}

// BellNews is the section of messages.
type BellNews struct {
	Total  int64 `json:"total"`
	Unread int64 `json:"unread"`
	// Sequence is the newest message shown. Marking messages read or clearing
	// them up to it never touches one that arrived since.
	Sequence int64          `json:"sequence"`
	Items    []BellNewsItem `json:"items"`
}

// BellNewsItem is one message: a run or batch that succeeded, or news a run
// brought.
type BellNewsItem struct {
	ID           int64  `json:"id"`
	RunID        int64  `json:"runId"`
	Type         string `json:"type"`
	WorkflowCode string `json:"workflowCode"`
	// Subject names the one work, circle, or source the message is about, or
	// the first of several works.
	Subject string `json:"subject"`
	// Count is how many runs a batch folds, or how many works the news is
	// about; 0 when it was not recorded.
	Count        int64  `json:"count"`
	FileSourceID *int64 `json:"fileSourceId"`
	CreatedAt    string `json:"createdAt"`
	Unread       bool   `json:"unread"`
}

// LoadBell reads the header bell of an account. A failure is only ever an
// entry of NeedsAction, whether the account sees it as a workflow operator or
// as the one who started the run, and a run that still needs someone is not
// also a message that it ended; the news it brought is one all the same. A
// failure whose task runs again is in Running alone, and back here when that run
// settles nothing. Only what the bell shows the account hides a failure, apart
// from a success.
func (s *Store) LoadBell(ctx context.Context, viewer BellViewer) (Bell, error) {
	bell := Bell{
		NeedsAction: BellRuns{Items: []BellRun{}}, Running: BellRuns{Items: []BellRun{}},
		News: BellNews{Items: []BellNewsItem{}}, Attention: BellAttention{Runs: []RunRecord{}},
	}
	listed := visibleRunSQL("other", viewer.UserID, viewer.CanViewAll)
	attentionCondition := attentionRunCondition(viewer.UserID, listed)
	if !viewer.CanListRuns {
		// What a review or a metadata issue needs is not theirs to decide. A later
		// failure they ignored still stands for the ones before it.
		attentionCondition = "run.status IN ('failed', 'partial') AND " +
			attentionRunCondition(viewer.UserID, "EXISTS (SELECT 1 "+followedNotificationSQL("other", viewer.UserID)+")")
		listed = "EXISTS (SELECT 1 " + ownFollowedNotificationSQL("other", viewer.UserID) + ")"
	}
	// What waits for a decision does not depend on how the task ends next.
	attentionCondition += " AND (" + pendingCandidateSQL + " OR " + pendingMetadataSQL + " > 0 OR NOT " + taskRunningAgainSQL(listed) + ")"
	attention, err := s.bellRunRows(ctx, viewer, attentionCondition, "COALESCE(run.finished_at, run.created_at) DESC, run.id DESC")
	if err != nil {
		return Bell{}, err
	}
	running, err := s.bellRunRows(ctx, viewer, runningRunCondition, "run.status = 'running' DESC, run.created_at DESC, run.id DESC")
	if err != nil {
		return Bell{}, err
	}
	if err := s.loadBellRuns(ctx, viewer, attention, running, &bell); err != nil {
		return Bell{}, err
	}
	if viewer.CanNotify {
		needsAction := make(map[int64]bool, len(attention))
		for _, row := range attention {
			needsAction[row.id] = true
		}
		if bell.News, err = s.loadBellNews(ctx, viewer.UserID, needsAction); err != nil {
			return Bell{}, err
		}
	}
	return bell, nil
}

// followedNotificationSQL reads the viewer's own rows that follow the run with
// the given alias, also those the viewer dismissed.
func followedNotificationSQL(alias string, viewerUserID int64) string {
	return `FROM workflow_notification AS own WHERE own.workflow_run_id = ` + alias + `.id AND own.user_id = ` + strconv.FormatInt(viewerUserID, 10) + `
		AND own.notification_type IN ` + followedNotificationTypesSQL
}

// ownFollowedNotificationSQL reads those the viewer did not dismiss. The plus
// sign keeps the index of open messages out: it would read all of the viewer's
// for every run.
func ownFollowedNotificationSQL(alias string, viewerUserID int64) string {
	return followedNotificationSQL(alias, viewerUserID) + ` AND +own.dismissed_at IS NULL`
}

type bellRunRow struct {
	id, notificationID int64
	workflowCode       string
	batchKey           string
}

// bellRunRows lists the viewer's runs that meet condition, with only what
// folding them into entries takes.
func (s *Store) bellRunRows(ctx context.Context, viewer BellViewer, condition, order string) ([]bellRunRow, error) {
	ownNotification := ownFollowedNotificationSQL("run", viewer.UserID)
	conditions, args := []string{condition}, []any{}
	if viewer.DemoShowcase {
		conditions, args = append(conditions, "run.trigger_reason = ?"), append(args, DemoShowcaseTriggerReason)
	}
	if viewer.CanListRuns {
		conditions = append(conditions, visibleRunSQL("run", viewer.UserID, viewer.CanViewAll))
	} else {
		conditions = append(conditions, "EXISTS (SELECT 1 "+ownNotification+")")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT run.id, run.workflow_code, COALESCE((SELECT MIN(own.id) `+ownNotification+`), 0),
			COALESCE((SELECT MAX(batch.batch_key) FROM workflow_notification AS batch WHERE batch.workflow_run_id = run.id), '')
		FROM workflow_run AS run WHERE `+strings.Join(conditions, " AND ")+`
		ORDER BY `+order+` LIMIT ?
	`, append(args, bellScanLimit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []bellRunRow{}
	for rows.Next() {
		var row bellRunRow
		if err := rows.Scan(&row.id, &row.workflowCode, &row.notificationID, &row.batchKey); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// foldBellRuns makes one entry of the runs of one workflow in one batch, in
// the order of each entry's first run.
func foldBellRuns(rows []bellRunRow) [][]bellRunRow {
	entries := [][]bellRunRow{}
	position := map[[2]string]int{}
	for _, row := range rows {
		key := [2]string{row.batchKey, row.workflowCode}
		if at, found := position[key]; found && row.batchKey != "" {
			entries[at] = append(entries[at], row)
			continue
		}
		position[key] = len(entries)
		entries = append(entries, []bellRunRow{row})
	}
	return entries
}

func (s *Store) loadBellRuns(ctx context.Context, viewer BellViewer, attention, running []bellRunRow, bell *Bell) error {
	attentionEntries, runningEntries := foldBellRuns(attention), foldBellRuns(running)
	latest := attention[:min(len(attention), bellRunPreviewSize)]
	shown := []int64{}
	for _, entries := range [][][]bellRunRow{attentionEntries, runningEntries} {
		for _, entry := range entries[:min(len(entries), bellRunPreviewSize)] {
			shown = append(shown, entry[0].id)
		}
	}
	for _, row := range latest {
		shown = append(shown, row.id)
	}
	records, err := s.runRecords(ctx, viewer, shown)
	if err != nil {
		return err
	}
	bell.Attention.Total, bell.Attention.Running = int64(len(attention)), int64(len(running))
	for _, row := range latest {
		if run, found := records[row.id]; found {
			bell.Attention.Runs = append(bell.Attention.Runs, run)
		}
	}
	if len(running) > 0 {
		if run, found := records[running[0].id]; found {
			bell.Attention.RunningRun = &run
		}
	}
	if bell.NeedsAction, err = s.bellRunSection(ctx, attentionEntries, records); err != nil {
		return err
	}
	bell.Running, err = s.bellRunSection(ctx, runningEntries, records)
	return err
}

func (s *Store) bellRunSection(ctx context.Context, entries [][]bellRunRow, records map[int64]RunRecord) (BellRuns, error) {
	section := BellRuns{Total: int64(len(entries)), Items: []BellRun{}}
	for _, entry := range entries[:min(len(entries), bellRunPreviewSize)] {
		first := entry[0]
		run, found := records[first.id]
		if !found {
			continue
		}
		item := BellRun{Run: run, RunIDs: []int64{}, BatchTotal: 1, NotificationID: first.notificationID}
		for _, row := range entry {
			item.RunIDs = append(item.RunIDs, row.id)
		}
		if first.batchKey != "" {
			if err := s.db.QueryRowContext(ctx, `
				SELECT COUNT(*), COALESCE(SUM(run.status NOT IN ('queued', 'running')), 0) FROM workflow_run AS run
				WHERE run.workflow_code = ? AND run.id IN (
					SELECT workflow_run_id FROM workflow_notification WHERE batch_key = ? AND batch_key != '')
			`, first.workflowCode, first.batchKey).Scan(&item.BatchTotal, &item.BatchFinished); err != nil {
				return BellRuns{}, err
			}
		}
		section.Items = append(section.Items, item)
	}
	return section, nil
}

// runRecords reads the runs with the given ids. An account without workflow
// access gets no run summary, which may name files.
func (s *Store) runRecords(ctx context.Context, viewer BellViewer, ids []int64) (map[int64]RunRecord, error) {
	records := map[int64]RunRecord{}
	if len(ids) == 0 {
		return records, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, runSelectSQL(" AND review.user_id = "+strconv.FormatInt(viewer.UserID, 10))+
		` FROM workflow_run AS run WHERE run.id IN (SELECT value FROM json_each(?))`, string(list))
	if err != nil {
		return nil, err
	}
	runs, err := scanRuns(rows)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if !viewer.CanListRuns {
			run.SummaryJSON = "{}"
		}
		records[run.ID] = run
	}
	return records, nil
}

// loadBellNews folds an account's messages into entries. News a run brought
// replaces the plain message that the run succeeded, and the runs a bulk run
// started replace its own.
func (s *Store) loadBellNews(ctx context.Context, userID int64, needsAction map[int64]bool) (BellNews, error) {
	news := BellNews{Items: []BellNewsItem{}}
	rows, err := s.db.QueryContext(ctx, `
		SELECT notification.id, notification.workflow_run_id, notification.notification_type, notification.sequence,
			notification.created_at, notification.read_at IS NULL, notification.item_count, notification.batch_key,
			notification.notification_type IN `+followedNotificationTypesSQL+`,
			run.workflow_code, COALESCE(NULLIF(notification.work_code, ''), `+runSubjectSQL+`),
			CASE WHEN json_valid(run.input_json) THEN NULLIF(CAST(json_extract(run.input_json, '$.source_id') AS INTEGER), 0) END
		FROM workflow_notification AS notification
		INNER JOIN workflow_run AS run ON run.id = notification.workflow_run_id
		WHERE notification.user_id = ? AND notification.dismissed_at IS NULL AND notification.status = 'succeeded'
			AND NOT `+unfinishedBatchSQL+`
			AND NOT (notification.notification_type = '`+NotificationWorkflowRun+`' AND EXISTS (
				SELECT 1 FROM workflow_notification AS specific
				WHERE specific.user_id = notification.user_id AND specific.workflow_run_id = notification.workflow_run_id
					AND specific.notification_type != notification.notification_type AND specific.status = 'succeeded'))
			AND NOT (run.workflow_code = '`+bulkWorkflowCode+`' AND EXISTS (
				SELECT 1 FROM workflow_notification AS child
				WHERE child.batch_key = notification.batch_key AND child.batch_key != '' AND child.user_id = notification.user_id
					AND child.workflow_run_id != notification.workflow_run_id))
		ORDER BY notification.sequence DESC, notification.id DESC LIMIT ?
	`, userID, bellScanLimit)
	if err != nil {
		return BellNews{}, err
	}
	defer func() { _ = rows.Close() }()
	type entryKey struct{ batch, workflowCode, notificationType string }
	entries := []BellNewsItem{}
	position := map[entryKey]int{}
	for rows.Next() {
		var item BellNewsItem
		var sequence int64
		var batchKey string
		var ownOutcome bool
		var fileSourceID sql.NullInt64
		if err := rows.Scan(&item.ID, &item.RunID, &item.Type, &sequence, &item.CreatedAt, &item.Unread, &item.Count, &batchKey,
			&ownOutcome, &item.WorkflowCode, &item.Subject, &fileSourceID); err != nil {
			return BellNews{}, err
		}
		if ownOutcome && needsAction[item.RunID] {
			continue
		}
		news.Sequence = max(news.Sequence, sequence)
		item.FileSourceID = sqlutil.Int64(fileSourceID)
		key := entryKey{batchKey, item.WorkflowCode, item.Type}
		if at, found := position[key]; found && batchKey != "" {
			entries[at].Count++
			entries[at].Unread = entries[at].Unread || item.Unread
			continue
		}
		if item.Type == NotificationWorkflowRun || item.Type == "remote_fetch" || item.Type == "remote_track" {
			item.Count = 1
		}
		position[key] = len(entries)
		entries = append(entries, item)
	}
	if err := rows.Err(); err != nil {
		return BellNews{}, err
	}
	for _, item := range entries {
		if item.Unread {
			news.Unread++
		}
	}
	news.Total = int64(len(entries))
	news.Items = entries[:min(len(entries), bellNewsSize)]
	return news, nil
}
