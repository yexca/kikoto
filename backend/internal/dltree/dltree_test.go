package dltree

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
)

type fakeEntry struct {
	title   string
	changed int64
	deleted bool
}

// fakeIndex serves a synthetic work index two entries per page, so every
// listing in these tests spans pages.
type fakeIndex struct {
	mu       sync.Mutex
	revision int64
	entries  map[string]fakeEntry
	token    string
	// pruneBelow answers since_expired for a since below it.
	pruneBelow int64
	// moveOnPage moves the revision once when this page index is asked for.
	moveOnPage atomic.Int32
	failing    atomic.Bool
	sinceAsked atomic.Int32
}

func (fake *fakeIndex) handler() http.Handler {
	mux := http.NewServeMux()
	fail := func(w http.ResponseWriter, status int, code string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": "synthetic"}})
	}
	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if fake.failing.Load() {
				fail(w, http.StatusServiceUnavailable, "unavailable")
				return
			}
			if fake.token != "" && r.Header.Get("Authorization") != "Bearer "+fake.token {
				fail(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			next(w, r)
		}
	}
	mux.HandleFunc("GET /index/work-index/v1/health", guard(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"api": "work-index", "version": 1, "revision": fake.revision, "entryCount": len(fake.entries)})
	}))
	mux.HandleFunc("GET /index/work-index/v1/entries", guard(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var since *int64
		if raw := query.Get("since"); raw != "" {
			value, _ := strconv.ParseInt(raw, 10, 64)
			since = &value
			fake.sinceAsked.Add(1)
			if value < fake.pruneBelow || value > fake.revision {
				fail(w, http.StatusGone, "since_expired")
				return
			}
		}
		offset := 0
		if cursor := query.Get("cursor"); cursor != "" {
			revision, at, _ := strings.Cut(cursor, ":")
			if revision != strconv.FormatInt(fake.revision, 10) {
				fail(w, http.StatusConflict, "revision_changed")
				return
			}
			offset, _ = strconv.Atoi(at)
		}
		if page := fake.moveOnPage.Load(); page > 0 && offset/2 == int(page) {
			fake.moveOnPage.Store(0)
			fake.revision++
			fail(w, http.StatusConflict, "revision_changed")
			return
		}
		codes := []string{}
		for code, entry := range fake.entries {
			if since == nil && !entry.deleted || since != nil && entry.changed > *since {
				codes = append(codes, code)
			}
		}
		sort.Strings(codes)
		end := min(offset+2, len(codes))
		page := []map[string]any{}
		for _, code := range codes[offset:end] {
			entry := fake.entries[code]
			page = append(page, map[string]any{"code": code, "title": entry.title, "changedRevision": entry.changed, "deleted": entry.deleted, "sizeBytes": 100})
		}
		var next any
		if end < len(codes) {
			next = strconv.FormatInt(fake.revision, 10) + ":" + strconv.Itoa(end)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"revision": fake.revision, "entries": page, "nextCursor": next})
	}))
	mux.HandleFunc("POST /index/work-index/v1/lookup", guard(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Codes []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		found, missing := []map[string]any{}, []string{}
		for _, code := range body.Codes {
			if entry, ok := fake.entries[strings.ToUpper(code)]; ok && !entry.deleted {
				found = append(found, map[string]any{"code": code, "title": entry.title, "changedRevision": entry.changed})
			} else {
				missing = append(missing, code)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"revision": fake.revision, "found": found, "missing": missing})
	}))
	return mux
}

func (fake *fakeIndex) change(revision int64, edit func(entries map[string]fakeEntry)) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.revision = revision
	edit(fake.entries)
}

func newFakeIndex(t *testing.T, token string) (*fakeIndex, *Client) {
	t.Helper()
	fake := &fakeIndex{revision: 3, token: token, entries: map[string]fakeEntry{
		"RJ00000001": {title: "First", changed: 1},
		"rj00000002": {title: "Second", changed: 2},
		"RJ00000003": {title: "Third", changed: 3},
		"d_000001":   {title: "Not a catalog code", changed: 3},
		"RJ00000009": {title: "Gone", changed: 2, deleted: true},
	}}
	server := httptest.NewServer(fake.handler())
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL+"/index/", server.Client(), token)
	if err != nil {
		t.Fatal(err)
	}
	return fake, client
}

