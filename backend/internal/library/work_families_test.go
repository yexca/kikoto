package library

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// A code leads to its canonical work through an edition, an alias, or the work
// itself, and that work alone decides whether Demo may show the code's work.
func TestCanonicalWorkOfACodeDecidesForDemo(t *testing.T) {
	t.Parallel()
	db := storagetest.Open(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	code := testfixture.WorkCodeAt
	const dlsite = "(SELECT id FROM metadata_provider WHERE code = 'dlsite')"
	for _, work := range []struct {
		id    int
		shown bool
	}{
		{1, false}, {2, true}, // a translation of a work Demo hides
		{3, true}, {4, false}, // a translation of a work Demo shows
		{5, false}, {6, true}, // the family names its canonical work by code only
		{7, true},             // known to family 1 by an alias
		{8, true}, {9, false}, // no family
		{10, true}, // the canonical work of its family is not stored
	} {
		exec(`INSERT INTO work (id, primary_code, title, age_rating, is_permanently_free) VALUES (?, ?, 'Example Work', 'general', ?)`, work.id, code(work.id), work.shown)
	}
	for _, family := range []struct {
		id, canonicalCode int
		canonicalWorkID   any
		editions          []int
	}{
		{1, 1, 1, []int{1, 2}}, {2, 3, 3, []int{3, 4}}, {3, 5, nil, []int{6}}, {4, 90, nil, []int{10}},
	} {
		exec(`INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (?, ?, ?)`, family.id, family.canonicalWorkID, code(family.canonicalCode))
		for _, id := range family.editions {
			exec(`INSERT INTO work_edition (work_id, logical_work_id, provider_id, primary_code, is_canonical) VALUES (?, ?, `+dlsite+`, ?, ?)`, id, family.id, code(id), id == family.canonicalCode)
		}
	}
	// The edition of work 4 outranks an alias. No work has code 91, and of its
	// two aliases the one with a source work decides.
	exec(`INSERT INTO metadata_provider (code, display_name) VALUES ('example_provider', 'Example Provider')`)
	for _, alias := range []struct {
		family, code int
		provider     string
		sourceWorkID any
	}{
		{1, 7, "dlsite", nil}, {1, 4, "dlsite", 1}, {1, 91, "dlsite", nil}, {2, 91, "example_provider", 3},
	} {
		exec(`INSERT INTO work_code_alias (logical_work_id, provider_id, primary_code, source_work_id)
			VALUES (?, (SELECT id FROM metadata_provider WHERE code = ?), ?, ?)`, alias.family, alias.provider, code(alias.code), alias.sourceWorkID)
	}
	store := NewStore(db)

	want := map[string]CanonicalWork{
		code(2):                  {WorkID: 1, Code: code(1), Known: true, ByEdition: true, FamilyID: 1},
		strings.ToLower(code(4)): {WorkID: 3, Code: code(3), Known: true, ByEdition: true, FamilyID: 2},
		code(6):                  {WorkID: 5, Code: code(5), Known: true, ByEdition: true, FamilyID: 3},
		code(10):                 {Code: code(90), ByEdition: true, FamilyID: 4},
		code(7):                  {WorkID: 1, Code: code(1), Known: true, FamilyID: 1},
		code(91):                 {WorkID: 3, Code: code(3), Known: true, FamilyID: 2},
		code(8):                  {WorkID: 8, Code: code(8), Known: true},
		code(92):                 {Code: code(92)},
		"not a code":             {},
	}
	codes := make([]string, 0, len(want))
	for code, expected := range want {
		codes = append(codes, code)
		alone, err := store.LoadCanonicalWorks(context.Background(), []string{code})
		if err != nil {
			t.Fatal(err)
		}
		if alone[code] != expected {
			t.Errorf("%s alone = %+v, want %+v", code, alone[code], expected)
		}
	}
	together, err := store.LoadCanonicalWorks(context.Background(), codes)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(together, want) {
		t.Errorf("together = %+v\nwant %+v", together, want)
	}

	// Work 99 does not exist and has no answer.
	eligible, err := store.LoadDemoEligibleWorks(context.Background(), []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 99, 0})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int64]bool{1: false, 2: false, 3: true, 4: true, 5: false, 6: false, 7: false, 8: true, 9: false, 10: true}; !maps.Equal(eligible, want) {
		t.Errorf("Demo eligibility = %v, want %v", eligible, want)
	}

	// Work 7 would be shown by its own flags, so a failed lookup is an error.
	exec(`DROP TABLE work_code_alias`)
	if eligible, err := store.LoadDemoEligibleWorks(context.Background(), []int64{7}); err == nil {
		t.Errorf("Demo eligibility without a readable family = %v, want an error", eligible)
	}
}
