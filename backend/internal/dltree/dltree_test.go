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
