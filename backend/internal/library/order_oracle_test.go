package library

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// orderOracleWork is one hand-placed work. The ids are chosen so that the
// work id order, the creation order, the title order, and the code order all
// disagree, and so that work ids never equal the snapshot ids they own.
type orderOracleWork struct {
	id, snapshotID int64
	codeOrdinal    int
	title          string
	createdAt      string
	release        any
	status         string
	favorite       int
}

var orderOracleWorks = []orderOracleWork{
	{id: 31, snapshotID: 3, codeOrdinal: 4, title: "Example Work 10", createdAt: "2026-03-01 10:00:00", release: "2025-06-01", status: "listening", favorite: 1},
	{id: 12, snapshotID: 8, codeOrdinal: 8, title: "example work 2", createdAt: "2026-01-15 09:00:00", release: "2024-01-01", status: "finished", favorite: 0},
	{id: 47, snapshotID: 1, codeOrdinal: 2, title: "Example Work 2", createdAt: "2026-02-10 08:00:00", release: "2025-06-01", status: "paused", favorite: 1},
	{id: 5, snapshotID: 20, codeOrdinal: 6, title: "Example Work 30", createdAt: "2026-02-10 08:00:00", release: "2025-12-31", status: "none", favorite: 0},
	{id: 23, snapshotID: 14, codeOrdinal: 1, title: "Example Work 1", createdAt: "2026-04-01 00:00:00", release: nil, status: "want_to_listen", favorite: 0},
}

