package openlist

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
)

func newIndexStore(t *testing.T) (*Store, int64) {
	t.Helper()
	db := storagetest.Open(t)
	result, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('example_openlist', 'Example OpenList', 'openlist', 30, 1, '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	return NewStore(db), id
}

// runAndWait starts a run and waits for it to end.
func runAndWait(t *testing.T, store *Store, source RunSource, request RunRequest) {
	t.Helper()
	if err := store.Start(context.Background(), source, request); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, store, source.SourceID)
}

func waitIdle(t *testing.T, store *Store, sourceID int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for store.Active(sourceID) {
		if time.Now().After(deadline) {
			t.Fatal("the run did not end")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func summaryOf(t *testing.T, store *Store, scope Scope) Summary {
	t.Helper()
	summary, err := store.Summary(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

func lookup(t *testing.T, store *Store, scope Scope, code string) (found, complete bool) {
	t.Helper()
	_, found, complete, err := store.LookupCode(context.Background(), scope, code)
	if err != nil {
		t.Fatal(err)
	}
	return found, complete
}

func TestIndexListsTheRootFirstAndSaysAbsentOnlyWhenComplete(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/Media/ASMR":                         {dir("RJ00000001 First"), dir("Circle A"), dir("#recycle"), file("RJ00000009.txt", 1, "")},
		"/Media/ASMR/Circle A":                {dir("[RJ00000002] Second"), dir("Deeper")},
		"/Media/ASMR/Circle A/Deeper":         {dir("Deepest")},
		"/Media/ASMR/Circle A/Deeper/Deepest": {dir("RJ00000003")},
		"/Media/ASMR/RJ00000001 First":        {dir("RJ00000005 bonus")},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/Media/ASMR/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}

	if summary := summaryOf(t, store, scope); summary.Status != IndexNone {
		t.Fatalf("status before any run = %q, want none", summary.Status)
	}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	if summary := summaryOf(t, store, scope); summary.Status != IndexPartial || summary.Works != 1 || summary.Dirs.Pending != 1 {
		t.Fatalf("after the root = %+v, want one work and one folder pending", summary)
	}
	if found, _ := lookup(t, store, scope, "rj00000001"); !found {
		t.Fatal("a work folder at the root was not found")
	}
	if found, complete := lookup(t, store, scope, "RJ00000002"); found || complete {
		t.Fatalf("a code below an unlisted folder: found %v, complete %v, want undecided", found, complete)
	}

	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	summary := summaryOf(t, store, scope)
	if summary.Status != IndexComplete || summary.Works != 2 || summary.LastCompleteAt == nil {
		t.Fatalf("after continue = %+v, want a complete index of two works", summary)
	}
	if found, _ := lookup(t, store, scope, "RJ00000002"); !found {
		t.Fatal("a work folder one level down was not found")
	}
	for _, code := range []string{"RJ00000003", "RJ00000005", "RJ00000009"} {
		if found, complete := lookup(t, store, scope, code); found || !complete {
			t.Fatalf("%s: found %v, complete %v; want absent from a complete index", code, found, complete)
		}
	}
	if store.Active(id) || fake.refreshes.Load() != 0 {
		t.Fatalf("a background run asked for %d refreshes", fake.refreshes.Load())
	}
}

func TestIndexFailedFolderKeepsTheIndexIncompleteWhileOthersAreListed(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":  {dir("A"), dir("B")},
		"/A": {dir("RJ00000001")},
		"/B": {dir("RJ00000002")},
	}, failPath: "/B"}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}

	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if found, _ := lookup(t, store, scope, "RJ00000001"); !found {
		t.Fatal("a folder listed beside a failed one was dropped")
	}
	if found, complete := lookup(t, store, scope, "RJ00000003"); found || complete {
		t.Fatal("an index with a failed folder said a code is absent")
	}
	root, children, err := store.Dir(context.Background(), scope, "/")
	if err != nil {
		t.Fatal(err)
	}
	if root.Subtree.Failed != 1 || root.Subtree.Works != 1 || len(children) != 2 || children[1].Status != DirFailed ||
		children[1].ErrorKind == nil || *children[1].ErrorKind != ErrorUnavailable || children[0].Subtree.Works != 1 {
		t.Fatalf("root = %+v, children = %+v", root, children)
	}

	fake.mu.Lock()
	fake.failPath = ""
	fake.mu.Unlock()
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete || summary.Works != 2 {
		t.Fatalf("after continuing = %+v, want complete", summary)
	}
}

func TestIndexDropsAMissingFolderOnlyWhenAListingAboveItLacksIt(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":    {dir("A"), dir("B")},
		"/A":   {dir("RJ00000001")},
		"/B":   {dir("RJ00000002"), dir("C")},
		"/B/C": {dir("RJ00000003")},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete || summary.Works != 3 {
		t.Fatalf("before the removal = %+v", summary)
	}

	// The server no longer has the B branch; listing C finds it missing, and
	// so does listing B, so the root's listing settles it.
	fake.set("/", []Entry{dir("A")})
	fake.set("/B", nil)
	fake.set("/B/C", nil)
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/B/C"})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete || summary.Works != 1 || summary.Dirs.Failed != 0 {
		t.Fatalf("after the branch is gone = %+v, want a complete index of one work", summary)
	}
	if _, _, err := store.Dir(context.Background(), scope, "/B"); !errors.Is(err, ErrDirNotIndexed) {
		t.Fatalf("the gone branch: %v, want it out of the index", err)
	}
	if found, complete := lookup(t, store, scope, "RJ00000003"); found || !complete {
		t.Fatalf("a work of the gone branch: found %v, complete %v", found, complete)
	}

	// A folder its parent still lists, such as one whose storage is down,
	// answers missing too; it stays with its works and fails.
	fake.set("/A", nil)
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/A"})
	if found, complete := lookup(t, store, scope, "RJ00000001"); !found || !complete {
		t.Fatalf("a work below a folder its parent still lists: found %v, complete %v", found, complete)
	}
	_, children, err := store.Dir(context.Background(), scope, "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 1 || children[0].Status != DirFailed || children[0].ErrorKind == nil || *children[0].ErrorKind != ErrorNotFound {
		t.Fatalf("children = %+v, want A kept and failed as not found", children)
	}
}

