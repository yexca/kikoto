package storage

import "testing"

// Migration 112 gives Availability Watch its own schedule, which goes on
// checking when the subscription refresh would have checked it.
func TestMigrationGivesAvailabilityWatchTheScheduleThatCheckedIt(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		refreshOn   int
		config      string
		wantEnabled bool
		wantNextRun string
	}{
		{"checked by the refresh", 1, `{"availabilityWatch":true}`, true, "2026-10-02 03:00:00"},
		{"left out of the refresh", 1, `{"availabilityWatch":false}`, false, ""},
		{"refresh switched off", 0, `{"availabilityWatch":true}`, false, ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			db := openMigratedThrough(t, 111)
			if _, err := db.Exec(`
				UPDATE workflow_trigger
				SET enabled = ?, schedule_json = '{"intervalMinutes":360}', config_json = ?, next_run_at = '2026-10-02 03:00:00'
				WHERE workflow_definition_id = (SELECT id FROM workflow_definition WHERE code = 'creator_subscription_refresh')
			`, testCase.refreshOn, testCase.config); err != nil {
				t.Fatal(err)
			}
			migrateThrough(t, db, 112)

			var enabled bool
			var interval int
			var nextRun, refreshConfig string
			if err := db.QueryRow(`
				SELECT watch.enabled, json_extract(watch.schedule_json, '$.intervalMinutes'), COALESCE(watch.next_run_at, ''), refresh.config_json
				FROM workflow_trigger AS watch, workflow_trigger AS refresh
				WHERE watch.workflow_definition_id = (SELECT id FROM workflow_definition WHERE code = 'availability_watch')
					AND refresh.workflow_definition_id = (SELECT id FROM workflow_definition WHERE code = 'creator_subscription_refresh')
			`).Scan(&enabled, &interval, &nextRun, &refreshConfig); err != nil {
				t.Fatal(err)
			}
			if enabled != testCase.wantEnabled || interval != 360 || nextRun != testCase.wantNextRun || refreshConfig != "{}" {
				t.Fatalf("watch schedule = enabled %v, every %d minutes, next %q; refresh config %s", enabled, interval, nextRun, refreshConfig)
			}
			migrateToHead(t, db)
		})
	}
}
