package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Bounds of an interval schedule, in hours.
const (
	IntervalScheduleMinHours     = 1
	IntervalScheduleMaxHours     = 168
	IntervalScheduleDefaultHours = 24
)

// ErrNoIntervalSchedule is returned when a workflow has no interval trigger to
// change.
var ErrNoIntervalSchedule = errors.New("the workflow has no interval schedule")

// IntervalSchedule is the one interval trigger of a workflow that its own page
// configures, with how its latest runs went.
type IntervalSchedule struct {
	Enabled       bool    `json:"enabled"`
	IntervalHours int     `json:"intervalHours"`
	NextRunAt     *string `json:"nextRunAt"`
	LastRunAt     *string `json:"lastRunAt"`
	LastSuccessAt *string `json:"lastSuccessAt"`
	LastError     string  `json:"lastError"`
	// LatestRun is the workflow's newest run, whatever started it.
	LatestRun *IntervalScheduleRun `json:"latestRun"`
	// TriggerID is 0 while the workflow has no trigger.
	TriggerID int64 `json:"-"`
}

// IntervalScheduleRun is a run as a schedule states it.
type IntervalScheduleRun struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type intervalScheduleJSON struct {
	IntervalMinutes int `json:"intervalMinutes"`
}

func encodeIntervalHours(hours int) (string, error) {
	if hours < IntervalScheduleMinHours || hours > IntervalScheduleMaxHours {
		return "", fmt.Errorf("intervalHours must be between %d and %d", IntervalScheduleMinHours, IntervalScheduleMaxHours)
	}
	encoded, err := json.Marshal(intervalScheduleJSON{IntervalMinutes: hours * 60})
	return string(encoded), err
}

// IntervalSchedule reads the schedule of a workflow. Without a trigger it is
// off, at the default interval.
func (s *Store) IntervalSchedule(ctx context.Context, code string) (IntervalSchedule, error) {
	schedule := IntervalSchedule{IntervalHours: IntervalScheduleDefaultHours}
	var scheduleJSON string
	var nextRunAt, lastRunAt, lastSuccessAt sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT trigger.id, trigger.enabled, trigger.schedule_json,
			trigger.next_run_at, trigger.last_run_at, trigger.last_success_at, trigger.last_error_message
		FROM workflow_trigger AS trigger
		INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
		WHERE definition.code = ? AND trigger.trigger_type = 'schedule'
		ORDER BY trigger.id
		LIMIT 1
	`, code).Scan(&schedule.TriggerID, &schedule.Enabled, &scheduleJSON, &nextRunAt, &lastRunAt, &lastSuccessAt, &schedule.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return schedule, nil
	}
	if err != nil {
		return schedule, err
	}
	var interval intervalScheduleJSON
	if json.Unmarshal([]byte(scheduleJSON), &interval) == nil && interval.IntervalMinutes > 0 {
		schedule.IntervalHours = max(IntervalScheduleMinHours, (interval.IntervalMinutes+59)/60)
	}
	if nextRunAt.Valid && schedule.Enabled {
		schedule.NextRunAt = &nextRunAt.String
	}
	if lastRunAt.Valid {
		schedule.LastRunAt = &lastRunAt.String
	}
	if lastSuccessAt.Valid {
		schedule.LastSuccessAt = &lastSuccessAt.String
	}
	var latest IntervalScheduleRun
	err = s.db.QueryRowContext(ctx, `
		SELECT id, status FROM workflow_run WHERE workflow_code = ? ORDER BY id DESC LIMIT 1
	`, code).Scan(&latest.ID, &latest.Status)
	if err == nil {
		schedule.LatestRun = &latest
	} else if !errors.Is(err, sql.ErrNoRows) {
		return schedule, err
	}
	return schedule, nil
}

// EnsureIntervalSchedule keeps a workflow's interval trigger present, on at
// the default interval when it is missing, and plans the first run of one that
// has none, since a migration cannot know when the server starts.
func (s *Store) EnsureIntervalSchedule(ctx context.Context, code, displayName string) error {
	scheduleJSON, err := encodeIntervalHours(IntervalScheduleDefaultHours)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO workflow_trigger (workflow_definition_id, trigger_type, display_name, enabled, schedule_json, config_json)
		SELECT definition.id, 'schedule', ?, 1, ?, '{}'
		FROM workflow_definition AS definition
		WHERE definition.code = ? AND NOT EXISTS (
			SELECT 1 FROM workflow_trigger AS trigger WHERE trigger.workflow_definition_id = definition.id
		)
	`, displayName, scheduleJSON, code); err != nil {
		return err
	}
	schedule, err := s.IntervalSchedule(ctx, code)
	if err != nil || schedule.TriggerID == 0 || !schedule.Enabled {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE workflow_trigger SET next_run_at = ? WHERE id = ? AND enabled = 1 AND next_run_at IS NULL
	`, nextIntervalRun(schedule.IntervalHours), schedule.TriggerID)
	return err
}

// IntervalScheduleChange is a change to a schedule; a nil field keeps what is
// stored.
type IntervalScheduleChange struct {
	Enabled       *bool `json:"enabled"`
	IntervalHours *int  `json:"intervalHours"`
}

// Validate checks the values a request may carry.
func (change IntervalScheduleChange) Validate() error {
	if change.IntervalHours == nil {
		return nil
	}
	_, err := encodeIntervalHours(*change.IntervalHours)
	return err
}

// UpdateIntervalSchedule changes a workflow's schedule and returns it as
// stored. A schedule that is switched on or gets another interval plans its
// next run from now; any other change keeps the planned one.
func (s *Store) UpdateIntervalSchedule(ctx context.Context, code string, change IntervalScheduleChange) (IntervalSchedule, error) {
	current, err := s.IntervalSchedule(ctx, code)
	if err != nil {
		return current, err
	}
	if current.TriggerID == 0 {
		return current, ErrNoIntervalSchedule
	}
	enabled, interval := current.Enabled, current.IntervalHours
	if change.Enabled != nil {
		enabled = *change.Enabled
	}
	if change.IntervalHours != nil {
		interval = *change.IntervalHours
	}
	if enabled == current.Enabled && interval == current.IntervalHours {
		return current, nil
	}
	scheduleJSON, err := encodeIntervalHours(interval)
	if err != nil {
		return current, err
	}
	var nextRunAt any
	if enabled {
		nextRunAt = nextIntervalRun(interval)
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE workflow_trigger
		SET enabled = ?, schedule_json = ?, next_run_at = ?, last_error_message = '', updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, enabled, scheduleJSON, nextRunAt, current.TriggerID); err != nil {
		return current, err
	}
	return s.IntervalSchedule(ctx, code)
}

func nextIntervalRun(hours int) string {
	return sqlutil.Timestamp(time.Now().UTC().Add(time.Duration(hours) * time.Hour))
}

// PostponeWhileActive moves a due trigger to retryAt while a run of one of the
// workflows is queued or running, and reports whether it did.
func (s *Store) PostponeWhileActive(ctx context.Context, triggerID int64, retryAt time.Time, codes ...string) (bool, error) {
	encoded, err := json.Marshal(codes)
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE workflow_trigger SET next_run_at = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND enabled = 1 AND next_run_at IS NOT NULL AND next_run_at <= CURRENT_TIMESTAMP
			AND EXISTS (
				SELECT 1 FROM workflow_run
				WHERE workflow_code IN (SELECT value FROM json_each(?)) AND status IN ('queued', 'running')
			)
	`, sqlutil.Timestamp(retryAt), triggerID, string(encoded))
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}