func TestFolderGoneOnlyWhenAListingAboveItLacksIt(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/Media":       {dir("Down"), dir("Empty"), dir("RJ00000001 Kept")},
		"/Media/Empty": {},
	}}
	client := newTestClient(t, fake, Credentials{}, nil)
	for folder, want := range map[string]bool{
		// Its parent lists it, though the folder itself answers missing.
		"/Media/Down/RJ00000003": false,
		"/Media/RJ00000001 Kept": false,
		// Its parent no longer lists it.
		"/Media/RJ00000004 Gone": true,
		// Missing up to an ancestor that lacks the branch.
		"/Media/Lost/Deeper/RJ00000005": true,
		// Its parent lists nothing at all, as a storage whose disk is not
		// mounted does.
		"/Media/Empty/RJ00000007": false,
	} {
		gone, err := FolderGone(context.Background(), client, "/Media", folder)
		if err != nil || gone != want {
			t.Errorf("%s: gone %v, %v; want %v", folder, gone, err, want)
		}
	}
	// Above the root nothing is listed, so a root that answers missing says nothing.
	if gone, err := FolderGone(context.Background(), client, "/Other", "/Other/RJ00000006"); err != nil || gone {
		t.Errorf("below a missing root: gone %v, %v; want false", gone, err)
	}
}

func TestIndexRefreshReplacesAFolderInPlace(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":         {dir("Circle"), dir("Old"), dir("RJ00000001")},
		"/Circle":   {dir("RJ00000002")},
		"/Old":      {dir("RJ00000003")},
		"/Old/Deep": {},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})

	fake.set("/", []Entry{dir("Circle"), dir("New"), dir("RJ00000004")})
	fake.set("/Circle", []Entry{dir("RJ00000005")})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/"})

	for code, want := range map[string]bool{"RJ00000001": false, "RJ00000003": false, "RJ00000004": true, "RJ00000002": true} {
		if found, _ := lookup(t, store, scope, code); found != want {
			t.Fatalf("%s found = %v, want %v", code, found, want)
		}
	}
	_, children, err := store.Dir(context.Background(), scope, "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 2 || children[0].Path != "/Circle" || children[0].Status != DirListed || children[1].Path != "/New" || children[1].Status != DirPending {
		t.Fatalf("children = %+v, want the listed folder kept and the new one pending", children)
	}
	if _, _, err := store.Dir(context.Background(), scope, "/Old"); !errors.Is(err, ErrDirNotIndexed) {
		t.Fatalf("a folder the server no longer lists: err = %v", err)
	}

	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true})
	if found, _ := lookup(t, store, scope, "RJ00000002"); found {
		t.Fatal("a recursive refresh kept a work folder the server no longer lists")
	}
	if summary := summaryOf(t, store, scope); summary.Status != IndexPartial {
		// /New has no listing on the fake server, so it failed.
		t.Fatalf("status = %q", summary.Status)
	}
}

