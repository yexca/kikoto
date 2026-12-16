package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/dlsite"
)

// growingDLTreeServer serves a synthetic work index that lists two codes at
// revision 1 and two more from revision 2 on.
type growingDLTreeServer struct {
	mu       sync.Mutex
	revision int
}

func (index *growingDLTreeServer) serve(t *testing.T) *httptest.Server {
	t.Helper()
	entries := []map[string]any{
		{"code": "RJ00000001", "title": "Example One", "circle": "Example Circle", "changedRevision": 1},
		{"code": "RJ00000002", "title": "Example Two", "circle": "Example Circle", "changedRevision": 1},
		{"code": "RJ00000003", "title": "Example Three", "circle": "Example Circle", "changedRevision": 2},
		{"code": "RJ00000004", "title": "Example Four", "circle": "Other Circle", "changedRevision": 2},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /work-index/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		index.mu.Lock()
		defer index.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"api": "work-index", "version": 1, "revision": index.revision, "entryCount": index.revision * 2})
	})
	mux.HandleFunc("GET /work-index/v1/entries", func(w http.ResponseWriter, r *http.Request) {
		index.mu.Lock()
		defer index.mu.Unlock()
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		page := []map[string]any{}
		for _, entry := range entries {
			changed := entry["changedRevision"].(int)
			if changed <= index.revision && changed > since {
				page = append(page, entry)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"revision": index.revision, "entries": page, "nextCursor": nil})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// A DLTree source that fills cards on its own asks DLsite only for the codes
// a sync newly listed, and discovery shows those codes as new until the
// account has seen them.
func TestDLTreeDiscoveryShowsNewlyListedCodesWithTheCardsTheyFilled(t *testing.T) {
	t.Parallel()
	index := &growingDLTreeServer{revision: 1}
	upstream := index.serve(t)
	server := NewServer(openMigratedTestDB(t), config.Config{})
	server.cfg.CacheRoot = t.TempDir()
	client := &codeCardDLsiteClient{products: map[string]dlsite.Product{
		"RJ00000003": {WorkNo: "RJ00000003", WorkName: "Synthetic Three", MakerName: "Example Circle"},
		"RJ00000004": {WorkNo: "RJ00000004", WorkName: "Synthetic Four", MakerName: "Other Circle"},
	}}
	server.dlsiteClient = client
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	if _, err := server.db.Exec("INSERT INTO user_account (id, username, role) VALUES (1, 'example-admin', 'admin')"); err != nil {
		t.Fatal(err)
	}

	create := httptest.NewRecorder()
	server.createFileSource(create, fileSourceCRUDRequest(http.MethodPost, "/api/file-sources", `{
		"displayName":"Example Index","sourceType":"dltree","enabled":false,
		"config":{"syncIntervalHours":12,"autoFillCards":true},
		"endpoint":{"baseUrl":"`+upstream.URL+`"}
	}`, actor))
	var created fileSourceSummary
	if err := json.NewDecoder(create.Body).Decode(&created); err != nil || create.Code != http.StatusCreated || !created.Config.AutoFillCards {
		t.Fatalf("create status = %d, source = %+v, %v", create.Code, created, err)
	}
	if _, err := server.db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(created.ID, 10)
	sync := func() fileSourceSummary {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := fileSourceCRUDRequest(http.MethodPost, "/api/file-sources/"+id+"/dltree-sync", "", actor)
		request.SetPathValue("id", id)
		server.syncDLTreeSourceNow(recorder, request)
		var synced struct {
			Synced bool              `json:"synced"`
			Source fileSourceSummary `json:"source"`
		}
		if err := json.NewDecoder(recorder.Body).Decode(&synced); err != nil || !synced.Synced {
			t.Fatalf("sync status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
		return synced.Source
	}
	get := func(handler http.HandlerFunc, method, target string, into any) {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler(recorder, fileSourceCRUDRequest(method, target, "", actor))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s %s status = %d, body = %s", method, target, recorder.Code, recorder.Body.String())
		}
		if err := json.NewDecoder(recorder.Body).Decode(into); err != nil {
			t.Fatal(err)
		}
	}

	first := sync()
	if first.Sync == nil || first.Sync.Cards == nil || first.Sync.Cards.Remaining != 2 {
		t.Fatalf("cards after the first sync = %+v", first.Sync)
	}
	var summary dltreeSummary
	get(server.getDLTreeSummary, http.MethodGet, "/api/dltree/summary", &summary)
	if !summary.Enabled || summary.NewUnseen != 0 {
		t.Fatalf("summary after the first sync = %+v", summary)
	}

	index.mu.Lock()
	index.revision = 2
	index.mu.Unlock()
	sync()
	waitOpenListCardFillIdle(t, server, created.ID)
	for code, want := range map[string]int{"RJ00000001": 0, "RJ00000002": 0, "RJ00000003": 1, "RJ00000004": 1} {
		if got := client.requestCount(code); got != want {
			t.Fatalf("requests of %s = %d, want %d", code, got, want)
		}
	}

	var page dltreeNewPage
	get(server.listDLTreeNew, http.MethodGet, "/api/dltree/new", &page)
	if len(page.Batches) != 1 || page.Batch == nil || *page.Batch != page.Batches[0].Key || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("new page = %+v", page)
	}
	newest := page.Items[0]
	if newest.Code != "RJ00000004" || newest.AddedAt == nil || newest.Ownership != "none" || newest.Work != nil ||
		newest.Fallback.Described != dltreeDescribedCard || newest.Fallback.Title != "Synthetic Four" ||
		len(newest.Sources) != 1 || newest.Sources[0].SourceID != created.ID {
		t.Fatalf("newest item = %+v", newest)
	}

	var all dltreeWorksPage
	get(server.listDLTreeWorks, http.MethodGet, "/api/dltree/works?circle=Example%20Circle&order=code", &all)
	if all.Total != 3 || all.Items[0].Code != "RJ00000003" {
		t.Fatalf("works of a circle = %+v", all)
	}

	var circles struct {
		Items []dltreeCircle `json:"items"`
		Total int            `json:"total"`
	}
	get(server.listDLTreeCircles, http.MethodGet, "/api/dltree/circles", &circles)
	if circles.Total != 2 || circles.Items[0].Name != "Example Circle" || circles.Items[0].Unowned != 3 || circles.Items[0].CoverCode != "RJ00000003" {
		t.Fatalf("circles = %+v", circles)
	}
	// With no feedback the picks fall back to the listed codes DLsite rated
	// or, as here, the newest ones.
	var picks dltreePicks
	get(server.listDLTreePicks, http.MethodGet, "/api/dltree/picks?count=2&exclude=RJ00000004", &picks)
	if !picks.ColdStart || len(picks.Items) != 2 || picks.Items[0].Code == "RJ00000004" || picks.Items[1].Code == "RJ00000004" {
		t.Fatalf("picks = %+v", picks)
	}

	get(server.getDLTreeSummary, http.MethodGet, "/api/dltree/summary", &summary)
	if summary.NewUnseen != 2 || summary.NewSeenAt != nil {
		t.Fatalf("summary after new codes = %+v", summary)
	}
	// The seen time is stamped to the second, as each sync's additions are.
	time.Sleep(time.Second)
	get(server.markDLTreeNewSeen, http.MethodPost, "/api/dltree/new/seen", &summary)
	if summary.NewUnseen != 0 || summary.NewSeenAt == nil {
		t.Fatalf("summary once seen = %+v", summary)
	}
}
