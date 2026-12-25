package storage

import (
	"slices"
	"testing"
)

// Migration 114 numbers the messages an account already has in the order they
// arrived, so that opening the bell can read them. A run still pending becomes
// a message only when it ends.
func TestNotificationReadStateMigrationNumbersExistingMessages(t *testing.T) {
	db := openMigratedThrough(t, 112)
	for _, statement := range []string{
		`INSERT INTO user_account (id, username, display_name, role) VALUES (101, 'synthetic-listener', 'Listener', 'user')`,
		`INSERT INTO workflow_run (id, workflow_code, display_name, trigger_type, status) VALUES (1, 'remote_work_fetch', 'Fetch', 'manual', 'succeeded'), (2, 'remote_work_fetch', 'Fetch', 'manual', 'running'), (3, 'remote_work_fetch', 'Fetch', 'manual', 'failed')`,
		`INSERT INTO workflow_notification (id, user_id, workflow_run_id, notification_type, status) VALUES (11, 101, 1, 'remote_fetch', 'succeeded'), (12, 101, 2, 'remote_fetch', 'pending'), (13, 101, 3, 'remote_fetch', 'failed')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	migrateThrough(t, db, 114)

	rows, err := db.Query(`SELECT id FROM workflow_notification WHERE sequence > 0 AND read_at IS NULL ORDER BY sequence`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var numbered []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		numbered = append(numbered, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(numbered, []int64{11, 13}) {
		t.Fatalf("numbered messages = %v, want 11 and 13", numbered)
	}
}