func TestIndexRefreshFallsBackToTheServerCacheWhenRefused(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{"/": {dir("RJ00000001")}}, refuseRefresh: true}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 2}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}

	runAndWait(t, store, source, RunRequest{Kind: RunRebuild})
	state, err := store.State(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != IndexComplete || state.RefreshBypassesServerCache == nil || *state.RefreshBypassesServerCache {
		t.Fatalf("state = %+v, want a complete index read from the server cache", state)
	}
}

func TestIndexRunStopsWhenTheSignInIsRefused(t *testing.T) {
	fake := &fakeServer{username: "reader", password: "synthetic-password", dirs: map[string][]Entry{"/": {}}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 2}
	client := newTestClient(t, fake, Credentials{Username: "reader", Password: "synthetic-wrong"}, nil)

	runAndWait(t, store, RunSource{Scope: scope, Lister: client}, RunRequest{Kind: RunRoot})
	summary := summaryOf(t, store, scope)
	if summary.StopReason == nil || *summary.StopReason != ErrorUnauthorized || summary.Status != IndexNone {
		t.Fatalf("summary = %+v, want a run stopped as unauthorized", summary)
	}
}

func TestIndexKeepsWhatAChangedDepthStillCoversAndDropsAnotherRoot(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":       {dir("A"), dir("RJ00000001")},
		"/A":      {dir("B"), dir("RJ00000002")},
		"/A/B":    {dir("RJ00000003")},
		"/Other":  {dir("RJ00000004")},
		"/A/B/C":  {},
		"/ignore": {},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 2}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete || summary.Works != 2 {
		t.Fatalf("depth 2 = %+v", summary)
	}

	deeper := scope
	deeper.Depth = 3
	if change, err := store.Configure(context.Background(), deeper); err != nil || change != ChangeDepth {
		t.Fatalf("change = %v, err = %v", change, err)
	}
	if summary := summaryOf(t, store, deeper); summary.Status != IndexPartial || summary.Works != 2 {
		t.Fatalf("a deeper index = %+v, want its deepest folders pending and its works kept", summary)
	}
	source.Scope = deeper
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, deeper); summary.Status != IndexComplete || summary.Works != 3 {
		t.Fatalf("depth 3 = %+v", summary)
	}

	if _, err := store.Configure(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	if found, complete := lookup(t, store, scope, "RJ00000003"); found || !complete {
		t.Fatalf("a work below a shallower depth: found %v, complete %v", found, complete)
	}

	other := Scope{SourceID: id, Key: "scope-b", Root: "/Other", Depth: 2}
	if change, err := store.Configure(context.Background(), other); err != nil || change != ChangeScope {
		t.Fatalf("change = %v, err = %v", change, err)
	}
	if summary := summaryOf(t, store, other); summary.Status != IndexNone || summary.Works != 0 {
		t.Fatalf("another root = %+v, want an empty index", summary)
	}
	if found, complete := lookup(t, store, scope, "RJ00000001"); found || complete {
		t.Fatal("rows read under another root answered a lookup")
	}
}

func TestIndexReportsAWaitingSourceChangeOnceWhenComplete(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{"/": {dir("A")}, "/A": {dir("RJ00000001")}}}
	store, id := newIndexStore(t)
	var mu sync.Mutex
	reported := []string{}
	store.OnComplete = func(_ context.Context, sourceID int64, reason string) {
		mu.Lock()
		defer mu.Unlock()
		reported = append(reported, reason)
	}
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	if _, err := store.Configure(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	if err := store.AwaitComplete(context.Background(), scope, "source_created"); err != nil {
		t.Fatal(err)
	}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	runAndWait(t, store, source, RunRequest{Kind: RunRebuild})
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(reported, ",") != "source_created" {
		t.Fatalf("reported = %v, want the change once, after the index became complete", reported)
	}
}

