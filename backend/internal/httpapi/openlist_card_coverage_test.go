package httpapi

import (
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// A fill stores a card every second or two for as long as it runs; the counts
// every page and poll reads stay kept while it runs, and are exact once it
// ends.
func TestOpenListCardCountsAreKeptWhileAFillStoresCards(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cache := &openListCoverageCache{now: func() time.Time { return now }}
	scope := openlist.Scope{SourceID: 7, Key: "scope-a", Root: "/", Depth: 2}
	counts := 0
	read := func(generation uint64, filling bool) {
		t.Helper()
		if _, _, err := cache.get(scope, "", generation, filling, func() (codecard.Coverage, bool, error) {
			counts++
			return codecard.Coverage{Codes: int64(counts)}, true, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want int) {
		t.Helper()
		if counts != want {
			t.Fatalf("counted %d times, want %d", counts, want)
		}
	}

	// While no fill runs, a stored card shows at once.
	read(1, false)
	read(1, false)
	expect(1)
	read(2, false)
	expect(2)

	// While a fill runs, its cards show within the kept count's lifetime.
	for generation := uint64(3); generation < 30; generation++ {
		now = now.Add(time.Second)
		read(generation, true)
	}
	expect(2)
	now = now.Add(openListCoverageTTL)
	read(30, true)
	expect(3)

	// Once the fill ended, its last cards show at once.
	now = now.Add(time.Second)
	read(31, false)
	expect(4)

	// The cleanup task drops every count.
	cache.drop()
	read(31, false)
	expect(5)

	// What a running fill still picks is counted again once it read its next
	// batch, and otherwise kept.
	lefts := 0
	left := func(cursor string) {
		t.Helper()
		if _, err := cache.fillLeft(scope, "fill\x00"+cursor, func() (int64, error) {
			lefts++
			return 0, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	left("RJ00000100")
	left("RJ00000100")
	if lefts != 1 {
		t.Fatalf("counted what is left %d times within one batch, want 1", lefts)
	}
	left("RJ00000200")
	now = now.Add(openListCoverageTTL)
	left("RJ00000200")
	if lefts != 3 {
		t.Fatalf("counted what is left %d times, want 3", lefts)
	}
}