func newTestStore(t *testing.T) (*Store, *sqlutil.DB, int64) {
	t.Helper()
	db := storagetest.Open(t)
	result, err := db.Exec(`INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES ('example_index', 'Example Index', 'dltree', 30, 1, '{}')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	return NewStore(db), db, id
}

func listedCodes(t *testing.T, store *Store, codes ...string) string {
	t.Helper()
	listings, err := store.Listed(context.Background(), codes)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, listing := range listings {
		got = append(got, listing.Code)
	}
	return strings.Join(got, ",")
}

var allCodes = []string{"RJ00000001", "RJ00000002", "RJ00000003", "RJ00000004", "RJ00000009"}

func TestSyncMirrorsTheSnapshotThenAppliesChangesAndTombstones(t *testing.T) {
	fake, client := newFakeIndex(t, "synthetic-token")
	store, _, sourceID := newTestStore(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	result, err := store.Sync(context.Background(), sourceID, client, now)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Snapshot || result.State.EntryCount != 3 || result.State.SkippedCount != 1 || *result.State.Revision != 3 {
		t.Fatalf("first sync = %+v, state = %+v", result, result.State)
	}
	if got := listedCodes(t, store, allCodes...); got != "RJ00000001,RJ00000002,RJ00000003" {
		t.Fatalf("listed after snapshot = %s", got)
	}

	fake.change(5, func(entries map[string]fakeEntry) {
		entries["RJ00000001"] = fakeEntry{title: "First", changed: 4, deleted: true}
		entries["RJ00000004"] = fakeEntry{title: "Fourth", changed: 5}
	})
	result, err = store.Sync(context.Background(), sourceID, client, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if result.Snapshot || result.State.EntryCount != 3 || fake.sinceAsked.Load() == 0 {
		t.Fatalf("change sync = %+v, state = %+v", result, result.State)
	}
	if got := listedCodes(t, store, allCodes...); got != "RJ00000002,RJ00000003,RJ00000004" {
		t.Fatalf("listed after changes = %s", got)
	}

	result, err = store.Sync(context.Background(), sourceID, client, now.Add(2*time.Hour))
	if err != nil || !result.Unchanged {
		t.Fatalf("sync at the same revision = %+v, %v", result, err)
	}
}

func TestFailedSyncKeepsTheLastCompleteMirror(t *testing.T) {
	fake, client := newFakeIndex(t, "")
	store, _, sourceID := newTestStore(t)
	if _, err := store.Sync(context.Background(), sourceID, client, time.Now()); err != nil {
		t.Fatal(err)
	}
	fake.change(4, func(entries map[string]fakeEntry) { entries["RJ00000004"] = fakeEntry{changed: 4} })
	fake.failing.Store(true)

	if _, err := store.Sync(context.Background(), sourceID, client, time.Now()); err == nil {
		t.Fatal("a sync against an unavailable server succeeded")
	}
	state, err := store.State(context.Background(), sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if state.LastStatus != StatusUnavailable || *state.Revision != 3 || state.EntryCount != 3 {
		t.Fatalf("state = %+v", state)
	}
	if got := listedCodes(t, store, allCodes...); got != "RJ00000001,RJ00000002,RJ00000003" {
		t.Fatalf("listed after a failed sync = %s", got)
	}
}

// stalledReader never answers before its context ends.
type stalledReader struct{}

func (stalledReader) Health(ctx context.Context) (Health, error) {
	<-ctx.Done()
	return Health{}, ctx.Err()
}

func (stalledReader) Entries(ctx context.Context, _ *int64, _ string) (Page, error) {
	<-ctx.Done()
	return Page{}, ctx.Err()
}

func TestSyncThatRunsOutOfTimeIsRecordedButACancelledOneIsNot(t *testing.T) {
	store, _, sourceID := newTestStore(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Sync(cancelled, sourceID, stalledReader{}, time.Now()); err == nil {
		t.Fatal("a cancelled sync succeeded")
	}
	if state, err := store.State(context.Background(), sourceID); err != nil || state.LastAttemptAt != nil {
		t.Fatalf("a cancelled sync was recorded: %+v, %v", state, err)
	}

	timed, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if _, err := store.Sync(timed, sourceID, stalledReader{}, time.Now()); err == nil {
		t.Fatal("a sync that ran out of time succeeded")
	}
	state, err := store.State(context.Background(), sourceID)
	if err != nil || state.LastAttemptAt == nil || state.LastStatus != StatusUnavailable {
		t.Fatalf("state = %+v, %v, want the attempt recorded as unavailable", state, err)
	}
}

// enteringReader stalls like stalledReader and says when a sync asked it.
type enteringReader struct {
	stalledReader
	entered chan struct{}
}

func (reader enteringReader) Health(ctx context.Context) (Health, error) {
	close(reader.entered)
	return reader.stalledReader.Health(ctx)
}

func TestStateReportsASyncThatIsStartedOrRunning(t *testing.T) {
	store, _, sourceID := newTestStore(t)
	syncing := func() bool {
		t.Helper()
		state, err := store.State(context.Background(), sourceID)
		if err != nil {
			t.Fatal(err)
		}
		return state.Syncing
	}

	// A sync scheduled in the background reads as syncing before it runs.
	done := store.BeginSync(sourceID)
	if !syncing() {
		t.Fatal("a started sync is not reported")
	}
	done()
	if syncing() {
		t.Fatal("a finished sync is still reported")
	}

	reader := enteringReader{entered: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_, _ = store.Sync(ctx, sourceID, reader, time.Now())
	}()
	<-reader.entered
	if !syncing() {
		t.Fatal("a running sync is not reported")
	}
	cancel()
	<-finished
	if syncing() {
		t.Fatal("an ended sync is still reported")
	}
}

func TestSyncTakesASnapshotWhenChangesCannotBeAnswered(t *testing.T) {
	fake, client := newFakeIndex(t, "")
	store, _, sourceID := newTestStore(t)
	if _, err := store.Sync(context.Background(), sourceID, client, time.Now()); err != nil {
		t.Fatal(err)
	}
	// The server dropped the tombstone for RJ00000001 along with its history.
	fake.change(6, func(entries map[string]fakeEntry) { delete(entries, "RJ00000001") })
	fake.pruneBelow = 5

	result, err := store.Sync(context.Background(), sourceID, client, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Snapshot || listedCodes(t, store, allCodes...) != "RJ00000002,RJ00000003" {
		t.Fatalf("result = %+v, listed = %s", result, listedCodes(t, store, allCodes...))
	}
}

// onePageReader answers a whole snapshot in one page and no change listing.
type onePageReader struct {
	revision int64
	codes    []string
}

func (reader onePageReader) Health(context.Context) (Health, error) {
	return Health{Revision: reader.revision, EntryCount: int64(len(reader.codes))}, nil
}

func (reader onePageReader) Entries(_ context.Context, since *int64, _ string) (Page, error) {
	if since != nil {
		return Page{}, &APIError{Status: http.StatusGone, Code: "since_expired"}
	}
	entries := make([]Entry, 0, len(reader.codes))
	for _, code := range reader.codes {
		entries = append(entries, Entry{Code: code, ChangedRevision: reader.revision})
	}
	return Page{Revision: reader.revision, Entries: entries}, nil
}

func TestSnapshotLargerThanOneWriteBatchReplacesTheWholeMirror(t *testing.T) {
	store, _, sourceID := newTestStore(t)
	codes := func(from, count int) []string {
		out := make([]string, 0, count)
		for i := from; i < from+count; i++ {
			out = append(out, "RJ"+strconv.FormatInt(int64(10000000+i), 10))
		}
		return out
	}
	count := 2*applyBatchSize + 1
	if _, err := store.Sync(context.Background(), sourceID, onePageReader{revision: 1, codes: codes(0, count)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A later snapshot shifted by one batch: the first batch's codes are gone.
	result, err := store.Sync(context.Background(), sourceID, onePageReader{revision: 2, codes: codes(applyBatchSize, count)}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.State.EntryCount != int64(count) || *result.State.Revision != 2 {
		t.Fatalf("state = %+v", result.State)
	}
	edges := []string{"RJ10000000", "RJ" + strconv.Itoa(10000000+applyBatchSize-1), "RJ" + strconv.Itoa(10000000+applyBatchSize),
		"RJ" + strconv.Itoa(10000000+applyBatchSize+count-1)}
	want := edges[2] + "," + edges[3]
	if got := listedCodes(t, store, edges...); got != want {
		t.Fatalf("listed = %s, want %s", got, want)
	}
}

// restartedReader is a server whose history started again below the stored
// revision and that answers any since with its own empty change listing.
type restartedReader struct{ onePageReader }

func (reader restartedReader) Entries(ctx context.Context, since *int64, cursor string) (Page, error) {
	if since != nil {
		return Page{Revision: reader.revision}, nil
	}
	return reader.onePageReader.Entries(ctx, since, cursor)
}

func TestSyncTakesASnapshotWhenTheServerRevisionFellBelowTheStoredOne(t *testing.T) {
	store, _, sourceID := newTestStore(t)
	if _, err := store.Sync(context.Background(), sourceID, onePageReader{revision: 50, codes: []string{"RJ00000001", "RJ00000002"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	result, err := store.Sync(context.Background(), sourceID, restartedReader{onePageReader{revision: 2, codes: []string{"RJ00000003"}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Snapshot || *result.State.Revision != 2 || listedCodes(t, store, allCodes...) != "RJ00000003" {
		t.Fatalf("result = %+v, listed = %s; want a snapshot of the restarted server", result, listedCodes(t, store, allCodes...))
	}
}

func TestALookupDoesNotWaitForASyncReadingItsListing(t *testing.T) {
	store, _, sourceID := newTestStore(t)
	reader := enteringReader{entered: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_, _ = store.Sync(ctx, sourceID, reader, time.Now())
	}()
	defer func() {
		cancel()
		<-finished
	}()
	<-reader.entered

	lookupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	applied := make(chan error, 1)
	go func() {
		applied <- store.ApplyLookup(lookupCtx, sourceID, LookupResult{Found: []Entry{{Code: "RJ00000001", ChangedRevision: 1}}}, time.Now())
	}()
	select {
	case err := <-applied:
		if err != nil {
			t.Fatal(err)
		}
	case <-lookupCtx.Done():
		t.Fatal("a lookup waited for a sync that was still reading")
	}
	if got := listedCodes(t, store, allCodes...); got != "RJ00000001" {
		t.Fatalf("listed after the lookup = %s", got)
	}
}

func TestSyncStartsTheListingAgainWhenTheRevisionMoves(t *testing.T) {
	fake, client := newFakeIndex(t, "")
	store, _, sourceID := newTestStore(t)
	fake.moveOnPage.Store(1)

	result, err := store.Sync(context.Background(), sourceID, client, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Revision != 4 || result.State.EntryCount != 3 {
		t.Fatalf("result = %+v", result)
	}
}

func TestApplyLookupUpdatesOnlyTheAskedCodes(t *testing.T) {
	fake, client := newFakeIndex(t, "")
	store, db, sourceID := newTestStore(t)
	if _, err := store.Sync(context.Background(), sourceID, client, time.Now()); err != nil {
		t.Fatal(err)
	}
	fake.change(7, func(entries map[string]fakeEntry) {
		delete(entries, "RJ00000003")
		entries["RJ00000004"] = fakeEntry{title: "Fourth", changed: 7}
	})

	result, err := client.Lookup(context.Background(), []string{"RJ00000003", "rj00000004"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyLookup(context.Background(), sourceID, result, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := listedCodes(t, store, allCodes...); got != "RJ00000001,RJ00000002,RJ00000004" {
		t.Fatalf("listed after lookup = %s", got)
	}
	state, _ := store.State(context.Background(), sourceID)
	if *state.Revision != 3 || state.EntryCount != 3 {
		t.Fatalf("a lookup moved the sync state: %+v", state)
	}
	if _, err := db.Exec(`UPDATE file_source SET enabled = 0 WHERE id = ?`, sourceID); err != nil {
		t.Fatal(err)
	}
	if got := listedCodes(t, store, allCodes...); got != "" {
		t.Fatalf("a disabled source still lists %s", got)
	}
}

func TestAnAddressPastedWithTheAPIPathNamesTheServer(t *testing.T) {
	fake, _ := newFakeIndex(t, "")
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	client, err := NewClient(server.URL+"/index/work-index/v1/", server.Client(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Health(context.Background()); err != nil {
		t.Fatalf("health through the pasted API path: %v", err)
	}
	for input, want := range map[string]string{
		"http://index.example.invalid:8080/work-index/v1":        "http://index.example.invalid:8080",
		"http://index.example.invalid:8080/index/Work-Index/v1/": "http://index.example.invalid:8080/index",
		// An address without the path is kept exactly, so saving a source
		// unchanged does not count as a new address and clear its mirror.
		"http://index.example.invalid:8080/":      "http://index.example.invalid:8080/",
		"http://index.example.invalid:8080/index": "http://index.example.invalid:8080/index",
	} {
		if got := NormalizeAddress(input); got != want {
			t.Errorf("NormalizeAddress(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestClientRefusesRedirectsUnknownAPIsAndAMissingToken(t *testing.T) {
	var followed atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer other.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer redirecting.Close()
	client, err := NewClient(redirecting.URL, redirecting.Client(), "synthetic-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Health(context.Background()); !errors.Is(err, ErrRedirect) || followed.Load() {
		t.Fatalf("redirect: err = %v, followed = %v", err, followed.Load())
	}

	other2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"api":"something-else","version":1,"revision":1}`))
	}))
	defer other2.Close()
	client, _ = NewClient(other2.URL, other2.Client(), "")
	if _, err := client.Health(context.Background()); !errors.Is(err, ErrUnsupportedAPI) {
		t.Fatalf("unknown API: err = %v", err)
	}

	// A web page, or a server with no health resource, does not serve the
	// contract either; the sync records it as unsupported, not unavailable.
	for name, handler := range map[string]http.HandlerFunc{
		"web page": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<!doctype html><title>Synthetic</title>"))
		},
		"no health resource": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found"}}`))
		},
	} {
		server := httptest.NewServer(handler)
		client, _ = NewClient(server.URL, server.Client(), "")
		store, _, sourceID := newTestStore(t)
		if _, err := store.Sync(context.Background(), sourceID, client, time.Now()); !errors.Is(err, ErrUnsupportedAPI) {
			t.Fatalf("%s: err = %v", name, err)
		}
		if state, _ := store.State(context.Background(), sourceID); state.LastStatus != StatusUnsupported {
			t.Fatalf("%s: state = %+v", name, state)
		}
		server.Close()
	}

	_, wrongToken := newFakeIndex(t, "synthetic-token")
	wrongToken.token = "synthetic-wrong"
	store, _, sourceID := newTestStore(t)
	if _, err := store.Sync(context.Background(), sourceID, wrongToken, time.Now()); err == nil {
		t.Fatal("a refused token synced")
	}
	if state, _ := store.State(context.Background(), sourceID); state.LastStatus != StatusUnauthorized || state.Revision != nil {
		t.Fatalf("state = %+v", state)
	}

	withCredentials := url.URL{Scheme: "https", Host: "example.invalid", User: url.UserPassword("synthetic-user", "synthetic-password")}
	if _, err := NewClient(withCredentials.String(), http.DefaultClient, ""); err == nil {
		t.Fatal("an address with embedded credentials was accepted")
	}
}

