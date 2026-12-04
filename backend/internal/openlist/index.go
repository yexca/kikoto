package openlist

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/localfs"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

const (
	// DefaultScanDepth is the folder depth below the root searched for work
	// folders when a source stores none, the local scan's default.
	DefaultScanDepth = 3
	// MaxScanDepth bounds the configured depth.
	MaxScanDepth = 8
	// maxCrawlDirectories bounds the directories one crawl lists.
	maxCrawlDirectories = 20000
	// crawlConcurrency bounds the directories listed at once.
	crawlConcurrency = 4
	// maxTreeEntries bounds the files and folders read below one work folder.
	maxTreeEntries = 20000
	// maxTreeDepth bounds the folder depth read below one work folder.
	maxTreeDepth = 16
)

// ErrTooLarge reports a crawl or tree above its bound. The listing is
// incomplete, so nothing may be concluded from what it lacks.
var ErrTooLarge = errors.New("openlist listing exceeds its bound")

// Lister lists one directory.
type Lister interface {
	List(ctx context.Context, dir string) ([]Entry, error)
}

// WorkFolder is a folder below the root whose name carries a catalog code.
type WorkFolder struct {
	Code string
	Name string
	Path string
	// Modified is the folder's modification time the server reported, or
	// the zero time.
	Modified time.Time
}

// Index is the complete set of work folders below a root.
type Index struct {
	Root    string
	Folders []WorkFolder
}

// Lookup returns the work folder of a code. A code found in several folders
// resolves to the first by path, so repeated lookups agree.
func (index Index) Lookup(code string) (WorkFolder, bool) {
	code = workcode.NormalizeCatalog(code)
	if code == "" {
		return WorkFolder{}, false
	}
	at := sort.Search(len(index.Folders), func(i int) bool { return index.Folders[i].Code >= code })
	if at < len(index.Folders) && index.Folders[at].Code == code {
		return index.Folders[at], true
	}
	return WorkFolder{}, false
}

// Works returns one folder per code, in code order.
func (index Index) Works() []WorkFolder {
	works := make([]WorkFolder, 0, len(index.Folders))
	for _, folder := range index.Folders {
		if len(works) > 0 && works[len(works)-1].Code == folder.Code {
			continue
		}
		works = append(works, folder)
	}
	return works
}

// NormalizeScanDepth returns a depth between 1 and MaxScanDepth, the default
// for an unset value.
func NormalizeScanDepth(depth *int) int {
	if depth == nil || *depth <= 0 {
		return DefaultScanDepth
	}
	if *depth > MaxScanDepth {
		return MaxScanDepth
	}
	return *depth
}

// FolderCode returns the catalog code a folder name carries, by the rule the
// local scan uses: the code is a word of its own. A custom work code exists
// only in a local library and is never read from a remote folder.
func FolderCode(name string) string {
	code, _ := localfs.ExtractWorkCode(name)
	return workcode.NormalizeCatalog(code)
}

// Crawl lists the folders below root down to depth and returns every work
// folder: the outermost folder of each branch whose name carries a code. It
// does not descend into a work folder. Any listing that fails fails the
// crawl, because an incomplete index cannot say a work is absent.
func Crawl(ctx context.Context, lister Lister, root string, depth int) (Index, error) {
	root = CleanPath(root)
	if depth <= 0 {
		depth = DefaultScanDepth
	}
	type pending struct {
		path  string
		depth int
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		folders  []WorkFolder
		firstErr error
		listed   int
	)
	level := []pending{{path: root, depth: 0}}
	for len(level) > 0 {
		next := []pending{}
		semaphore := make(chan struct{}, crawlConcurrency)
		var wg sync.WaitGroup
		for _, dir := range level {
			mu.Lock()
			listed++
			tooMany := listed > maxCrawlDirectories
			if tooMany && firstErr == nil {
				firstErr = ErrTooLarge
			}
			stop := firstErr != nil
			mu.Unlock()
			if stop {
				break
			}
			wg.Add(1)
			semaphore <- struct{}{}
			go func(dir pending) {
				defer wg.Done()
				defer func() { <-semaphore }()
				entries, err := lister.List(ctx, dir.path)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					return
				}
				for _, entry := range entries {
					name := strings.TrimSpace(entry.Name)
					if !entry.IsDir || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || localfs.IsIgnoredDirectoryName(name) {
						continue
					}
					childPath := JoinPath(dir.path, name)
					if code := FolderCode(name); code != "" {
						modified, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(entry.Modified))
						folders = append(folders, WorkFolder{Code: code, Name: name, Path: childPath, Modified: modified})
						continue
					}
					if dir.depth+1 < depth {
						next = append(next, pending{path: childPath, depth: dir.depth + 1})
					}
				}
			}(dir)
		}
		wg.Wait()
		if firstErr != nil {
			return Index{}, firstErr
		}
		sort.Slice(next, func(i, j int) bool { return next[i].path < next[j].path })
		level = next
	}
	sort.Slice(folders, func(i, j int) bool {
		if folders[i].Code != folders[j].Code {
			return folders[i].Code < folders[j].Code
		}
		return folders[i].Path < folders[j].Path
	})
	return Index{Root: root, Folders: folders}, nil
}

// TreeNode is a file or folder below a work folder. Path is the server path.
type TreeNode struct {
	Name     string
	Path     string
	IsDir    bool
	Size     int64
	Sign     string
	Children []TreeNode
}

