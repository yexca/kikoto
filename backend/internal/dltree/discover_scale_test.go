package dltree

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
)

// TestDiscoveryScale times the discovery reads over a mirror the size of a
// full DLTree index. It asserts no latency: run it with
// KIKOTO_DLTREE_SCALE=1 and -v to read the timings.
func TestDiscoveryScale(t *testing.T) {
	if os.Getenv("KIKOTO_DLTREE_SCALE") != "1" {
		t.Skip("opt-in scale experiment")
	}
	ctx := context.Background()
	store, db, sourceID := newTestStore(t)
	const entries, owned, cards, circles = 80000, 3000, 5000, 4000
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < entries; index++ {
		code := fmt.Sprintf("RJ%08d", 1000000+index)
		circle := fmt.Sprintf("circle %d", index%circles)
		voices := fmt.Sprintf("\nvoice %d\nvoice %d\n", index%3000, (index*7)%3000)
		var added any
		if index >= entries-300 {
			added = fmt.Sprintf("2026-12-%02dT00:00:00Z", 1+index%3)
		}
		if _, err := tx.Exec(`INSERT INTO dltree_entry (file_source_id, code, title, circle, changed_revision, synced_at, added_at,
			voice_actors_json, sale_date, work_type, listed_revision, search_title, search_circle, search_voices)
			VALUES (?, ?, ?, ?, 1, '2026-12-01T00:00:00Z', ?, '["voice"]', '2020-01-01', ?, ?, ?, ?, ?)`,
			sourceID, code, "title "+code, circle, added, []string{"SOU", "ASMR", "MOV"}[index%3], index/1000, "title "+code, circle, voices); err != nil {
			t.Fatal(err)
		}
		if index < cards {
			if _, err := tx.Exec(`INSERT INTO code_card (primary_code, status, title, circle, tags_json, voice_actors_json, rating, sales, fetched_at,
				search_title, search_circle, search_tags, search_voices)
				VALUES (?, 'found', ?, ?, '[]', '[]', ?, ?, '2026-12-01T00:00:00Z', ?, ?, ?, ?)`,
				code, "card "+code, circle, float64(index%50)/10, index*3, "card "+code, circle, fmt.Sprintf("tag %d", index%200), voices); err != nil {
				t.Fatal(err)
			}
		}
		if index%(entries/owned) == 0 {
			result, err := tx.Exec(`INSERT INTO work (primary_code, title) VALUES (?, ?)`, code, code)
			if err != nil {
				t.Fatal(err)
			}
			workID, _ := result.LastInsertId()
			result, err = tx.Exec(`INSERT INTO media_item (work_id, kind, title) VALUES (?, 'audio', 'track')`, workID)
			if err != nil {
				t.Fatal(err)
			}
			itemID, _ := result.LastInsertId()
			if _, err := tx.Exec(`INSERT INTO media_file_location (media_item_id, file_source_id, location_type, availability)
				VALUES (?, ?, 'local', 'available')`, itemID, sourceID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(mergedListingSQL + `1 GROUP BY entry.code`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO dltree_sync_state (file_source_id, revision, last_status, fields_json) VALUES (?, 80, 'ok', '["voiceActors","listedRevision"]')`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	timed := func(name string, run func() error) {
		started := time.Now()
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("%-28s %v", name, time.Since(started))
	}
	listed := Listed{SourceID: sourceID, Ownership: OwnershipUnowned}
	browse := func(name string, query codecard.BrowseQuery) {
		timed(name, func() error {
			query.Limit = 48
			_, total, err := codecard.Browse(ctx, db, listed.FolderSet(), query)
			t.Logf("  total %d", total)
			return err
		})
	}
	browse("browse code desc", codecard.BrowseQuery{Order: codecard.OrderCode, Descending: true})
	browse("browse added desc", codecard.BrowseQuery{Order: codecard.OrderModified, Descending: true})
	browse("browse release desc", codecard.BrowseQuery{Order: codecard.OrderRelease, Descending: true})
	browse("browse rating desc", codecard.BrowseQuery{Order: codecard.OrderRating, Descending: true})
	browse("browse circle term", codecard.BrowseQuery{Terms: []codecard.Term{{Kind: codecard.TermCircle, Value: "circle 12"}}, Order: codecard.OrderCode, Descending: true})
	browse("browse voice term", codecard.BrowseQuery{Terms: []codecard.Term{{Kind: codecard.TermVoice, Value: "voice 12"}}, Order: codecard.OrderCode, Descending: true})
	browse("browse text", codecard.BrowseQuery{Terms: []codecard.Term{{Kind: codecard.TermText, Value: "title RJ0100"}}, Order: codecard.OrderCode, Descending: true})
	browse("browse page 100", codecard.BrowseQuery{Order: codecard.OrderCode, Descending: true, Offset: 4800})
	timed("new batches", func() error { _, err := store.NewBatches(ctx, listed); return err })
	timed("count added after", func() error { _, err := store.CountAddedAfter(ctx, listed, ""); return err })
	timed("types", func() error { _, err := store.Types(ctx, listed); return err })
	timed("circles", func() error {
		groups, err := store.Circles(ctx, Listed{})
		t.Logf("  groups %d", len(groups))
		return err
	})
	interests := Interests{}
	for index := 0; index < 15; index++ {
		interests.Circles = append(interests.Circles, fmt.Sprintf("circle %d", index*13))
		interests.Voices = append(interests.Voices, fmt.Sprintf("voice %d", index*17))
		interests.Tags = append(interests.Tags, fmt.Sprintf("tag %d", index))
	}
	timed("pick candidates", func() error {
		candidates, err := store.PickCandidates(ctx, listed, interests, nil, MaxPickCandidates)
		t.Logf("  candidates %d", len(candidates))
		return err
	})
	timed("pick cold start", func() error { _, err := store.PickCandidates(ctx, listed, Interests{}, nil, 300); return err })
	timed("interest hits", func() error {
		codes, entities, err := store.InterestHits(ctx, listed, interests)
		t.Logf("  codes %d entities %d", codes, entities)
		return err
	})
	timed("coverage", func() error {
		_, err := codecard.CoverageOf(ctx, db, Listed{SourceID: sourceID, Ownership: OwnershipAll}.CodeSet(), time.Now())
		return err
	})
}