func TestIndexStopKeepsWhatARunWrote(t *testing.T) {
	lister := &blockingLister{blocked: make(chan struct{}), entries: map[string][]Entry{"/": {dir("A"), dir("B")}, "/A": {dir("RJ00000001")}}, block: "/B"}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: lister}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	if err := store.Start(context.Background(), source, RunRequest{Kind: RunContinue}); err != nil {
		t.Fatal(err)
	}
	if err := store.Start(context.Background(), source, RunRequest{Kind: RunContinue}); !errors.Is(err, ErrRunActive) {
		t.Fatalf("a second run: err = %v, want ErrRunActive", err)
	}
	<-lister.blocked
	store.Stop(id, 5*time.Second)
	summary := summaryOf(t, store, scope)
	if summary.Running || summary.StopReason == nil || *summary.StopReason != StopCanceled || summary.Works != 1 || summary.Dirs.Pending != 1 {
		t.Fatalf("after stop = %+v, want the listed folder kept and the other pending", summary)
	}
}

// blockingLister lists from a map and blocks on one folder until its context
// ends.
type blockingLister struct {
	entries map[string][]Entry
	block   string
	blocked chan struct{}
	once    sync.Once
}

func (lister *blockingLister) List(ctx context.Context, dir string) ([]Entry, error) {
	if dir == lister.block {
		lister.once.Do(func() { close(lister.blocked) })
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return lister.entries[dir], nil
}

func (lister *blockingLister) ListRefreshed(ctx context.Context, dir string) ([]Entry, bool, error) {
	entries, err := lister.List(ctx, dir)
	return entries, true, err
}

func TestIndexRefreshIsNotCompleteUntilItListsItsWholeSubtree(t *testing.T) {
	entries := map[string][]Entry{"/": {dir("A"), dir("B")}, "/A": {dir("RJ00000001")}, "/B": {dir("RJ00000002")}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	runAndWait(t, store, RunSource{Scope: scope, Lister: &blockingLister{entries: entries}}, RunRequest{Kind: RunRebuild})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete {
		t.Fatalf("before the move = %+v", summary)
	}
	completeAt := *summaryOf(t, store, scope).LastCompleteAt

	// The work folder moves from A to B. A refresh lists A, which no longer
	// holds it, before B; while it waits on B, and after it is stopped there,
	// the index holds the work in neither folder and must not call it absent.
	moved := &blockingLister{blocked: make(chan struct{}), block: "/B", entries: map[string][]Entry{
		"/": {dir("A"), dir("B")}, "/A": {dir("RJ00000003")}, "/B": {dir("RJ00000002"), dir("RJ00000001")},
	}}
	source := RunSource{Scope: scope, Lister: moved}
	if err := store.Start(context.Background(), source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true}); err != nil {
		t.Fatal(err)
	}
	<-moved.blocked
	if found, complete := lookup(t, store, scope, "RJ00000001"); found || complete {
		t.Fatalf("during the refresh: found %v, complete %v; want undecided", found, complete)
	}
	store.Stop(id, 5*time.Second)
	summary := summaryOf(t, store, scope)
	if summary.Status != IndexPartial || summary.LastCompleteAt == nil || *summary.LastCompleteAt != completeAt {
		t.Fatalf("after a stopped refresh = %+v, want partial and the last complete listing kept", summary)
	}
	if found, complete := lookup(t, store, scope, "RJ00000001"); found || complete {
		t.Fatalf("after a stopped refresh: found %v, complete %v; want undecided", found, complete)
	}

	moved.block = ""
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if found, complete := lookup(t, store, scope, "RJ00000001"); !found || !complete {
		t.Fatalf("once B is listed: found %v, complete %v", found, complete)
	}
}

func TestIndexKeepsTheWorksOfAFolderThatSuddenlyListsEmpty(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":  {dir("A"), dir("RJ00000001")},
		"/A": {dir("RJ00000002")},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	runAndWait(t, store, source, RunRequest{Kind: RunRebuild})

	// The storage's disk is no longer mounted: OpenList lists its folders
	// as empty. The source is switched off and on, which lists its root again.
	fake.set("/", []Entry{})
	fake.set("/A", []Entry{})
	if err := store.MarkRootPending(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/A", Recursive: true})
	for _, code := range []string{"RJ00000001", "RJ00000002"} {
		if found, _ := lookup(t, store, scope, code); !found {
			t.Fatalf("%s left the index on an empty listing", code)
		}
	}
	if found, complete := lookup(t, store, scope, "RJ00000003"); found || complete {
		t.Fatalf("another code: found %v, complete %v; want undecided", found, complete)
	}
	root, children, err := store.Dir(context.Background(), scope, "/")
	if err != nil {
		t.Fatal(err)
	}
	if root.Status != DirFailed || root.ErrorKind == nil || *root.ErrorKind != ErrorUnavailable || len(children) != 1 || children[0].Status != DirFailed {
		t.Fatalf("root = %+v, children = %+v; want both failed as unavailable", root, children)
	}

	// A folder whose works were really removed is settled by refreshing it
	// alone.
	fake.set("/", []Entry{dir("A"), dir("RJ00000001")})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/"})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/A", AcceptEmpty: true})
	if found, complete := lookup(t, store, scope, "RJ00000002"); found || !complete {
		t.Fatalf("a work of a folder refreshed as empty: found %v, complete %v", found, complete)
	}

	// A new root that lists nothing does not make a complete index either.
	other := Scope{SourceID: id, Key: "scope-b", Root: "/A", Depth: 3}
	if _, err := store.Configure(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	runAndWait(t, store, RunSource{Scope: other, Lister: source.Lister}, RunRequest{Kind: RunRoot})
	if found, complete := lookup(t, store, other, "RJ00000002"); found || complete {
		t.Fatalf("below an empty new root: found %v, complete %v; want undecided", found, complete)
	}
}

func TestIndexRunNeverAppliesSettingsItWasNotSavedWith(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{"/": {dir("A")}, "/A": {dir("B")}, "/A/B": {dir("RJ00000001")}}}
	store, id := newIndexStore(t)
	stale := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 2}
	saved := stale
	saved.Depth = 3
	if _, err := store.Configure(context.Background(), saved); err != nil {
		t.Fatal(err)
	}
	client := newTestClient(t, fake, Credentials{}, nil)
	runAndWait(t, store, RunSource{Scope: saved, Lister: client}, RunRequest{Kind: RunRebuild})

	// A caller that read the source before its depth was saved asks for a
	// refresh: the newer depth, and the work folder only it reaches, stay.
	if err := store.Start(context.Background(), RunSource{Scope: stale, Lister: client}, RunRequest{Kind: RunRefresh, Path: "/"}); !errors.Is(err, ErrSettingsChanged) {
		t.Fatalf("a run under the old depth: err = %v, want ErrSettingsChanged", err)
	}
	other := saved
	other.Key = "scope-old"
	if err := store.Start(context.Background(), RunSource{Scope: other, Lister: client}, RunRequest{Kind: RunRoot}); !errors.Is(err, ErrSettingsChanged) {
		t.Fatalf("a run under an old address: err = %v, want ErrSettingsChanged", err)
	}
	state, err := store.State(context.Background(), saved)
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != IndexComplete || state.Works != 1 {
		t.Fatalf("state = %+v, want the index at the saved depth kept", state)
	}
}

