package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
)

// sourceChangeTriggerType marks a source presence check that a source becoming
// usable queued: created enabled, switched on, or pointed at another API.
const sourceChangeTriggerType = "source_change"

// sourcePresenceCheckDefaultIntervalMinutes is the interval a source's
// interval check offers before one is stored.
const sourcePresenceCheckDefaultIntervalMinutes = 24 * 60

// fileSourcePresenceCheck is a remote source's library work check as source
// settings show it: the latest run, the next scheduled one, the options Run
// and the automatic checks share, and the source's startup and interval check.
type fileSourcePresenceCheck struct {
	LastRun   *fileSourcePresenceCheckRun  `json:"lastRun"`
	NextRunAt *string                      `json:"nextRunAt"`
	Options   sourcePresenceCheckOptions   `json:"options"`
	Startup   sourcePresenceCheckAutomatic `json:"startup"`
	Schedule  sourcePresenceCheckAutomatic `json:"schedule"`
}

type fileSourcePresenceCheckRun struct {
	ID             int64  `json:"id"`
	Status         string `json:"status"`
	At             string `json:"at"`
	CheckedWorks   int    `json:"checkedWorks"`
	AvailableWorks int    `json:"availableWorks"`
	// IndexIncompleteWorks counts works an incomplete source index could
	// answer neither way: not found there, yet not missing.
	IndexIncompleteWorks int `json:"indexIncompleteWorks"`
}

// sourcePresenceCheckAutomatic is one automatic check of a source: at startup,
// or on an interval.
type sourcePresenceCheckAutomatic struct {
	Enabled bool `json:"enabled"`
	// IntervalMinutes is the interval check's period; the startup check has none.
	IntervalMinutes int `json:"intervalMinutes,omitempty"`
	// PausedMessage says why a switched-off check was paused, such as its
	// source being disabled.
	PausedMessage string `json:"pausedMessage,omitempty"`
}

// sourcePresenceCheckTrigger is a stored automatic check of one source.
type sourcePresenceCheckTrigger struct {
	ID               int64
	TriggerType      string
	Enabled          bool
	ScheduleJSON     string
	ConfigJSON       string
	NextRunAt        sql.NullString
	LastErrorMessage string
}

// attachSourcePresenceChecks adds each checkable remote source's check.
func (s *Server) attachSourcePresenceChecks(ctx context.Context, sources []fileSourceSummary) error {
	for index := range sources {
		if !isRemoteSourceType(sources[index].SourceType) {
			continue
		}
		check, err := s.loadSourcePresenceCheck(ctx, sources[index].ID)
		if err != nil {
			return err
		}
		sources[index].PresenceCheck = &check
	}
	return nil
}

