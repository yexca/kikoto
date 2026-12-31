package library

import (
	"context"
	"testing"

	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// The voice list asks for every voice actor and reads the files in one pass; a
// voice actor's own page looks up its works. Both must count the same.
func TestVoiceAvailabilityCountsTheSameForOneVoiceActorAndForAll(t *testing.T) {
	t.Parallel()
	db := storagetest.Open(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO file_source (id, code, display_name, source_type, enabled) VALUES (50, 'example_files', 'Example Files', 'local_folder', 1)`)
	// Each work has one file, except that work 6 is an edition of work 5, so
	// voice actor 5 has one work in two places.
	places := []struct{ location, availability string }{
		{"local", "available"}, {"remote_stream", "available"}, {"cache", "available"}, {"local", "missing"}, {"local", "available"}, {"cache", "available"},
	}
	for index, place := range places {
		id := index + 1
		exec(`INSERT INTO work (id, primary_code, title) VALUES (?, ?, 'Example')`, id, testfixture.WorkCodeAt(id))
		exec(`INSERT INTO media_item (id, work_id, kind, title) VALUES (?, ?, 'audio', 'track.mp3')`, id, id)
		exec(`INSERT INTO media_file_location (media_item_id, file_source_id, location_type, path, availability) VALUES (?, 50, ?, 'track.mp3', ?)`, id, place.location, place.availability)
	}
	exec(`INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (1, 5, ?)`, testfixture.WorkCodeAt(5))
	for _, id := range []int{5, 6} {
		exec(`INSERT INTO work_edition (work_id, logical_work_id, provider_id, primary_code, is_canonical)
			VALUES (?, 1, (SELECT id FROM metadata_provider WHERE code = 'dlsite'), ?, ?)`, id, testfixture.WorkCodeAt(id), id == 5)
	}
	all := []int64{}
	for id := range int64(wholeLibraryVoiceActors) {
		all = append(all, id+1)
		exec(`INSERT INTO person (id, display_name) VALUES (?, 'Example Voice')`, id+1)
		exec(`INSERT INTO work_credit (work_id, person_id, role) VALUES (?, ?, 'voice_actor')`, id%5+1, id+1)
	}
	want := []VoiceAvailability{
		{Local: 1, Playable: 1}, {Remote: 1, Playable: 1}, {Cached: 1, Playable: 1}, {}, {Local: 1, Cached: 1, Playable: 1},
	}

	store := NewStore(db)
	together, err := store.LoadVoiceAvailability(context.Background(), all, false)
	if err != nil {
		t.Fatal(err)
	}
	for index, expected := range want {
		id := int64(index + 1)
		alone, err := store.LoadVoiceAvailability(context.Background(), []int64{id}, false)
		if err != nil {
			t.Fatal(err)
		}
		if together[id] != expected || alone[id] != expected {
			t.Errorf("voice actor %d = %+v among all and %+v alone, want %+v", id, together[id], alone[id], expected)
		}
	}
}
