package storage

import "testing"

// Migration 117 queues the cards whose tags have no genre ids yet for the
// background fold that links them, and leaves every other card searchable.
func TestCodeCardGenreIDsMigrationQueuesCardsWithTags(t *testing.T) {
	db := openMigratedThrough(t, 116)
	if _, err := db.Exec(`INSERT INTO code_card (primary_code, status, title, tags_json, fetched_at, search_title) VALUES
		('RJ00000001', 'found', 'Tagged', '["Example Tag"]', '2026-01-02T03:04:05Z', 'tagged'),
		('RJ00000002', 'found', 'Untagged', '[]', '2026-01-02T03:04:05Z', 'untagged'),
		('RJ00000003', 'not_found', '', '[]', '2026-01-02T03:04:05Z', '')`); err != nil {
		t.Fatal(err)
	}
	migrateThrough(t, db, 117)
	var pending string
	if err := db.QueryRow(`SELECT GROUP_CONCAT(primary_code) FROM code_card WHERE search_title IS NULL AND genre_ids_json IS NULL`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != "RJ00000001" {
		t.Fatalf("pending cards = %s, want RJ00000001", pending)
	}
	migrateToHead(t, db)
}