func (s *Server) loadSourcePresenceCheck(ctx context.Context, sourceID int64) (fileSourcePresenceCheck, error) {
	check := fileSourcePresenceCheck{}
	var run fileSourcePresenceCheckRun
	var summaryJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, status, COALESCE(finished_at, started_at, created_at), COALESCE(summary_json, '{}')
		FROM workflow_run
		WHERE workflow_code = ? AND json_extract(input_json, '$.sourceId') = ?
		ORDER BY id DESC
		LIMIT 1
	`, sourcePresenceCheckWorkflowCode, sourceID).Scan(&run.ID, &run.Status, &run.At, &summaryJSON)
	switch {
	case err == nil:
		var summary struct {
			Checked    int `json:"checked_works"`
			Available  int `json:"available_works"`
			Incomplete int `json:"index_incomplete_works"`
		}
		// Tolerant: the counts only label the last run, and an unreadable
		// summary must not hide the source's check settings.
		_ = json.Unmarshal([]byte(summaryJSON), &summary)
		run.CheckedWorks, run.AvailableWorks = summary.Checked, summary.Available
		run.IndexIncompleteWorks = summary.Incomplete
		check.LastRun = &run
	case !errors.Is(err, sql.ErrNoRows):
		return check, err
	}
	triggers, err := loadSourcePresenceCheckTriggers(ctx, s.db, sourceID)
	if err != nil {
		return check, err
	}
	applySourcePresenceCheckTriggers(&check, sourceID, triggers)
	return check, nil
}

// loadSourcePresenceCheckTriggers reads a source's stored startup and interval
// checks, oldest first.
func loadSourcePresenceCheckTriggers(ctx context.Context, queryer workflowTriggerQueryer, sourceID int64) ([]sourcePresenceCheckTrigger, error) {
	rows, err := queryer.QueryContext(ctx, `
		SELECT trigger.id, trigger.trigger_type, trigger.enabled, trigger.schedule_json, trigger.config_json,
			trigger.next_run_at, trigger.last_error_message
		FROM workflow_trigger AS trigger
		INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
		WHERE definition.code = ? AND definition.scope = 'system'
			AND trigger.trigger_type IN ('startup', 'schedule')
			AND json_extract(trigger.config_json, '$.sourceId') = ?
		ORDER BY trigger.id
	`, sourcePresenceCheckWorkflowCode, sourceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var triggers []sourcePresenceCheckTrigger
	for rows.Next() {
		var trigger sourcePresenceCheckTrigger
		if err := rows.Scan(&trigger.ID, &trigger.TriggerType, &trigger.Enabled, &trigger.ScheduleJSON, &trigger.ConfigJSON,
			&trigger.NextRunAt, &trigger.LastErrorMessage); err != nil {
			return nil, err
		}
		triggers = append(triggers, trigger)
	}
	return triggers, rows.Err()
}

// applySourcePresenceCheckTriggers fills the options and automatic checks
// from a source's stored triggers. A database written before the one-per-kind
// rule may hold several of a kind: any enabled one switches the kind on, the
// oldest supplies its interval and options, and the soonest enabled interval
// check is the next run. The next save keeps only the oldest.
func applySourcePresenceCheckTriggers(check *fileSourcePresenceCheck, sourceID int64, triggers []sourcePresenceCheckTrigger) {
	check.Options = sourcePresenceCheckOptions{
		SourceID: sourceID, Library: sourcePresenceLibraryLocal, Filter: sourcePresenceFilterNoRemoteSource,
		Limit: sourcePresenceCheckDefaultLimit,
	}
	check.Startup = sourcePresenceCheckAutomatic{}
	check.Schedule = sourcePresenceCheckAutomatic{IntervalMinutes: sourcePresenceCheckDefaultIntervalMinutes}
	check.NextRunAt = nil
	var optionsFrom, firstStartup, firstSchedule *sourcePresenceCheckTrigger
	for index := range triggers {
		trigger := &triggers[index]
		automatic := &check.Startup
		if trigger.TriggerType == "schedule" {
			automatic = &check.Schedule
			if firstSchedule == nil {
				firstSchedule = trigger
				if schedule, err := validateWorkflowIntervalSchedule(trigger.ScheduleJSON); err == nil {
					check.Schedule.IntervalMinutes = schedule.IntervalMinutes
				}
			}
			if trigger.Enabled && trigger.NextRunAt.Valid && (check.NextRunAt == nil || trigger.NextRunAt.String < *check.NextRunAt) {
				next := trigger.NextRunAt.String
				check.NextRunAt = &next
			}
		} else if firstStartup == nil {
			firstStartup = trigger
		}
		automatic.Enabled = automatic.Enabled || trigger.Enabled
		if !trigger.Enabled && automatic.PausedMessage == "" {
			automatic.PausedMessage = trigger.LastErrorMessage
		}
	}
	if check.Startup.Enabled {
		check.Startup.PausedMessage = ""
	}
	if check.Schedule.Enabled {
		check.Schedule.PausedMessage = ""
	}
	optionsFrom = firstSchedule
	if optionsFrom == nil {
		optionsFrom = firstStartup
	}
	if optionsFrom != nil {
		if options, err := normalizeSourcePresenceCheckTriggerConfig(optionsFrom.ConfigJSON); err == nil && options.SourceID == sourceID {
			check.Options = options
		}
	}
}

// deleteSourcePresenceCheckTriggersTx removes the checks scheduled for a
// source that is being deleted; they are configured on that source and would
// have nowhere left to show.
func deleteSourcePresenceCheckTriggersTx(ctx context.Context, tx *sql.Tx, sourceID int64) error {
	_, err := tx.ExecContext(ctx, `
		DELETE FROM workflow_trigger
		WHERE workflow_definition_id IN (
				SELECT id FROM workflow_definition WHERE code = ? AND scope = 'system'
			)
			AND json_extract(config_json, '$.sourceId') = ?
	`, sourcePresenceCheckWorkflowCode, sourceID)
	return err
}

// queueSourceChangePresenceCheck asks a source that just became usable which
// local works without a remote source it has, as a recorded run with the
// default options. A source that cannot answer work checks is skipped.
func (s *Server) queueSourceChangePresenceCheck(ctx context.Context, sourceID int64, reason string) {
	_, err := s.enqueueSourcePresenceCheck(ctx, sourcePresenceCheckOptions{SourceID: sourceID},
		workflowRunTrigger{Type: sourceChangeTriggerType, Reason: reason})
	var inputErr sourcePresenceCheckInputError
	if err != nil && !errors.As(err, &inputErr) {
		slog.Warn("source change presence check could not be queued", "source_id", sourceID, "error", err)
	}
}