// gatedReader holds a sync at its health probe until release is closed.
type gatedReader struct {
	Reader
	entered chan struct{}
	release chan struct{}
}

func (reader gatedReader) Health(ctx context.Context) (Health, error) {
	close(reader.entered)
	select {
	case <-reader.release:
	case <-ctx.Done():
		return Health{}, ctx.Err()
	}
	return reader.Reader.Health(ctx)
}

func TestSyncThatReadAnOldAddressIsDiscardedAfterInvalidate(t *testing.T) {
	_, client := newFakeIndex(t, "")
	store, _, sourceID := newTestStore(t)
	reader := gatedReader{Reader: client, entered: make(chan struct{}), release: make(chan struct{})}
	outcome := make(chan error, 1)
	go func() {
		_, err := store.SyncAt(context.Background(), sourceID, reader, time.Now(), store.Epoch(sourceID))
		outcome <- err
	}()
	<-reader.entered

	// The address changes while the sync is reading the old server.
	if err := store.Invalidate(context.Background(), sourceID); err != nil {
		t.Fatal(err)
	}
	close(reader.release)
	if err := <-outcome; !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("sync error = %v, want ErrSourceChanged", err)
	}
	state, err := store.State(context.Background(), sourceID)
	if err != nil || state.LastStatus != StatusNever || state.Revision != nil || state.LastAttemptAt != nil {
		t.Fatalf("state = %+v, %v, want nothing recorded for the discarded sync", state, err)
	}
	if got := listedCodes(t, store, allCodes...); got != "" {
		t.Fatalf("listed after a discarded sync = %q", got)
	}

	// The next sync reads the new server from a snapshot.
	result, err := store.Sync(context.Background(), sourceID, client, time.Now())
	if err != nil || !result.Snapshot {
		t.Fatalf("sync after invalidate = %+v, %v", result, err)
	}
	if got := listedCodes(t, store, allCodes...); got != "RJ00000001,RJ00000002,RJ00000003" {
		t.Fatalf("listed after the new sync = %s", got)
	}
}