func TestIndexKeepsNamesAsTheServerGivesThem(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":        {dir("Circle "), dir(" RJ00000001")},
		"/Circle ": {dir("RJ00000002 ")},
		"/Circle":  {dir("RJ00000003")},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	runAndWait(t, store, RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}, RunRequest{Kind: RunRebuild})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete || summary.Works != 2 {
		t.Fatalf("summary = %+v, want a complete index of two works", summary)
	}
	folder, found, _, err := store.LookupCode(context.Background(), scope, "RJ00000002")
	if err != nil || !found || folder.Path != "/Circle /RJ00000002 " {
		t.Fatalf("folder = %+v, found %v, err %v", folder, found, err)
	}
}

func TestIndexListsARootMarkedPendingOnceTheActiveRunEnds(t *testing.T) {
	entries := map[string][]Entry{"/": {dir("A"), dir("B")}, "/A": {dir("RJ00000001")}, "/B": {dir("RJ00000002")}}
	store, id := newIndexStore(t)
	reported := make(chan string, 2)
	store.OnComplete = func(_ context.Context, _ int64, reason string) { reported <- reason }
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	runAndWait(t, store, RunSource{Scope: scope, Lister: &blockingLister{entries: entries}}, RunRequest{Kind: RunRoot})

	// A continue is past the root and waits on B when the source is switched
	// on again: its root is marked pending and its check waits for the
	// root's next listing.
	gated := &gatedLister{entries: entries, gate: "/B", blocked: make(chan struct{}), release: make(chan struct{})}
	source := RunSource{Scope: scope, Lister: gated}
	if err := store.Start(context.Background(), source, RunRequest{Kind: RunContinue}); err != nil {
		t.Fatal(err)
	}
	<-gated.blocked
	if err := store.MarkRootPending(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	if err := store.ListRootSoon(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	if err := store.AwaitComplete(context.Background(), scope, "source_enabled"); err != nil {
		t.Fatal(err)
	}
	close(gated.release)
	select {
	case reason := <-reported:
		if reason != "source_enabled" {
			t.Fatalf("reported %q", reason)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the waiting source change was never reported")
	}
	waitIdle(t, store, id)
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete {
		t.Fatalf("summary = %+v", summary)
	}
}

// gatedLister lists from a map and holds one folder's listing until release
// is closed.
type gatedLister struct {
	entries map[string][]Entry
	gate    string
	blocked chan struct{}
	release chan struct{}
	once    sync.Once
}

func (lister *gatedLister) List(ctx context.Context, dir string) ([]Entry, error) {
	if dir == lister.gate {
		lister.once.Do(func() { close(lister.blocked) })
		select {
		case <-lister.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return lister.entries[dir], nil
}

func (lister *gatedLister) ListRefreshed(ctx context.Context, dir string) ([]Entry, bool, error) {
	entries, err := lister.List(ctx, dir)
	return entries, true, err
}

func TestIndexMarksOnlyTheCodesARunFoundNewToTheIndex(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":       {dir("Circle"), dir("RJ00000001")},
		"/Circle": {dir("RJ00000002"), dir("RJ00000001 Copy")},
	}}
	store, id := newIndexStore(t)
	ended := make(chan struct{}, 8)
	store.OnAdded = func(_ context.Context, scope Scope) {
		if scope.SourceID != id {
			t.Errorf("reported for source %d", scope.SourceID)
		}
		ended <- struct{}{}
	}
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	added := func(want ...string) {
		t.Helper()
		query, args, found, err := store.AddedCodes(context.Background(), scope)
		if err != nil || !found {
			t.Fatalf("AddedCodes() found %v, err %v", found, err)
		}
		got := map[string]bool{}
		if err := store.collectCodes(context.Background(), query, args, got); err != nil {
			t.Fatal(err)
		}
		codes := slices.Sorted(maps.Keys(got))
		if strings.Join(codes, ",") != strings.Join(want, ",") {
			t.Fatalf("added codes = %v, want %v", codes, want)
		}
	}
	// A run reports after it reads as ended, so reports are waited for; they
	// come in order, so a report a run should not have made shows up as one
	// too many at a later check.
	seen := 0
	reported := func(want int) {
		t.Helper()
		for ; seen < want; seen++ {
			select {
			case <-ended:
			case <-time.After(10 * time.Second):
				t.Fatalf("OnAdded called %d times, want %d", seen, want)
			}
		}
		select {
		case <-ended:
			t.Fatalf("OnAdded called more than %d times", want)
		default:
		}
	}
	// The runs that build the index mark nothing and report nothing: what
	// they find is the index being built.
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	added()
	reported(0)

	// Once the index is complete, a refresh marks only the codes it never
	// held: not a second folder of a code it holds, and not a moved folder.
	fake.set("/Circle", []Entry{dir("RJ00000002"), dir("RJ00000001 Copy"), dir("RJ00000003")})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true})
	added("RJ00000003")
	fake.set("/", []Entry{dir("Circle")})
	fake.set("/Circle", []Entry{dir("RJ00000002"), dir("RJ00000001 Copy"), dir("RJ00000003"), dir("RJ00000001")})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true})
	added("RJ00000003")
	// Every run of the complete index reports, whether or not it added a
	// code, so an automatic fill a restart dropped starts again.
	reported(2)

	// Turning the automatic card fill on forgets the marks; later additions
	// are marked again.
	if err := ClearAdded(context.Background(), store.db, id); err != nil {
		t.Fatal(err)
	}
	added()
	fake.set("/", []Entry{dir("Circle"), dir("RJ00000004")})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/"})
	added("RJ00000004")
	reported(3)
}

