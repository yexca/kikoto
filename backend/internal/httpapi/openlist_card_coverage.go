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
// count is kept for a short while instead. Cards stored or cleared change the
// card generation (see Server.codeCardGeneration), which ends every count
// taken before, so a fill's progress and its result show at once; an index
// run or a metadata sync shows within openListCoverageTTL.
const (
	// openListCoverageTTL is how long a count is kept while no card changed.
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

// openListCoverageCache keeps recent card counts by source, index settings,
// and folder.
type openListCoverageCache struct {
	mu      sync.Mutex
	entries map[string]openListCoverageEntry
	now     func() time.Time
}

func openListCoverageKey(scope openlist.Scope, dir string) string {
	return strconv.FormatInt(scope.SourceID, 10) + "\x00" + scope.Key + "\x00" + scope.Root + "\x00" + strconv.Itoa(scope.Depth) + "\x00" + dir
}

func (entry openListCoverageEntry) fresh(now time.Time, generation uint64) bool {
	age := now.Sub(entry.at)
	return entry.generation == generation && age >= 0 && age < openListCoverageTTL
}

// get returns the kept count of a source's folder while it is fresh, and
// otherwise counts again with count and keeps what it read. A failed count is
// not kept.
func (cache *openListCoverageCache) get(scope openlist.Scope, dir string, generation uint64, count func() (codecard.Coverage, bool, error)) (codecard.Coverage, bool, error) {
	key := openListCoverageKey(scope, dir)
	clock := cache.now
	if clock == nil {
		clock = time.Now
	}
	cache.mu.Lock()
	entry, ok := cache.entries[key]
	cache.mu.Unlock()
	if ok && entry.fresh(clock(), generation) {
		return entry.coverage, entry.found, nil
	}
	coverage, found, err := count()
	if err != nil {
		return coverage, found, err
	}
	now := clock()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = map[string]openListCoverageEntry{}
	}
	for candidate, kept := range cache.entries {
		if !kept.fresh(now, generation) {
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
