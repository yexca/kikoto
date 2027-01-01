package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
)

// Fetching a work stores its DLsite snapshot and, moments later, a remote
// source's snapshot of the same work. The remote snapshot is the work's latest,
// yet the voice actor it credits is the DLsite creator the DLsite snapshot
// names, so the next projection gives that person the DLsite id beside the
// remote one, without a second person, and a remote snapshot naming no voice
// actor does not credit the work to the unknown voice actor.
func TestVoiceCreditProjectionTakesDLsiteIDsBehindNewerRemoteSnapshot(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000000', 'Example Work'), (2, 'RJ00000001', 'Example Work 2')`); err != nil {
		t.Fatal(err)
	}
	var remoteProviderID int64
	if err := db.Writer().QueryRow(`INSERT INTO metadata_provider (code, display_name) VALUES ('test_remote_metadata', 'Test remote metadata') RETURNING id`).Scan(&remoteProviderID); err != nil {
		t.Fatal(err)
	}
	insertProjectionSnapshot(t, db, 1, "2000-01-01 00:00:00", `{"workno":"RJ00000000","creaters":{"voice_by":[{"id":"100","name":"Example Voice A","classification":"voice_by"}]}}`)
	insertProjectionSnapshot(t, db, 2, "2000-01-01 00:00:00", `{"workno":"RJ00000001","creaters":{"voice_by":[{"id":"101","name":"Example Voice B","classification":"voice_by"}]}}`)
	remote := map[int64]string{
		1: `{"source_id":"RJ00000000","vas":[{"id":"va-1","name":"Example Voice A"}]}`,
		2: `{"source_id":"RJ00000001","vas":[]}`,
	}
	for _, workID := range []int64{1, 2} {
		var snapshotID int64
		if err := db.Writer().QueryRow(`
			INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json, fetched_at)
			VALUES (?, ?, 'example', ?, '2000-01-01 00:00:05') RETURNING id
		`, workID, remoteProviderID, remote[workID]).Scan(&snapshotID); err != nil {
			t.Fatal(err)
		}
		// An earlier projection version projected only the remote snapshot.
		if _, err := db.Exec(`
			INSERT INTO work_snapshot_projection (work_id, kind, snapshot_id, version, input_hash)
			VALUES (?, 'voice_credit', ?, ?, 'earlier')
		`, workID, snapshotID, voiceCreditProjectionVersion-1); err != nil {
			t.Fatal(err)
		}
	}
	// Persisting the remote work credited its voice actor with the remote id.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := syncVoiceCreditSnapshot(ctx, tx, voiceCreditSnapshotRow{
		WorkID: 1, ProviderID: sql.NullInt64{Int64: remoteProviderID, Valid: true}, Raw: remote[1],
	}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if err := (&Server{db: db}).projectChangedVoiceCredits(ctx); err != nil {
		t.Fatal(err)
	}

	type identity struct{ Person, Provider, ID string }
	rows, err := db.Query(`
		SELECT person.display_name, provider.code, external.external_id
		FROM person_external_id AS external
		INNER JOIN person ON person.id = external.person_id
		INNER JOIN metadata_provider AS provider ON provider.id = external.provider_id
		WHERE external.id_type = 'voice_actor_id'
		ORDER BY person.display_name, provider.code
	`)
	if err != nil {
		t.Fatal(err)
	}
	identities := []identity{}
	for rows.Next() {
		var row identity
		if err := rows.Scan(&row.Person, &row.Provider, &row.ID); err != nil {
			t.Fatal(err)
		}
		identities = append(identities, row)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	wantIdentities := []identity{
		{"Example Voice A", "dlsite", "100"},
		{"Example Voice A", "test_remote_metadata", "va-1"},
		{"Example Voice B", "dlsite", "101"},
	}
	if !reflect.DeepEqual(identities, wantIdentities) {
		t.Fatalf("voice actor ids = %v, want %v", identities, wantIdentities)
	}

	type credit struct {
		WorkID           int64
		Person, Provider string
	}
	rows, err = db.Query(`
		SELECT credit.work_id, person.display_name, provider.code
		FROM work_credit AS credit
		INNER JOIN person ON person.id = credit.person_id
		INNER JOIN metadata_provider AS provider ON provider.id = credit.provider_id
		WHERE credit.role = 'voice_actor'
		ORDER BY credit.work_id, person.display_name
	`)
	if err != nil {
		t.Fatal(err)
	}
	credits := []credit{}
	for rows.Next() {
		var row credit
		if err := rows.Scan(&row.WorkID, &row.Person, &row.Provider); err != nil {
			t.Fatal(err)
		}
		credits = append(credits, row)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	wantCredits := []credit{{1, "Example Voice A", "dlsite"}, {2, "Example Voice B", "dlsite"}}
	var people int
	if err := db.QueryRow(`SELECT COUNT(*) FROM person`).Scan(&people); err != nil {
		t.Fatal(err)
	}
	if people != 2 || !reflect.DeepEqual(credits, wantCredits) {
		t.Fatalf("people = %d, voice credits = %v; want 2 and %v", people, credits, wantCredits)
	}
}

// A library that credited voice actors by name stored one DLsite creator as
// two people when an original and its translation spell the name differently.
// Projecting the snapshots, which carry the creator id, leaves one person
// named by the original edition with the translated spelling as an alias,
// credited once on each work, whichever edition is projected first, and a
// later projection of the translation does not rename them.
func TestVoiceCreditProjectionMergesOneCreatorAcrossEditionSpellings(t *testing.T) {
	t.Parallel()
	for _, order := range []struct {
		name                      string
		originalID, translationID int64
	}{
		{"original first", 1, 2},
		{"translation first", 2, 1},
	} {
		t.Run(order.name, func(t *testing.T) {
			db := openMigratedTestDB(t)
			ctx := context.Background()
			for _, statement := range []string{
				fmt.Sprintf(`INSERT INTO work (id, primary_code, title) VALUES (%d, 'RJ00000000', 'Original Work'), (%d, 'RJ00000001', 'Translated Work')`, order.originalID, order.translationID),
				fmt.Sprintf(`INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (1, %d, 'RJ00000000')`, order.originalID),
				fmt.Sprintf(`INSERT INTO work_edition (work_id, logical_work_id, primary_code, is_canonical) VALUES (%d, 1, 'RJ00000000', 1), (%d, 1, 'RJ00000001', 0)`, order.originalID, order.translationID),
				// The name-only people and credits an earlier version stored.
				`INSERT INTO person (id, display_name, sort_name) VALUES (7, 'Example Voice', 'example voice'), (8, 'Example Voice Romanized', 'example voice romanized')`,
				`INSERT INTO person_alias (person_id, alias, source) VALUES (7, 'Example Voice', 'primary_name'), (8, 'Example Voice Romanized', 'primary_name')`,
				fmt.Sprintf(`INSERT INTO work_credit (work_id, person_id, role, provider_id, source)
					SELECT %d, 7, 'voice_actor', id, 'metadata_snapshot' FROM metadata_provider WHERE code = 'dlsite'
					UNION ALL SELECT %d, 8, 'voice_actor', id, 'metadata_snapshot' FROM metadata_provider WHERE code = 'dlsite'`, order.originalID, order.translationID),
			} {
				if _, err := db.Exec(statement); err != nil {
					t.Fatal(err)
				}
			}
			insertProjectionSnapshot(t, db, order.originalID, "2000-01-01 00:00:00", `{"workno":"RJ00000000","creaters":{"voice_by":[{"id":"200","name":"Example Voice","classification":"voice_by"}]}}`)
			insertProjectionSnapshot(t, db, order.translationID, "2000-01-01 00:00:00", `{"workno":"RJ00000001","creaters":{"voice_by":[{"id":"200","name":"Example Voice Romanized","classification":"voice_by"}]}}`)
			server := &Server{db: db}

			assertOnePerson := func(step string) {
				t.Helper()
				var people int
				var name string
				if err := db.QueryRow(`SELECT COUNT(*), MAX(display_name) FROM person`).Scan(&people, &name); err != nil {
					t.Fatal(err)
				}
				if people != 1 || name != "Example Voice" {
					t.Fatalf("%s: people = %d named %q, want one person named by the original edition", step, people, name)
				}
				var aliased bool
				if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM person_alias WHERE alias = 'Example Voice Romanized')`).Scan(&aliased); err != nil {
					t.Fatal(err)
				}
				credits := map[int64]int{}
				rows, err := db.Query(`SELECT work_id, COUNT(*) FROM work_credit WHERE role = 'voice_actor' GROUP BY work_id`)
				if err != nil {
					t.Fatal(err)
				}
				for rows.Next() {
					var workID int64
					var count int
					if err := rows.Scan(&workID, &count); err != nil {
						t.Fatal(err)
					}
					credits[workID] = count
				}
				if err := rows.Close(); err != nil {
					t.Fatal(err)
				}
				if want := map[int64]int{order.originalID: 1, order.translationID: 1}; !aliased || !reflect.DeepEqual(credits, want) {
					t.Fatalf("%s: translated spelling aliased = %v, credits per work = %v, want true and %v", step, aliased, credits, want)
				}
			}

			if err := server.projectChangedVoiceCredits(ctx); err != nil {
				t.Fatal(err)
			}
			assertOnePerson("first projection")

			// Forget the translation's projection, as removing one of its credits does.
			if _, err := db.Exec(`DELETE FROM work_snapshot_projection WHERE work_id = ?`, order.translationID); err != nil {
				t.Fatal(err)
			}
			if err := server.projectChangedVoiceCredits(ctx); err != nil {
				t.Fatal(err)
			}
			assertOnePerson("translation projected again")
		})
	}
}

// Demo offers the voice actors its list shows as alias candidates, counted by
// the works it shows, and does not find a voice actor whose page it hides. A
// shown voice actor's merge records and catalog state do not name a hidden one.
func TestVoiceReadsInDemoDoNotNameHiddenVoiceActors(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	execVoiceWorksFixture(t, db,
		`INSERT INTO person (id, display_name) VALUES
			(1, 'Example Voice A'), (2, 'Example Voice B'), (3, 'Example Voice C'), (4, 'Example Voice D'), (5, 'Example Voice E'), (6, 'Example Voice F')`,
		"INSERT INTO person_alias (person_id, alias, source) VALUES (2, 'Second Name', 'manual'), (3, 'Third Name', 'manual')",
		// Demo shows work 1 and hides work 2, and with it the free translation 3.
		`INSERT INTO work (id, primary_code, title, age_rating, is_permanently_free) VALUES
			(1, 'RJ00000001', 'Example Work 1', 'general', 1), (2, 'RJ00000002', 'Example Work 2', 'general', 0), (3, 'RJ00000003', 'Example Work 3', 'general', 1)`,
		"INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (1, 2, 'RJ00000002')",
		"INSERT INTO work_edition (work_id, logical_work_id, primary_code, is_canonical) VALUES (2, 1, 'RJ00000002', 1), (3, 1, 'RJ00000003', 0)",
		// Voice actor 5 has no work, and voice actor 6 has another role on work 1.
		`INSERT INTO work_credit (work_id, person_id, role) VALUES
			(1, 1, 'voice_actor'), (2, 2, 'voice_actor'), (3, 2, 'voice_actor'),
			(1, 3, 'voice_actor'), (2, 3, 'voice_actor'), (3, 3, 'voice_actor'), (1, 6, 'illustrator')`,
		"INSERT INTO voice_catalog_item (id, person_id, primary_code, work_id, title) VALUES (31, 4, 'RJ00000001', 1, 'Example Work 1'), (32, 2, 'RJ00000003', 3, 'Example Work 3')",
		"INSERT INTO file_source (id, code, display_name, source_type) VALUES (10, 'example_local', 'Example Local', 'local_scan'), (11, 'example_remote_a', 'Example Remote A', 'kikoeru_compatible')",
		"INSERT INTO media_item (id, work_id, kind, title) VALUES (21, 1, 'audio', 'Track 1'), (22, 2, 'audio', 'Track 1'), (23, 3, 'audio', 'Track 1')",
		`INSERT INTO media_file_location (media_item_id, file_source_id, location_type, path, availability) VALUES
			(21, 10, 'local', 'RJ00000001/track.mp3', 'available'), (22, 10, 'local', 'RJ00000002/track.mp3', 'available'), (23, 11, 'remote_stream', 'RJ00000003/track.mp3', 'available')`,
		// Voice actor 2 was merged into voice actor 1 and split off again.
		"INSERT INTO person_merge_review (target_person_id, source_person_id, target_name, source_name, status) VALUES (1, 2, 'Example Voice A', 'Example Voice B', 'undone'), (2, 9, 'Example Voice B', 'Second Name', 'merged')",
		`INSERT INTO voice_catalog_refresh_state (person_id, query_json, source_status_json) VALUES
			(1, '["Example Voice B"]', '[{"sourceId":11,"cursors":[{"query":"Second Name","frontier":["RJ00000002"]}]}]'), (2, '["Example Voice B"]', '[]')`,
	)
	handlers := map[config.Mode]http.Handler{}
	for _, mode := range []config.Mode{config.ModeDemo, config.ModeDevelopment} {
		server := NewServer(db, config.Config{Mode: mode})
		bootstrap := server.BootstrapDemo
		if mode == config.ModeDevelopment {
			bootstrap = server.PrepareAdministrator
		}
		if err := bootstrap(context.Background()); err != nil {
			t.Fatal(err)
		}
		handlers[mode] = server.Routes()
	}
	for _, test := range []struct {
		mode   config.Mode
		path   string
		status int
		want   []string
	}{
		{config.ModeDemo, "/api/voices/1/alias-candidates", http.StatusOK, []string{"Example Voice C 1/1/0", "Example Voice D 0/0/0"}},
		{config.ModeDemo, "/api/voices/1/alias-candidates?q=third", http.StatusOK, []string{"Example Voice C 1/1/0"}},
		{config.ModeDemo, "/api/voices/1/alias-candidates?q=second", http.StatusOK, []string{}},
		{config.ModeDemo, "/api/voices/1/alias-candidates?q=voice+b", http.StatusOK, []string{}},
		{config.ModeDemo, "/api/voices/2/alias-candidates", http.StatusNotFound, nil},
		{config.ModeDemo, "/api/voices/2", http.StatusNotFound, nil},
		{config.ModeDevelopment, "/api/voices/1/alias-candidates", http.StatusOK, []string{
			"Example Voice C 3/2/1", "Example Voice B 2/1/1", "Example Voice D 0/0/0", "Example Voice E 0/0/0", "Example Voice F 0/0/0",
		}},
		{config.ModeDevelopment, "/api/voices/2/alias-candidates?q=third", http.StatusOK, []string{"Example Voice C 3/2/1"}},
	} {
		response := httptest.NewRecorder()
		handlers[test.mode].ServeHTTP(response, httptest.NewRequest(http.MethodGet, test.path, nil))
		if response.Code != test.status {
			t.Errorf("%s %s status = %d, want %d", test.mode, test.path, response.Code, test.status)
			continue
		}
		if test.status != http.StatusOK {
			continue
		}
		var candidates []voiceAliasCandidate
		if err := json.Unmarshal(response.Body.Bytes(), &candidates); err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, item := range candidates {
			got = append(got, fmt.Sprintf("%s %d/%d/%d", item.DisplayName, item.KnownWorks, item.LocalWorks, item.RemoteWorks))
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s %s = %v, want %v", test.mode, test.path, got, test.want)
		}
	}

	hidden := []string{"Example Voice B", "Second Name", "RJ00000002"}
	for _, path := range []string{"/api/voices/1/merges", "/api/voices/2/merges", "/api/voices/1/remote-matches", "/api/voices/2/remote-matches"} {
		for mode, handler := range handlers {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			status, named := http.StatusOK, mode == config.ModeDevelopment
			if !named && strings.HasPrefix(path, "/api/voices/2/") {
				status = http.StatusNotFound
			}
			body := response.Body.String()
			names := slices.ContainsFunc(hidden, func(name string) bool { return strings.Contains(body, name) })
			if response.Code != status || names != named {
				t.Errorf("%s %s = %d %s, want %d naming the hidden voice actor: %v", mode, path, response.Code, body, status, named)
			}
		}
	}
}
