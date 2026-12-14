package httpapi

import (
	"strconv"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// Counting a source's cards reads every code its index holds, which on a
// large index takes long enough to slow every page of the source's tab. The
// count is kept for a short while instead, by source, index state, and
// folder, so a changed index is counted again at once. While no source's card
// fill runs, a stored card changes the card generation (see
// Server.codeCardGeneration), which ends every count taken before it, so a
// card stored on its own and the end of the last running fill show at once.
// A running fill stores a card every second or two for as long as it lasts,
// so while one runs a count is kept for up to openListCoverageTTL whatever it
// stores: the fill's own progress shows at once, the counts within that. What
// a running fill still asks for past the codes it holds is kept the same way,
// until the fill reads its next batch. The cleanup task drops every count
// (see drop).
const (
	// openListCoverageTTL is how long a count is kept.
	openListCoverageTTL = 30 * time.Second
	// openListCoverageEntries bounds the counts kept: one per source and
	// folder asked for.
	openListCoverageEntries = 64
)

type openListCoverageEntry struct {
	coverage   codecard.Coverage
	found      bool
	generation uint64
	at         time.Time
}

// openListFillLeftEntry is what a source's running fill picks after its
// cursor, as counted at at.
type openListFillLeftEntry struct {
	key   string
	after int64
	at    time.Time
}

// openListCoverageCache keeps recent card counts by source, index settings,
// and folder, and what each source's running fill still picks.
type openListCoverageCache struct {
	mu      sync.Mutex
	entries map[string]openListCoverageEntry
	left    map[int64]openListFillLeftEntry
	now     func() time.Time
}

func openListCoverageKey(scope openlist.Scope, dir string) string {
	return strconv.FormatInt(scope.SourceID, 10) + "\x00" + scope.Key + "\x00" + scope.Root + "\x00" + strconv.Itoa(scope.Depth) + "\x00" + dir
}

func openListCoverageYoung(now, at time.Time) bool {
	age := now.Sub(at)
	return age >= 0 && age < openListCoverageTTL
}

// fresh reports whether a count still holds at now: while it is young and no
// card was stored since, or a card fill runs (filling).
func (entry openListCoverageEntry) fresh(now time.Time, generation uint64, filling bool) bool {
	return openListCoverageYoung(now, entry.at) && (entry.generation == generation || filling)
}

func (cache *openListCoverageCache) clock() time.Time {
	if cache.now == nil {
		return time.Now()
	}
	return cache.now()
}

// get returns the kept count of a source's folder while it is fresh, and
// otherwise counts again with count and keeps what it read. filling says a
// card fill runs. A failed count is not kept.
func (cache *openListCoverageCache) get(scope openlist.Scope, dir string, generation uint64, filling bool, count func() (codecard.Coverage, bool, error)) (codecard.Coverage, bool, error) {
	key := openListCoverageKey(scope, dir)
	cache.mu.Lock()
	entry, ok := cache.entries[key]
	cache.mu.Unlock()
	if ok && entry.fresh(cache.clock(), generation, filling) {
		return entry.coverage, entry.found, nil
	}
	coverage, found, err := count()
	if err != nil {
		return coverage, found, err
	}
	now := cache.clock()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = map[string]openListCoverageEntry{}
	}
	for candidate, kept := range cache.entries {
		if !kept.fresh(now, generation, filling) {
			delete(cache.entries, candidate)
		}
	}
	for len(cache.entries) >= openListCoverageEntries {
		oldest, oldestAt := "", now
		for candidate, kept := range cache.entries {
			if !kept.at.After(oldestAt) {
				oldest, oldestAt = candidate, kept.at
			}
		}
		delete(cache.entries, oldest)
	}
	cache.entries[key] = openListCoverageEntry{coverage: coverage, found: found, generation: generation, at: now}
	return coverage, found, nil
}

// fillLeft returns what a source's running fill picks after its cursor, as
// kept for the same key while it is young, and otherwise counts it again with
// count. key names the fill's folder, selection, and cursor, so a fill that
// read its next batch is counted again. A failed count is not kept.
func (cache *openListCoverageCache) fillLeft(scope openlist.Scope, key string, count func() (int64, error)) (int64, error) {
	key = openListCoverageKey(scope, key)
	cache.mu.Lock()
	entry, ok := cache.left[scope.SourceID]
	cache.mu.Unlock()
	if ok && entry.key == key && openListCoverageYoung(cache.clock(), entry.at) {
		return entry.after, nil
	}
	after, err := count()
	if err != nil {
		return after, err
	}
	now := cache.clock()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.left == nil {
		cache.left = map[int64]openListFillLeftEntry{}
	}
	for sourceID, kept := range cache.left {
		if !openListCoverageYoung(now, kept.at) {
			delete(cache.left, sourceID)
		}
	}
	cache.left[scope.SourceID] = openListFillLeftEntry{key: key, after: after, at: now}
	return after, nil
}

// drop forgets every kept count, as after the cards were cleared.
func (cache *openListCoverageCache) drop() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.entries, cache.left = nil, nil
}
