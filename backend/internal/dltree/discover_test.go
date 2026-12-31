package dltree

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/searchtext"
)

func addedAt(t *testing.T, store *Store, code string) *string {
	t.Helper()
	details, err := store.Details(context.Background(), []string{code})
	if err != nil {
		t.Fatal(err)
	}
	if details[code] == nil {
		t.Fatalf("%s is not listed", code)
	}
	return details[code].AddedAt
}

// A code is new only when a sync adds it to a mirror that was complete
// before: not while the mirror is built, not when a listed code changes, and
// not while a mirror is built again for a new address.
func TestSyncMarksOnlyWhatACompleteMirrorGainsAsNew(t *testing.T) {
	ctx := context.Background()
	fake, client := newFakeIndex(t, "")
	store, _, sourceID := newTestStore(t)
	reported := [][]string{}
	store.OnNewCodes = func(_ context.Context, id int64, codes []string) {
		if id == sourceID {
			reported = append(reported, codes)
		}
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sync := func(at time.Time) Result {
		t.Helper()
		result, err := store.Sync(ctx, sourceID, client, at)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	sync(now)
	if len(reported) != 0 || addedAt(t, store, "RJ00000001") != nil {
		t.Fatalf("the first snapshot marked codes new: %v", reported)
	}

	fake.change(5, func(entries map[string]fakeEntry) {
		entries["RJ00000004"] = fakeEntry{title: "Fourth", changed: 5}
		entries["rj00000002"] = fakeEntry{title: "Second, retitled", changed: 4}
	})
	sync(now.Add(time.Hour))
	firstStamp := now.Add(time.Hour).Format(time.RFC3339)
	if !slices.EqualFunc(reported, [][]string{{"RJ00000004"}}, slices.Equal) {
		t.Fatalf("reported after a change = %v", reported)
	}
	if got := addedAt(t, store, "RJ00000004"); got == nil || *got != firstStamp || addedAt(t, store, "RJ00000002") != nil {
		t.Fatalf("added at = %v; a retitled code is new: %v", got, addedAt(t, store, "RJ00000002"))
	}

	// A snapshot of a complete mirror, taken when the server no longer
	// answers the changes, marks only what it gains.
	fake.change(7, func(entries map[string]fakeEntry) {
		fake.pruneBelow = 6
		entries["RJ00000005"] = fakeEntry{title: "Fifth", changed: 7}
	})
	if result := sync(now.Add(2 * time.Hour)); !result.Snapshot {
		t.Fatalf("sync past the pruned history = %+v", result)
	}
	if !slices.Equal(reported[len(reported)-1], []string{"RJ00000005"}) {
		t.Fatalf("reported after a snapshot = %v", reported)
	}
	if got := addedAt(t, store, "RJ00000004"); got == nil || *got != firstStamp {
		t.Fatalf("a snapshot moved an earlier addition to %v", got)
	}

	if err := store.Invalidate(ctx, sourceID); err != nil {
		t.Fatal(err)
	}
	fake.change(8, func(entries map[string]fakeEntry) {
		entries["RJ00000006"] = fakeEntry{title: "Sixth", changed: 8}
	})
	before := len(reported)
	sync(now.Add(3 * time.Hour))
	if len(reported) != before || addedAt(t, store, "RJ00000006") != nil || addedAt(t, store, "RJ00000004") != nil {
		t.Fatalf("a rebuilt mirror marked codes new: %v", reported[before:])
	}
}

// A sync stopped after it wrote its listing but before it recorded the
// revision reports nothing; the next sync finds those codes already mirrored
// and reports them all the same, once.
func TestNewCodesOfAStoppedSyncAreReportedByTheNext(t *testing.T) {
	ctx := context.Background()
	fake, client := newFakeIndex(t, "")
	store, db, sourceID := newTestStore(t)
	reported := [][]string{}
	store.OnNewCodes = func(_ context.Context, _ int64, codes []string) {
		reported = append(reported, codes)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.Sync(ctx, sourceID, client, now); err != nil {
		t.Fatal(err)
	}

	fake.change(5, func(entries map[string]fakeEntry) {
		entries["RJ00000004"] = fakeEntry{title: "Fourth", changed: 5}
	})
	if _, err := db.Exec(`CREATE TRIGGER stop_sync_state BEFORE UPDATE ON dltree_sync_state
		BEGIN SELECT RAISE(ABORT, 'synthetic stop'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Sync(ctx, sourceID, client, now.Add(time.Hour)); err == nil {
		t.Fatal("a sync that could not record its revision succeeded")
	}
	if len(reported) != 0 || addedAt(t, store, "RJ00000004") == nil {
		t.Fatalf("stopped sync reported %v, added at %v", reported, addedAt(t, store, "RJ00000004"))
	}
	if _, err := db.Exec(`DROP TRIGGER stop_sync_state`); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Sync(ctx, sourceID, client, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(reported, [][]string{{"RJ00000004"}}, slices.Equal) {
		t.Fatalf("reported after the next sync = %v", reported)
	}
	fake.change(6, func(entries map[string]fakeEntry) {
		entries["RJ00000003"] = fakeEntry{title: "Third, retitled", changed: 6}
	})
	if _, err := store.Sync(ctx, sourceID, client, now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(reported) != 1 {
		t.Fatalf("a later sync reported again: %v", reported)
	}
}

// fieldsIndex serves one page of a work index whose server declares optional
// fields once upgraded.
type fieldsIndex struct {
	mu       sync.Mutex
	upgraded bool
}

func (index *fieldsIndex) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /work-index/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		index.mu.Lock()
		defer index.mu.Unlock()
		health := map[string]any{"api": "work-index", "version": 1, "revision": 4, "entryCount": 2}
		if index.upgraded {
			health["fields"] = []string{"voiceActors", "saleDate", "workType", "futureField"}
		}
		_ = json.NewEncoder(w).Encode(health)
	})
	mux.HandleFunc("GET /work-index/v1/entries", func(w http.ResponseWriter, r *http.Request) {
		index.mu.Lock()
		defer index.mu.Unlock()
		entries := []map[string]any{
			{"code": "RJ00000001", "title": "Example One", "circle": "Example Circle", "changedRevision": 4},
			{"code": "RJ00000002", "title": "Example Two", "changedRevision": 3},
		}
		if index.upgraded {
			entries[0]["voiceActors"] = []string{" Example Voice ", "Example Voice", "", "Other Voice"}
			entries[0]["saleDate"] = "2026-02-30"
			entries[0]["workType"] = "Voice"
			entries[1]["saleDate"] = "2026-03-01"
		}
		if r.URL.Query().Get("since") != "" {
			entries = entries[:0]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"revision": 4, "entries": entries, "nextCursor": nil})
	})
	return mux
}

// A server upgraded to declare optional fields at the same revision is read
// again as a snapshot, so every listed code carries them, and the mirror keeps
// only the values the contract allows.
func TestSyncReadsASnapshotWhenTheServerDeclaresMoreFields(t *testing.T) {
	ctx := context.Background()
	index := &fieldsIndex{}
	server := httptest.NewServer(index.handler())
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, server.Client(), "")
	if err != nil {
		t.Fatal(err)
	}
	store, _, sourceID := newTestStore(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.Sync(ctx, sourceID, client, now); err != nil {
		t.Fatal(err)
	}
	if result, err := store.Sync(ctx, sourceID, client, now.Add(time.Hour)); err != nil || !result.Unchanged || len(result.State.Fields) != 0 {
		t.Fatalf("sync of an old server at the same revision = %+v, %v", result, err)
	}

	index.mu.Lock()
	index.upgraded = true
	index.mu.Unlock()
	result, err := store.Sync(ctx, sourceID, client, now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !result.Snapshot || !slices.Equal(result.State.Fields, []string{FieldVoiceActors, FieldSaleDate, FieldWorkType}) || len(result.NewCodes) != 0 {
		t.Fatalf("sync after the upgrade = %+v, state = %+v", result, result.State)
	}
	details, err := store.Details(ctx, []string{"RJ00000001", "RJ00000002"})
	if err != nil {
		t.Fatal(err)
	}
	first, second := details["RJ00000001"], details["RJ00000002"]
	if !slices.Equal(first.VoiceActors, []string{"Example Voice", "Other Voice"}) || first.SaleDate != "" || first.WorkType != "Voice" ||
		second.SaleDate != "2026-03-01" || len(second.VoiceActors) != 0 {
		t.Fatalf("details = %+v / %+v", first, second)
	}
	if result, err := store.Sync(ctx, sourceID, client, now.Add(3*time.Hour)); err != nil || !result.Unchanged {
		t.Fatalf("sync once the fields are known = %+v, %v", result, err)
	}
}

// Browsing listed codes matches a code by what its card says, and a code
// no card describes by what the mirror says; a tag only a card can name.
func TestBrowseMatchesAListedCodeByItsCardElseItsMirror(t *testing.T) {
	ctx := context.Background()
	store, db, sourceID := newTestStore(t)
	circle := func(name string) *string { return &name }
	err := store.applyBatch(ctx, sourceID, []Entry{
		{Code: "RJ00000001", Title: circle("Carded"), Circle: circle("Mirror Circle"), ChangedRevision: 1},
		{Code: "RJ00000002", Title: circle("Mirror only"), Circle: circle("Mirror Circle"), VoiceActors: []string{"Example Voice"}, ChangedRevision: 1},
		{Code: "RJ00000003", Title: circle("Elsewhere"), Circle: circle("Other Circle"), ChangedRevision: 1},
	}, "2026-01-01T00:00:00Z", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := codecard.Save(ctx, db, codecard.Card{
		Code: "RJ00000001", Status: codecard.StatusFound, Title: "Carded", Circle: "Card Circle",
		Tags: []metadatatags.SourceTag{{ProviderTag: metadatatags.ProviderTag{Name: "Example Tag"}}},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	browse := func(terms ...codecard.Term) string {
		t.Helper()
		listed := Listed{SourceID: sourceID, Ownership: OwnershipAll}
		rows, _, err := codecard.Browse(ctx, db, listed.FolderSet(), codecard.BrowseQuery{Terms: terms, Order: codecard.OrderCode, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		codes := []string{}
		for _, row := range rows {
			codes = append(codes, row.Code)
		}
		return strings.Join(codes, ",")
	}
	for name, test := range map[string]struct {
		term codecard.Term
		want string
	}{
		"the card's circle":         {codecard.Term{Kind: codecard.TermCircle, Value: "card circle"}, "RJ00000001"},
		"the mirror's circle":       {codecard.Term{Kind: codecard.TermCircle, Value: "Mirror Circle"}, "RJ00000002"},
		"the mirror's voice actor":  {codecard.Term{Kind: codecard.TermVoice, Value: "example voice"}, "RJ00000002"},
		"the card's tag":            {codecard.Term{Kind: codecard.TermTag, Value: "Example Tag"}, "RJ00000001"},
		"text in the mirror":        {codecard.Term{Kind: codecard.TermText, Value: "mirror only"}, "RJ00000002"},
		"excluding the card circle": {codecard.Term{Kind: codecard.TermCircle, Value: "Card Circle", Exclude: true}, "RJ00000002,RJ00000003"},
	} {
		if got := browse(test.term); got != test.want {
			t.Errorf("browse by %s = %q, want %q", name, got, test.want)
		}
	}
}

// A code two sources describe differently is found by the values its details
// show, the first source's by priority, whichever value sorts first.
func TestListedCodeIsFoundByTheCircleItsDetailsShow(t *testing.T) {
	ctx := context.Background()
	store, db, preferred := newTestStore(t)
	result, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('example_index_two', 'Example Index Two', 'dltree', 40, 1, '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := result.LastInsertId()
	text := func(value string) *string { return &value }
	for sourceID, circle := range map[int64]string{preferred: "Alpha Circle", other: "Zulu Circle"} {
		if err := store.applyBatch(ctx, sourceID, []Entry{{Code: "RJ00000001", Title: text("Example Work"), Circle: text(circle), ChangedRevision: 1}}, "2026-01-01T00:00:00Z", ""); err != nil {
			t.Fatal(err)
		}
	}
	browse := func(circle string) string {
		t.Helper()
		rows, _, err := codecard.Browse(ctx, db, Listed{Ownership: OwnershipAll}.FolderSet(), codecard.BrowseQuery{
			Terms: []codecard.Term{{Kind: codecard.TermCircle, Value: circle}}, Order: codecard.OrderCode, Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		codes := []string{}
		for _, row := range rows {
			codes = append(codes, row.Code)
		}
		return strings.Join(codes, ",")
	}
	shown := func() string {
		t.Helper()
		details, err := store.Details(ctx, []string{"RJ00000001"})
		if err != nil {
			t.Fatal(err)
		}
		return details["RJ00000001"].Circle
	}

	if circle := shown(); circle != "Alpha Circle" || browse("Alpha Circle") != "RJ00000001" || browse("Zulu Circle") != "" {
		t.Fatalf("details show %q; Alpha finds %q, Zulu finds %q", circle, browse("Alpha Circle"), browse("Zulu Circle"))
	}
	if _, err := db.Exec(`UPDATE file_source SET priority = 10 WHERE id = ?`, other); err != nil {
		t.Fatal(err)
	}
	if circle := shown(); circle != "Zulu Circle" || browse("Zulu Circle") != "RJ00000001" || browse("Alpha Circle") != "" {
		t.Fatalf("after a priority change details show %q; Zulu finds %q, Alpha finds %q", circle, browse("Zulu Circle"), browse("Alpha Circle"))
	}
}

// A recommendation matches a listed code by the circle and voice actors the
// sources it reads give it: a disabled source's mirror never makes a code
// match, though that source's own card fill still reads it.
func TestPicksMatchOnlyWhatTheReadSourcesSay(t *testing.T) {
	ctx := context.Background()
	store, db, liked := newTestStore(t)
	result, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('example_index_two', 'Example Index Two', 'dltree', 40, 1, '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := result.LastInsertId()
	for sourceID, name := range map[int64]string{liked: "Liked", other: "Other"} {
		title, circle := "Example Work", name+" Circle"
		entries := []Entry{{Code: "RJ00000001", Title: &title, Circle: &circle, VoiceActors: []string{name + " Voice"}, ChangedRevision: 1}}
		if err := store.applyBatch(ctx, sourceID, entries, "2026-01-01T00:00:00Z", ""); err != nil {
			t.Fatal(err)
		}
	}
	interests := Interests{Circles: []string{searchtext.Fold("Liked Circle")}, Voices: []string{searchtext.Fold("Liked Voice")}}
	matches := func(listed Listed) string {
		t.Helper()
		listed.Ownership = OwnershipAll
		picks, err := store.PickCandidates(ctx, listed, interests, nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		hits, _, err := store.InterestHits(ctx, listed, interests)
		if err != nil {
			t.Fatal(err)
		}
		set := InterestCodes(listed, interests)
		var fill int
		if err := db.QueryRow(`SELECT COUNT(*) FROM (`+set.Query+`)`, set.Args...).Scan(&fill); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("picks %d, hits %d, fill %d", len(picks), hits, fill)
	}

	if got := matches(Listed{}); got != "picks 1, hits 1, fill 1" {
		t.Fatalf("while the liked source is enabled: %s", got)
	}
	if _, err := db.Exec(`UPDATE file_source SET enabled = 0 WHERE id = ?`, liked); err != nil {
		t.Fatal(err)
	}
	for name, listed := range map[string]Listed{"every enabled source": {}, "the other source": {SourceID: other}} {
		if got := matches(listed); got != "picks 0, hits 0, fill 0" {
			t.Fatalf("%s after the liked source is disabled: %s", name, got)
		}
	}
	if got := matches(Listed{SourceID: liked, AnyState: true}); got != "picks 1, hits 1, fill 1" {
		t.Fatalf("the disabled source's own fill: %s", got)
	}
}

// A batch lists the codes NewBatches counts for it: a code that a source
// batched by revision added in the same second as a source batched by its
// syncs is in the revision batch only.
func TestABatchListsTheCodesItCounts(t *testing.T) {
	ctx := context.Background()
	store, db, stamped := newTestStore(t)
	result, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('example_index_two', 'Example Index Two', 'dltree', 40, 1, '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	revised, _ := result.LastInsertId()
	if _, err := db.Exec(`INSERT INTO dltree_sync_state (file_source_id, revision, last_status, fields_json) VALUES (?, 5, 'ok', ?)`,
		revised, encodeFields([]string{FieldListedRevision})); err != nil {
		t.Fatal(err)
	}
	const at = "2026-01-01T00:00:00Z"
	title, revision := "Example Work", int64(5)
	if err := store.applyBatch(ctx, stamped, []Entry{{Code: "RJ00000001", Title: &title, ChangedRevision: 1}}, at, at); err != nil {
		t.Fatal(err)
	}
	if err := store.applyBatch(ctx, revised, []Entry{{Code: "RJ00000002", Title: &title, ChangedRevision: 5, ListedRevision: &revision}}, at, at); err != nil {
		t.Fatal(err)
	}

	listed := Listed{Ownership: OwnershipAll}
	batches, err := store.NewBatches(ctx, listed)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 {
		t.Fatalf("batches = %+v", batches)
	}
	for _, batch := range batches {
		inBatch, valid, err := store.InBatch(ctx, listed, batch.Key)
		if err != nil || !valid {
			t.Fatalf("batch %s: valid %t, %v", batch.Key, valid, err)
		}
		rows, total, err := codecard.Browse(ctx, db, inBatch.FolderSet(), codecard.BrowseQuery{Order: codecard.OrderCode, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if total != batch.Total || len(rows) != batch.Total {
			t.Fatalf("batch %s counts %d and lists %d", batch.Key, batch.Total, total)
		}
	}
}

// Discovery reads dltree_listed, which must stay equal to merging the mirror
// rows of the enabled sources through every write to a mirror and every
// change of a source.
func TestMergedListingFollowsTheMirrorsAndTheirSources(t *testing.T) {
	ctx := context.Background()
	store, db, first := newTestStore(t)
	result, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('example_index_two', 'Example Index Two', 'dltree', 40, 1, '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := result.LastInsertId()
	merged := func(query string) string {
		t.Helper()
		rows, err := db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		lines := []string{}
		for rows.Next() {
			values := make([]any, 9)
			pointers := make([]any, len(values))
			for index := range values {
				pointers[index] = &values[index]
			}
			if err := rows.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			line, _ := json.Marshal(values)
			lines = append(lines, string(line))
		}
		return strings.Join(lines, "\n")
	}
	check := func(step string) {
		t.Helper()
		got := merged(`SELECT code, title, circle, added_at, search_title, search_circle, search_voices, sale_date, work_type
			FROM dltree_listed ORDER BY code`)
		// Each column is the first source's, by priority, that gives one, as Details reads it.
		first := func(value, given string) string {
			return `(SELECT ` + value + ` FROM dltree_entry AS entry INNER JOIN file_source AS source ON source.id = entry.file_source_id
				WHERE entry.code = listed.code AND source.enabled = 1 AND source.source_type = 'dltree' AND ` + given + ` <> ''
				ORDER BY source.priority, source.id LIMIT 1)`
		}
		want := merged(`SELECT listed.code, ` + first("entry.title", "entry.title") + `, ` + first("entry.circle", "entry.circle") + `,
				(SELECT CASE WHEN COUNT(entry.added_at) = COUNT(*) THEN MIN(entry.added_at) END
					FROM dltree_entry AS entry INNER JOIN file_source AS source ON source.id = entry.file_source_id
					WHERE entry.code = listed.code AND source.enabled = 1 AND source.source_type = 'dltree'),
				` + first("entry.search_title", "entry.title") + `, ` + first("entry.search_circle", "entry.circle") + `,
				` + first("entry.search_voices", "entry.search_voices") + `, ` + first("entry.sale_date", "entry.sale_date") + `,
				` + first("entry.work_type", "entry.work_type") + `
			FROM (SELECT DISTINCT entry.code FROM dltree_entry AS entry INNER JOIN file_source AS source ON source.id = entry.file_source_id
				WHERE source.enabled = 1 AND source.source_type = 'dltree') AS listed
			ORDER BY listed.code`)
		if got != want || (want == "" && step != "every source deleted") {
			t.Fatalf("%s: merged listing\n%s\nwant\n%s", step, got, want)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(code, title, kind string) Entry {
		return Entry{Code: code, Title: &title, ChangedRevision: 1, WorkType: &kind, VoiceActors: []string{"Example Voice"}}
	}
	apply := func(sourceID int64, addedAt string, entries ...Entry) {
		t.Helper()
		if err := store.applyBatch(ctx, sourceID, entries, "2026-01-01T00:00:00Z", addedAt); err != nil {
			t.Fatal(err)
		}
	}

	apply(first, "", entry("RJ00000001", "First", "audio"), entry("RJ00000002", "Second", "audio"))
	apply(second, "2026-01-02T00:00:00Z", entry("RJ00000002", "Second", "audio"), entry("RJ00000003", "Third", "audio"))
	check("both sources synced")
	apply(second, "2026-01-03T00:00:00Z", entry("RJ00000001", "First, retitled", "video"), Entry{Code: "RJ00000003", Deleted: true})
	check("a sync changed, added, and deleted rows")
	if err := store.ApplyLookup(ctx, first, LookupResult{Found: []Entry{entry("RJ00000004", "Fourth", "audio")}, Missing: []string{"RJ00000002"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	check("a live lookup")
	exec(`UPDATE dltree_entry SET search_title = NULL WHERE code = 'RJ00000001'`)
	if _, err := FoldPending(ctx, db); err != nil {
		t.Fatal(err)
	}
	check("unfolded rows folded")

	exec(`UPDATE file_source SET enabled = 0 WHERE id = ?`, second)
	check("a source turned off")
	exec(`UPDATE file_source SET enabled = 1 WHERE id = ?`, second)
	check("a source turned on")
	exec(`UPDATE file_source SET priority = 10 WHERE id = ?`, second)
	check("a source given a higher priority")
	if err := Clear(ctx, db, first); err != nil {
		t.Fatal(err)
	}
	check("a mirror cleared for a new address")
	apply(first, "", entry("RJ00000001", "First", "audio"))
	exec(`DELETE FROM file_source WHERE id = ?`, second)
	check("a source deleted")
	exec(`DELETE FROM file_source WHERE id = ?`, first)
	check("every source deleted")
}
