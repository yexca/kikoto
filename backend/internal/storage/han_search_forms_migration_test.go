package storage

import "testing"

// Migration 116 changes how search text folds, so everything folded before it
// is folded again: a text left as it was would no longer match its own title.
func TestHanSearchFormsMigrationFoldsStoredSearchTextAgain(t *testing.T) {
	db := openMigratedThrough(t, 115)
	for _, statement := range []string{
		`INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000000', '櫻の聲'), (2, 'RJ00000001', 'Example Work')`,
		`DELETE FROM work_search_dirty`,
		`INSERT INTO work_search_dirty (work_id) VALUES (2)`,
		`INSERT INTO code_card (primary_code, status, title, fetched_at, search_title, search_circle) VALUES ('RJ00000002', 'found', '櫻の聲', '2026-01-02 03:04:05', '櫻の聲', '')`,
		`INSERT INTO file_source (id, code, display_name, source_type) VALUES (900, 'example', 'Example', 'dltree')`,
		`INSERT INTO dltree_entry (file_source_id, code, title, changed_revision, synced_at, search_title) VALUES (900, 'RJ00000003', '櫻の聲', 1, '2026-01-02 03:04:05', '櫻の聲')`,
		`INSERT INTO tag (id, namespace, normalized_name, display_name) VALUES (900, 'dlsite', 'example', '櫻'), (901, 'user', 'example', '櫻')`,
		`INSERT INTO person (id, display_name) VALUES (900, '櫻')`,
		`INSERT INTO party (id, party_type, display_name) VALUES (900, 'circle', '櫻')`,
		`DELETE FROM recommendation_name_dirty`,
		`INSERT INTO recommendation_name_dirty (kind, entity_id, retry_count, retry_after) VALUES ('voice', 900, 3, 9999999999)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	migrateThrough(t, db, 116)
	for query, want := range map[string]int{
		`SELECT COUNT(*) FROM work_search_dirty`:                                                   2,
		`SELECT COUNT(*) FROM code_card WHERE search_title IS NULL`:                                1,
		`SELECT COUNT(*) FROM dltree_entry WHERE search_title IS NULL`:                             1,
		`SELECT COUNT(*) FROM code_card WHERE title = '櫻の聲' AND search_circle IS NOT NULL`:         1,
		`SELECT COUNT(*) FROM recommendation_name_dirty WHERE entity_id = 900 AND retry_after = 0`: 3,
		`SELECT COUNT(*) FROM recommendation_name_dirty WHERE entity_id = 901`:                     0,
	} {
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	migrateToHead(t, db)
}
