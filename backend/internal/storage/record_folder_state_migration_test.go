package storage

import (
	"strings"
	"testing"
)

// Migration 113 lets a viewer mark record folders beside the marks files
// already have, and forgetting a folder drops its marks through an index.
func TestMigrationAddsFolderMarksBesideTheFileMarks(t *testing.T) {
	db := openMigratedThrough(t, 111)
	for _, statement := range []string{
		`INSERT INTO user_account(id, username, role, enabled) VALUES (7, 'viewer', 'user', 1)`,
		`INSERT INTO record_folder(id, root_id, name, relative_path, path_key) VALUES (3, 1, 'trip', 'trip', 'trip')`,
		`INSERT INTO record_asset(id, root_id, folder_id, name, relative_path, path_key, kind) VALUES (5, 1, 3, 'clip.mp4', 'trip/clip.mp4', 'trip/clip.mp4', 'video')`,
		`INSERT INTO record_asset_state(user_id, asset_id, favorite) VALUES (7, 5, 1)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	migrateThrough(t, db, 113)

	var fileMarks int
	if err := db.QueryRow(`SELECT COUNT(*) FROM record_asset_state WHERE favorite=1`).Scan(&fileMarks); err != nil || fileMarks != 1 {
		t.Fatalf("file marks after the upgrade = %d, %v", fileMarks, err)
	}
	if _, err := db.Exec(`INSERT INTO record_folder_state(user_id, folder_id, favorite) VALUES (7, 3, 1)`); err != nil {
		t.Fatal(err)
	}
	var id, parent, unused int
	var plan string
	if err := db.QueryRow(`EXPLAIN QUERY PLAN SELECT 1 FROM record_folder_state WHERE folder_id = 3`).Scan(&id, &parent, &unused, &plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "INDEX") {
		t.Errorf("the check of a forgotten folder plans %q, want an index", plan)
	}
	if _, err := db.Exec(`DELETE FROM record_folder WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	var folderMarks int
	if err := db.QueryRow(`SELECT COUNT(*) FROM record_folder_state`).Scan(&folderMarks); err != nil || folderMarks != 0 {
		t.Fatalf("marks of a forgotten folder = %d, %v", folderMarks, err)
	}
	migrateToHead(t, db)
}
