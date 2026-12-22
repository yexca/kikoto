package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
)

// Demo eligibility is read for every request, so a work that stops being
// eligible stops streaming at once.
func TestDemoMediaStreamTargetFollowsEligibility(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{Mode: config.ModeDemo})
	workID := insertDemoSecurityWork(t, db, "RJDEMO100", "Demo work", "general", true)
	for _, statement := range []string{
		`INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder')`,
		`INSERT INTO media_item (id, work_id, kind, title, fingerprint) SELECT 1, id, 'audio', 'Track', 'demo-stream' FROM work WHERE primary_code = 'RJDEMO100'`,
		`INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, availability) VALUES (1, 1, 1, 'local', 'Library/RJDEMO100/track.mp3', 'available')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if target, err := server.loadMediaStreamTarget(ctx, 1); err != nil || target.RelativePath != "Library/RJDEMO100/track.mp3" {
		t.Fatalf("eligible target = %+v, %v", target, err)
	}
	if _, err := db.Exec(`UPDATE work SET is_permanently_free = 0 WHERE id = ?`, workID); err != nil {
		t.Fatal(err)
	}
	if target, err := server.loadMediaStreamTarget(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("ineligible target = %+v, %v", target, err)
	}
}

// A cached copy's check time is written once it is old, not by each of the
// range requests that follow.
func TestMediaStreamTargetCheckIsDueOnlyWhenStale(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	for _, statement := range []string{
		`INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder')`,
		`INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000000', 'Example Work')`,
		`INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES (1, 1, 'audio', 'Track', 'stream-check')`,
		`INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, availability) VALUES (1, 1, 1, 'cache', 'track.mp3', 'available')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		checked string
		due     bool
	}{
		{checked: `NULL`, due: true},
		{checked: `CURRENT_TIMESTAMP`, due: false},
		{checked: `datetime('now', '-11 minutes')`, due: true},
	} {
		if _, err := db.Exec(`UPDATE media_file_location SET last_checked_at = ` + test.checked + ` WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		target, err := server.loadMediaStreamTarget(context.Background(), 1)
		if err != nil || target.CheckDue != test.due {
			t.Fatalf("last_checked_at %s: due = %v, %v", test.checked, target.CheckDue, err)
		}
	}
}
