package codecard

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
)

// browseFolders is a folder set of synthetic work folders, one per code.
var browseFolders = FolderSet{Query: `SELECT column1 AS code, column2 AS name, column3 AS path, column4 AS modified_at FROM (VALUES
	('RJ01000001', 'RJ01000001 Folder One', '/a/1', '2026-01-01'),
	('RJ01000002', 'RJ01000002 Folder Two', '/a/2', '2026-01-02'),
	('RJ01000003', 'RJ01000003 Folder Three', '/a/3', '2026-01-03'),
	('RJ01000004', 'RJ01000004 Folder Four', '/a/4', '2026-01-04'))`}

// namedTags are tags DLsite gave without a genre id.
func namedTags(names ...string) []metadatatags.SourceTag {
	tags := []metadatatags.SourceTag{}
	for _, name := range names {
		tags = append(tags, metadatatags.SourceTag{ProviderTag: metadatatags.ProviderTag{Name: name}})
	}
	return tags
}

// seedBrowseDescriptions stores cards for RJ01000001 and RJ01000002, a
// not-found card for RJ01000003, and a library work a provider describes for
// RJ01000004, whose stale card says something else.
func seedBrowseDescriptions(t *testing.T, db *sqlutil.DB) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	high, low := 4.8, 3.1
	for _, card := range []Card{
		{Code: "RJ01000001", Status: StatusFound, Title: "Ｓｙｎｔｈｅｔｉｃ ササヤキ", Circle: "Example Circle", ReleaseDate: "2026-03-01",
			Tags: namedTags("Binaural", "Whisper"), VoiceActors: []string{"Example Voice"}, Rating: &high},
		{Code: "RJ01000002", Status: StatusFound, Title: "Another Title", Circle: "Other Circle", ReleaseDate: "2025-12-01", Rating: &low},
		{Code: "RJ01000003", Status: StatusNotFound},
		{Code: "RJ01000004", Status: StatusFound, Title: "Stale Card Title", Circle: "Example Circle", ReleaseDate: "2020-01-01"},
	} {
		if err := Save(ctx, db, card, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO work (id, primary_code, title, release_date) VALUES (40, 'rj01000004', 'Library Title', '2026-06-01')`,
		`INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json) VALUES (40, 2, 'RJ01000004', '{}')`,
		`DELETE FROM work_search WHERE rowid = 40`,
		`INSERT INTO work_search (rowid, code, title, circle, voice_actor, tag) VALUES (40, 'rj01000004', 'library title', 'library circle', '', 'whisper')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

func browseCodes(t *testing.T, db *sqlutil.DB, query BrowseQuery) []string {
	t.Helper()
	folders, total, err := Browse(context.Background(), db, browseFolders, query)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{}
	for _, folder := range folders {
		codes = append(codes, folder.Code)
	}
	if query.Limit == 0 && total != len(codes) {
		t.Fatalf("total %d for %d codes", total, len(codes))
	}
	return codes
}

func TestBrowseMatchesWhatDescribesEachCodeTheWayItsCardShowsIt(t *testing.T) {
	db := storagetest.Open(t)
	seedBrowseDescriptions(t, db)
	for name, test := range map[string]struct {
		terms []Term
		want  string
	}{
		// Text matches the folder name, and a card's title, circle, tags, and
		// voices folded as library search folds: width, case, and kana.
		"folder name":    {terms: []Term{{Kind: TermText, Value: "folder two"}}, want: "RJ01000002"},
		"folded title":   {terms: []Term{{Kind: TermText, Value: "synthetic"}}, want: "RJ01000001"},
		"kana":           {terms: []Term{{Kind: TermText, Value: "ささやき"}}, want: "RJ01000001"},
		"voice":          {terms: []Term{{Kind: TermText, Value: "example voice"}}, want: "RJ01000001"},
		"code only":      {terms: []Term{{Kind: TermCode, Value: "Another"}}, want: ""},
		"tag":            {terms: []Term{{Kind: TermTag, Value: "WHISPER"}}, want: "RJ01000001,RJ01000004"},
		"excluded tag":   {terms: []Term{{Kind: TermTag, Value: "whisper", Exclude: true}}, want: "RJ01000002,RJ01000003"},
		"rating":         {terms: []Term{{Kind: TermRatingMin, Number: 4}}, want: "RJ01000001"},
		"no name across": {terms: []Term{{Kind: TermTag, Value: "binaural whisper"}}, want: ""},
		// A code a library work describes reads the work, never its card.
		"described title":  {terms: []Term{{Kind: TermText, Value: "library title"}}, want: "RJ01000004"},
		"described circle": {terms: []Term{{Kind: TermCircle, Value: "example circle"}}, want: "RJ01000001"},
		"stale card":       {terms: []Term{{Kind: TermText, Value: "stale card"}}, want: ""},
	} {
		if got := strings.Join(browseCodes(t, db, BrowseQuery{Terms: test.terms}), ","); got != test.want {
			t.Errorf("%s: codes %s, want %s", name, got, test.want)
		}
	}
}

func TestBrowseOrdersByDescriptionWithUndescribedCodesLastBothWays(t *testing.T) {
	db := storagetest.Open(t)
	seedBrowseDescriptions(t, db)
	for _, test := range []struct {
		order      string
		descending bool
		want       []string
	}{
		{order: OrderRelease, descending: true, want: []string{"RJ01000004", "RJ01000001", "RJ01000002", "RJ01000003"}},
		{order: OrderRelease, want: []string{"RJ01000002", "RJ01000001", "RJ01000004", "RJ01000003"}},
		{order: OrderRating, want: []string{"RJ01000002", "RJ01000001", "RJ01000003", "RJ01000004"}},
		{order: OrderModified, descending: true, want: []string{"RJ01000004", "RJ01000003", "RJ01000002", "RJ01000001"}},
	} {
		if got := browseCodes(t, db, BrowseQuery{Order: test.order, Descending: test.descending}); !slices.Equal(got, test.want) {
			t.Errorf("%s descending %v: %v, want %v", test.order, test.descending, got, test.want)
		}
	}
	// A page of an order counts every match.
	folders, total, err := Browse(context.Background(), db, browseFolders, BrowseQuery{Order: OrderRelease, Descending: true, Offset: 1, Limit: 2})
	if err != nil || total != 4 || len(folders) != 2 || folders[0].Code != "RJ01000001" {
		t.Fatalf("page = %+v, total %d, %v", folders, total, err)
	}
}

func TestFoldPendingMakesACardStoredBeforeFoldingSearchable(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t)
	if _, err := db.Exec(`INSERT INTO code_card (primary_code, status, title, tags_json, fetched_at)
		VALUES ('RJ01000002', 'found', 'Unfolded Ｔｉｔｌｅ', '["Example Tag"]', '2026-01-02T03:04:05Z')`); err != nil {
		t.Fatal(err)
	}
	term := BrowseQuery{Terms: []Term{{Kind: TermText, Value: "unfolded title"}}}
	if got := browseCodes(t, db, term); len(got) != 0 {
		t.Fatalf("an unfolded card matched: %v", got)
	}
	if folded, err := FoldPending(ctx, db); err != nil || folded != 1 {
		t.Fatalf("folded %d, %v", folded, err)
	}
	if got := browseCodes(t, db, term); !slices.Equal(got, []string{"RJ01000002"}) {
		t.Fatalf("after folding: %v", got)
	}
	if got := browseCodes(t, db, BrowseQuery{Terms: []Term{{Kind: TermTag, Value: "example tag"}}}); !slices.Equal(got, []string{"RJ01000002"}) {
		t.Fatalf("tag after folding: %v", got)
	}
}