func seedOrderOracleLibrary(t *testing.T) (*Store, int64) {
	t.Helper()
	db := storagetest.Open(t)
	exec := func(query string, args ...any) int64 {
		result, err := db.Exec(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Filler users and sources push every id away from small ordinals; the
	// other viewer holds different state so a join on the wrong user shows.
	exec("INSERT INTO user_account (id, username, display_name, role) VALUES (9, 'synthetic-other', 'Example Other', 'user')")
	viewer := exec("INSERT INTO user_account (id, username, display_name, role) VALUES (4, 'synthetic-viewer', 'Example Viewer', 'user')")
	exec("INSERT INTO file_source (id, code, display_name, source_type) VALUES (7, 'example_local', 'Example Local', 'local_folder')")
	var providerID int64
	if err := db.QueryRow("SELECT id FROM metadata_provider WHERE code = 'dlsite'").Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	for _, work := range orderOracleWorks {
		code := testfixture.WorkCode(testfixture.PrefixRJ, work.codeOrdinal)
		exec(`INSERT INTO work (id, primary_code, title, release_date, created_at) VALUES (?, ?, ?, ?, ?)`,
			work.id, code, work.title, work.release, work.createdAt)
		exec("INSERT INTO metadata_snapshot (id, work_id, provider_id, external_id, snapshot_json) VALUES (?, ?, ?, ?, ?)",
			work.snapshotID, work.id, providerID, code, `{"description":"snapshot of `+code+`"}`)
		exec("INSERT INTO work_source_presence (work_id, file_source_id, presence_type, remote_id, availability) VALUES (?, 7, 'local', ?, 'available')",
			work.id, "remote-"+code)
		exec("INSERT INTO user_work_state (user_id, work_id, listening_status, favorite) VALUES (?, ?, ?, ?)",
			viewer, work.id, work.status, work.favorite)
		exec("INSERT INTO user_work_state (user_id, work_id, listening_status, favorite) VALUES (9, ?, 'relisten', 1 - ?)",
			work.id, work.favorite)
	}
	return NewStore(db), viewer
}

// Each list sort returns the works in the order its documented semantics give,
// written here as literal work ids: titles compare case-insensitively as text,
// codes compare as text, and recent orders by the creation time. Equal keys
// fall back to the work id in the sort's own direction, and release ties fall
// back to the creation time first. The fixture keeps work ids, creation order,
// title order, and code order mutually different, so an order that ignores the
// key, flips its direction, or drops a tie-break returns a different sequence.
func TestListSortsFollowDocumentedKeysAndTieBreaks(t *testing.T) {
	store, viewer := seedOrderOracleLibrary(t)
	ctx := context.Background()
	for _, testCase := range []struct {
		name, sortKey, direction string
		want                     []int64
		pageOnly                 bool
	}{
		// "example work 2" (12) and "Example Work 2" (47) tie case-insensitively.
		{"title asc", "title", "asc", []int64{23, 31, 12, 47, 5}, false},
		{"title desc", "title", "desc", []int64{5, 47, 12, 31, 23}, false},
		{"title alias", "title_asc", "", []int64{23, 31, 12, 47, 5}, true},
		{"code asc", "code", "asc", []int64{23, 47, 31, 5, 12}, false},
		{"code desc", "code", "desc", []int64{12, 5, 31, 47, 23}, false},
		{"code alias", "code_asc", "", []int64{23, 47, 31, 5, 12}, true},
		// 47 and 5 share a creation time.
		{"recent desc", "recent", "desc", []int64{23, 31, 47, 5, 12}, false},
		{"recent asc", "recent", "asc", []int64{12, 5, 47, 31, 23}, false},
		{"recent default direction", "recent", "", []int64{23, 31, 47, 5, 12}, false},
		{"unknown sort falls back to recent", "unknown", "desc", []int64{23, 31, 47, 5, 12}, true},
		// 31 and 47 share a release date, and the newer 31 has the smaller id, so\n		// only the creation time (not the id) puts it first when newest-first;\n		// the creation time breaks the tie and
		// the work without a release date stays last in both directions.
		{"release desc", "release", "desc", []int64{5, 31, 47, 12, 23}, false},
		{"release asc", "release", "asc", []int64{12, 47, 31, 5, 23}, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			page, err := store.ListPage(ctx, ListOptions{UserID: viewer, PageSize: 10, Sort: testCase.sortKey, Direction: testCase.direction})
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != len(testCase.want) {
				t.Fatalf("total = %d, want %d", page.Total, len(testCase.want))
			}
			if got := workIDs(page.Works); !reflect.DeepEqual(got, testCase.want) {
				t.Fatalf("page order = %v, want %v", got, testCase.want)
			}
			if testCase.pageOnly {
				return // a shelf takes explicit keys only; others sort it by activity
			}
			shelf, err := store.ListMatchingSorted(ctx, "1 = 1", nil, MatchingListOptions{UserID: viewer, PageSize: 10, Sort: testCase.sortKey, Direction: testCase.direction})
			if err != nil {
				t.Fatal(err)
			}
			if got := workIDs(shelf); !reflect.DeepEqual(got, testCase.want) {
				t.Fatalf("shelf order = %v, want %v", got, testCase.want)
			}
		})
	}
}

// Paging walks the same literal order without repeating or skipping a work, and
// every row carries its own snapshot, source presence, and the viewer's state
// even though no id of one table equals an id of another.
func TestListPageJoinsRowsByWorkNotByOrdinal(t *testing.T) {
	store, viewer := seedOrderOracleLibrary(t)
	ctx := context.Background()
	want := []int64{23, 31, 47, 5, 12}
	got := []int64{}
	for pageNo := 1; pageNo <= 3; pageNo++ {
		page, err := store.ListPage(ctx, ListOptions{UserID: viewer, Page: pageNo, PageSize: 2, Sort: "recent", Direction: "desc"})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != len(want) {
			t.Fatalf("page %d total = %d, want %d", pageNo, page.Total, len(want))
		}
		for _, work := range page.Works {
			got = append(got, work.ID)
			var source orderOracleWork
			for _, candidate := range orderOracleWorks {
				if candidate.id == work.ID {
					source = candidate
				}
			}
			code := testfixture.WorkCode(testfixture.PrefixRJ, source.codeOrdinal)
			if work.PrimaryCode != code || work.Title != source.title || work.CreatedAt != source.createdAt {
				t.Fatalf("work %d row = %q %q %q, want %q %q %q", work.ID, work.PrimaryCode, work.Title, work.CreatedAt, code, source.title, source.createdAt)
			}
			if !strings.Contains(work.Snapshot, "snapshot of "+code) {
				t.Fatalf("work %d snapshot = %q, want the snapshot of %s", work.ID, work.Snapshot, code)
			}
			if !strings.Contains(work.SourcePresence, "remote-"+code) {
				t.Fatalf("work %d source presence = %q, want remote-%s", work.ID, work.SourcePresence, code)
			}
			if work.ListeningStatus != source.status || work.Favorite != (source.favorite == 1) {
				t.Fatalf("work %d state = %q favorite %v, want the viewer's %q favorite %d", work.ID, work.ListeningStatus, work.Favorite, source.status, source.favorite)
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paged order = %v, want %v", got, want)
	}
}

func workIDs(works []RawWork) []int64 {
	ids := []int64{}
	for _, work := range works {
		ids = append(ids, work.ID)
	}
	return ids
}