// Tree lists everything below a work folder, folders before files and each
// group by name.
func Tree(ctx context.Context, lister Lister, folder string) ([]TreeNode, error) {
	count := 0
	return tree(ctx, lister, CleanPath(folder), 1, &count)
}

func tree(ctx context.Context, lister Lister, dir string, depth int, count *int) ([]TreeNode, error) {
	if depth > maxTreeDepth {
		return nil, ErrTooLarge
	}
	entries, err := lister.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	nodes := []TreeNode{}
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
			continue
		}
		*count++
		if *count > maxTreeEntries {
			return nil, ErrTooLarge
		}
		node := TreeNode{Name: name, Path: JoinPath(dir, name), IsDir: entry.IsDir, Size: entry.Size, Sign: entry.Sign}
		if entry.IsDir {
			if node.Children, err = tree(ctx, lister, node.Path, depth+1, count); err != nil {
				return nil, err
			}
		}
		nodes = append(nodes, node)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].IsDir != nodes[j].IsDir {
			return nodes[i].IsDir
		}
		return nodes[i].Name < nodes[j].Name
	})
	return nodes, nil
}

// IndexCache keeps each source's last complete index, so browsing and lookups
// do not list the whole root on every request. Concurrent requests for an
// index share one crawl.
//
// An index younger than TTL is fresh. An older one, up to MaxStale, is still
// answered while a crawl refreshes it in the background, so only a source
// without a usable index waits for a crawl. A failed crawl is remembered for
// FailureBackoff: requests in that time get its error, or the stale index,
// without listing the root again.
type IndexCache struct {
	TTL            time.Duration
	MaxStale       time.Duration
	FailureBackoff time.Duration
	// Timeout bounds one crawl. A crawl sent with the remote request delay
	// takes about a second per directory, so the bound leaves room for a
	// large root.
	Timeout time.Duration

	mu      sync.Mutex
	entries map[int64]*indexState
}

type indexState struct {
	key string
	// index is the last complete index, valid while complete is set.
	index    Index
	builtAt  time.Time
	complete bool
	// build is the crawl in flight, if any.
	build *indexBuild
	// failErr is the last crawl's failure, kept until failedAt plus the
	// backoff or the next complete crawl.
	failErr  error
	failedAt time.Time
}

type indexBuild struct {
	done  chan struct{}
	index Index
	err   error
}

// NewIndexCache returns a cache whose indexes are fresh for ttl.
func NewIndexCache(ttl time.Duration) *IndexCache {
	return &IndexCache{
		TTL:            ttl,
		MaxStale:       time.Hour,
		FailureBackoff: 2 * time.Minute,
		Timeout:        2 * time.Hour,
		entries:        map[int64]*indexState{},
	}
}

// Get returns the source's index under key. key names the settings that
// decide the index, so a changed root or credential never reuses an old one.
func (cache *IndexCache) Get(ctx context.Context, sourceID int64, key string, build func(context.Context) (Index, error)) (Index, error) {
	cache.mu.Lock()
	state := cache.entries[sourceID]
	if state == nil || state.key != key {
		state = &indexState{key: key}
		cache.entries[sourceID] = state
	}
	now := time.Now()
	age := now.Sub(state.builtAt)
	if state.complete && age < cache.TTL {
		index := state.index
		cache.mu.Unlock()
		return index, nil
	}
	backingOff := state.failErr != nil && now.Sub(state.failedAt) < cache.FailureBackoff
	if state.build == nil && !backingOff {
		cache.startBuild(ctx, sourceID, state, build)
	}
	if state.complete && age < cache.MaxStale {
		index := state.index
		cache.mu.Unlock()
		return index, nil
	}
	if inFlight := state.build; inFlight != nil {
		cache.mu.Unlock()
		return cache.wait(ctx, inFlight)
	}
	err := state.failErr
	cache.mu.Unlock()
	return Index{}, fmt.Errorf("list openlist root: %w", err)
}

// startBuild starts a crawl for state; cache.mu is held. The crawl outlives
// the request that started it, since others may wait on it, but never its own
// bound. A crawl whose state was replaced or forgotten records nothing.
func (cache *IndexCache) startBuild(ctx context.Context, sourceID int64, state *indexState, build func(context.Context) (Index, error)) {
	inFlight := &indexBuild{done: make(chan struct{})}
	state.build = inFlight
	buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cache.Timeout)
	go func() {
		defer cancel()
		index, err := build(buildCtx)
		cache.mu.Lock()
		if cache.entries[sourceID] == state {
			state.build = nil
			if err == nil {
				state.index, state.builtAt, state.complete = index, time.Now(), true
				state.failErr = nil
			} else {
				state.failErr, state.failedAt = err, time.Now()
			}
		}
		inFlight.index, inFlight.err = index, err
		cache.mu.Unlock()
		close(inFlight.done)
	}()
}

func (cache *IndexCache) wait(ctx context.Context, inFlight *indexBuild) (Index, error) {
	select {
	case <-inFlight.done:
		if inFlight.err != nil {
			return Index{}, fmt.Errorf("list openlist root: %w", inFlight.err)
		}
		return inFlight.index, nil
	case <-ctx.Done():
		return Index{}, ctx.Err()
	}
}

// Forget drops a source's index and any remembered failure.
func (cache *IndexCache) Forget(sourceID int64) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	delete(cache.entries, sourceID)
}