func TestIndexMarksNothingADeeperDepthFindsOnlyLaterAdditions(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":              {dir("Circle"), dir("RJ00000001")},
		"/Circle":        {dir("Series")},
		"/Circle/Series": {dir("RJ00000002")},
	}}
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 2}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	added := func(want ...string) {
		t.Helper()
		query, args, found, err := store.AddedCodes(context.Background(), source.Scope)
		if err != nil || !found {
			t.Fatalf("AddedCodes() found %v, err %v", found, err)
		}
		got := map[string]bool{}
		if err := store.collectCodes(context.Background(), query, args, got); err != nil {
			t.Fatal(err)
		}
		if codes := slices.Sorted(maps.Keys(got)); strings.Join(codes, ",") != strings.Join(want, ",") {
			t.Fatalf("added codes = %v, want %v", codes, want)
		}
	}
	configure := func(depth int) {
		t.Helper()
		source.Depth = depth
		if change, err := store.Configure(context.Background(), source.Scope); err != nil || change != ChangeDepth {
			t.Fatalf("change = %v, err = %v", change, err)
		}
	}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, source.Scope); summary.Status != IndexComplete || summary.Works != 1 {
		t.Fatalf("depth 2 = %+v", summary)
	}

	// The works a deeper depth reaches were on the server all along: the
	// run that lists them builds the index and marks none of them added.
	configure(3)
	if summary := summaryOf(t, store, source.Scope); summary.Status != IndexPartial || summary.LastCompleteAt != nil {
		t.Fatalf("a deeper index = %+v, want it partial and not complete since", summary)
	}
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, source.Scope); summary.Status != IndexComplete || summary.Works != 2 {
		t.Fatalf("depth 3 = %+v", summary)
	}
	added()

	// Once complete at the new depth, a work that appears is marked again.
	fake.set("/Circle/Series", []Entry{dir("RJ00000002"), dir("RJ00000003")})
	runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true})
	added("RJ00000003")

	// Lowering the depth and raising it back marks nothing either.
	configure(2)
	configure(3)
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, source.Scope); summary.Status != IndexComplete || summary.Works != 3 {
		t.Fatalf("depth 3 again = %+v", summary)
	}
	added()
}

