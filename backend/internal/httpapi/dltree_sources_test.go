package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/dltree"
)

// newFakeDLTreeServer serves a synthetic work index at revision 1 that
// requires a token.
func newFakeDLTreeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	authorized := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer synthetic-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"synthetic"}}`))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /work-index/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if authorized(w, r) {
			_, _ = w.Write([]byte(`{"api":"work-index","version":1,"revision":1,"entryCount":2}`))
		}
	})
	mux.HandleFunc("GET /work-index/v1/entries", func(w http.ResponseWriter, r *http.Request) {
		if authorized(w, r) {
			_, _ = w.Write([]byte(`{"revision":1,"nextCursor":null,"entries":[
				{"code":"RJ00000001","title":"Example One","sizeBytes":10,"changedRevision":1,"deleted":false},
				{"code":"rj00000002","title":null,"changedRevision":1,"deleted":false}]}`))
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestDLTreeSourceSyncsAMirrorThatListsCodesWithoutCreatingWorks(t *testing.T) {
	t.Parallel()
	upstream := newFakeDLTreeServer(t)
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}

	create := httptest.NewRecorder()
	server.createFileSource(create, fileSourceCRUDRequest(http.MethodPost, "/api/file-sources", `{
		"displayName":"Example Index","sourceType":"dltree","enabled":false,
		"config":{"syncIntervalHours":12,"capabilities":["metadata"]},
		"endpoint":{"baseUrl":"`+upstream.URL+`"},
		"credential":{"username":"ignored","password":"synthetic-token"}
	}`, actor))
	if create.Code != http.StatusCreated || strings.Contains(create.Body.String(), "synthetic-token") {
		t.Fatalf("create status = %d, body = %s", create.Code, create.Body.String())
	}
	var created fileSourceSummary
	if err := json.NewDecoder(create.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.Catalog || created.Config.SyncIntervalHours != 12 || created.Config.Capabilities != nil ||
		created.Credential == nil || !created.Credential.HasPassword || created.Credential.Username != "" ||
		created.Sync == nil || created.Sync.LastStatus != dltree.StatusNever {
		t.Fatalf("created = %#v", created)
	}
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(created.ID, 10)

	syncRecorder := httptest.NewRecorder()
	syncRequest := fileSourceCRUDRequest(http.MethodPost, "/api/file-sources/"+id+"/dltree-sync", "", actor)
	syncRequest.SetPathValue("id", id)
	server.syncDLTreeSourceNow(syncRecorder, syncRequest)
	var synced struct {
		Synced bool              `json:"synced"`
		Source fileSourceSummary `json:"source"`
	}
	if err := json.NewDecoder(syncRecorder.Body).Decode(&synced); err != nil {
		t.Fatal(err)
	}
	// The answer carries the health the sync recorded, so Settings shows it
	// without reading the list again.
	if syncRecorder.Code != http.StatusOK || !synced.Synced || synced.Source.HealthStatus != "healthy" ||
		synced.Source.Sync == nil || synced.Source.Sync.EntryCount != 2 || synced.Source.Sync.Syncing {
		t.Fatalf("sync status = %d, result = %+v", syncRecorder.Code, synced)
	}

	listings := httptest.NewRecorder()
	server.listDLTreeListings(listings, fileSourceCRUDRequest(http.MethodGet, "/api/dltree-listings?codes=RJ00000002,RJ00000001,RJ00000005", "", actor))
	var page struct {
		Enabled  bool             `json:"enabled"`
		Listings []dltree.Listing `json:"listings"`
	}
	if err := json.NewDecoder(listings.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if !page.Enabled || len(page.Listings) != 2 || page.Listings[0].Code != "RJ00000001" || page.Listings[0].DisplayName != "Example Index" ||
		page.Listings[1].Code != "RJ00000002" {
		t.Fatalf("listings = %+v", page)
	}

	detail := httptest.NewRecorder()
	detailRequest := fileSourceCRUDRequest(http.MethodGet, "/api/works/RJ00000001/dltree-listings", "", actor)
	detailRequest.SetPathValue("code", "RJ00000001")
	server.getWorkDLTreeListings(detail, detailRequest)
	if !strings.Contains(detail.Body.String(), `"listed":true`) || !strings.Contains(detail.Body.String(), `"Example One"`) {
		t.Fatalf("work listings status = %d, body = %s", detail.Code, detail.Body.String())
	}

	var works int
	if err := db.QueryRow("SELECT COUNT(*) FROM work").Scan(&works); err != nil {
		t.Fatal(err)
	}
	if works != 0 {
		t.Fatalf("the mirror created %d works", works)
	}

	// The old server's revision and codes mean nothing to a new address.
	update := httptest.NewRecorder()
	updateRequest := fileSourceCRUDRequest(http.MethodPatch, "/api/file-sources/"+id, `{
		"displayName":"Example Index","sourceType":"dltree","enabled":false,
		"config":{"syncIntervalHours":12},
		"endpoint":{"baseUrl":"https://index.example.invalid"}
	}`, actor)
	updateRequest.SetPathValue("id", id)
	server.updateFileSource(update, updateRequest)
	if update.Code != http.StatusOK {
		t.Fatalf("update status = %d, body = %s", update.Code, update.Body.String())
	}
	state, err := server.dltree.State(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var mirrored int
	if err := db.QueryRow("SELECT COUNT(*) FROM dltree_entry WHERE file_source_id = ?", created.ID).Scan(&mirrored); err != nil {
		t.Fatal(err)
	}
	if mirrored != 0 || state.Revision != nil || state.LastStatus != dltree.StatusNever {
		t.Fatalf("after an address change: %d rows, state = %+v", mirrored, state)
	}
}

func TestDLTreeSourceSyncsOnItsOwnOnlyWithAutomaticSync(t *testing.T) {
	t.Parallel()
	upstream := newFakeDLTreeServer(t)
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	body := func(name string, autoSync bool) string {
		return `{"displayName":"` + name + `","sourceType":"dltree","enabled":true,
			"config":{"autoSync":` + strconv.FormatBool(autoSync) + `,"syncIntervalHours":24},
			"endpoint":{"baseUrl":"` + upstream.URL + `"},
			"credential":{"password":"synthetic-token"}}`
	}
	save := func(method, path, payload string) fileSourceSummary {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := fileSourceCRUDRequest(method, path, payload, actor)
		if method == http.MethodPost {
			server.createFileSource(recorder, request)
		} else {
			request.SetPathValue("id", strings.TrimPrefix(path, "/api/file-sources/"))
			server.updateFileSource(recorder, request)
		}
		var saved fileSourceSummary
		if err := json.NewDecoder(recorder.Body).Decode(&saved); err != nil || saved.Sync == nil {
			t.Fatalf("%s %s status = %d, %v", method, path, recorder.Code, err)
		}
		return saved
	}
	settled := func(id int64) dltree.SyncState {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			state, err := server.dltree.State(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if !state.Syncing || time.Now().After(deadline) {
				return state
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	manual := save(http.MethodPost, "/api/file-sources", body("Manual Index", false))
	server.syncDueDLTreeSources(t.Context(), time.Now())
	if state := settled(manual.ID); manual.Sync.Syncing || state.LastAttemptAt != nil {
		t.Fatalf("a source without automatic sync synced: created = %+v, state = %+v", manual.Sync, state)
	}

	automatic := save(http.MethodPost, "/api/file-sources", body("Automatic Index", true))
	if state := settled(automatic.ID); !automatic.Sync.Syncing || state.LastStatus != dltree.StatusOK || state.EntryCount != 2 {
		t.Fatalf("an added source with automatic sync: created = %+v, state = %+v", automatic.Sync, state)
	}

	// Turning automatic sync on syncs once, as adding the source with it does.
	turnedOn := save(http.MethodPatch, "/api/file-sources/"+strconv.FormatInt(manual.ID, 10), body("Manual Index", true))
	if state := settled(manual.ID); !turnedOn.Sync.Syncing || state.LastStatus != dltree.StatusOK {
		t.Fatalf("after turning automatic sync on: saved = %+v, state = %+v", turnedOn.Sync, state)
	}
}

func TestDLTreeSyncIsDueAfterItsIntervalSinceTheLastAttempt(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	attempt := now.Add(-11 * time.Hour).Format(time.RFC3339)
	if dltreeSyncDue(dltree.SyncState{LastAttemptAt: &attempt}, 12, now) {
		t.Fatal("a sync is due before its interval passed")
	}
	if !dltreeSyncDue(dltree.SyncState{LastAttemptAt: &attempt}, 6, now) || !dltreeSyncDue(dltree.SyncState{}, 24, now) {
		t.Fatal("a sync past its interval, or never attempted, is not due")
	}
}

func TestServerShutdownEndsADLTreeSyncAndRecordsNothing(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("GET /work-index/v1/health", func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(entered) })
		<-r.Context().Done()
	})
	upstream := httptest.NewServer(mux)
	defer upstream.Close()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write"}}
	create := httptest.NewRecorder()
	server.createFileSource(create, fileSourceCRUDRequest(http.MethodPost, "/api/file-sources", `{
		"displayName":"Example Index","sourceType":"dltree","enabled":true,
		"config":{"syncIntervalHours":12},"endpoint":{"baseUrl":"`+upstream.URL+`"}
	}`, actor))
	var created fileSourceSummary
	if err := json.NewDecoder(create.Body).Decode(&created); err != nil || create.Code != http.StatusCreated {
		t.Fatalf("create status = %d, err = %v, body = %s", create.Code, err, create.Body.String())
	}

	server.syncDLTreeSourceSoon(context.Background(), created.ID, false, true)
	<-entered
	stopped, cancel := context.WithTimeout(context.Background(), testHangTimeout)
	defer cancel()
	if err := server.Shutdown(stopped); err != nil {
		t.Fatalf("Shutdown() did not wait for the sync to end: %v", err)
	}
	state, err := server.dltree.State(context.Background(), created.ID)
	if err != nil || state.LastAttemptAt != nil || state.Syncing {
		t.Fatalf("state = %+v, %v, want a sync stopped by shutdown to leave nothing recorded", state, err)
	}
}