// A refresh tells the folders it still has to list from those it listed by
// time, so one that starts no later than the last listing, as after the
// server's clock was set back, must still list them all.
func TestIndexRefreshListsEveryFolderWhenTheClockDidNotAdvance(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for name, start := range map[string]time.Time{"same instant": now, "set back": now.Add(-time.Hour)} {
		t.Run(name, func(t *testing.T) {
			store, id := newIndexStore(t)
			clock := now
			store.now = func() time.Time { return clock }
			scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 3}
			lister := &blockingLister{entries: map[string][]Entry{"/": {dir("A")}, "/A": {dir("RJ00000001")}}}
			source := RunSource{Scope: scope, Lister: lister}
			runAndWait(t, store, source, RunRequest{Kind: RunRebuild})

			clock = start
			lister.entries = map[string][]Entry{"/": {dir("A")}, "/A": {dir("RJ00000001"), dir("RJ00000002")}}
			runAndWait(t, store, source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true})
			if summary := summaryOf(t, store, scope); summary.Status != IndexComplete {
				t.Fatalf("after the refresh = %+v, want complete", summary)
			}
			if found, _ := lookup(t, store, scope, "RJ00000002"); !found {
				t.Fatal("the refresh skipped a folder listed before it")
			}
		})
	}
}
