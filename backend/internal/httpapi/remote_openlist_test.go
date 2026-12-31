package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/metasync"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// fakeOpenListServer serves a synthetic OpenList tree that requires a
// sign-in.
type fakeOpenListServer struct {
	*httptest.Server
	mu       sync.Mutex
	dirs     map[string][]map[string]any
	logins   atomic.Int32
	password string
	failRoot atomic.Bool
	// failStatus, when set, is the HTTP status every listing answers.
	failStatus atomic.Int32
}

func newFakeOpenListServer(t *testing.T) *fakeOpenListServer {
	t.Helper()
	fake := &fakeOpenListServer{password: "synthetic-password", dirs: map[string][]map[string]any{
		"/Media":                                 {{"name": "ASMR", "is_dir": true}, {"name": "Movies", "is_dir": true}},
		"/Media/ASMR":                            {{"name": "RJ00000001 First Work", "is_dir": true, "modified": "2026-01-02T00:00:00Z"}, {"name": "Circle", "is_dir": true}},
		"/Media/ASMR/Circle":                     {{"name": "[RJ00000002] Second Work", "is_dir": true, "modified": "2026-03-04T00:00:00Z"}},
		"/Media/ASMR/RJ00000001 First Work":      {{"name": "01 Track.mp3", "size": 1234, "sign": "sig-1"}, {"name": "Text", "is_dir": true}},
		"/Media/ASMR/RJ00000001 First Work/Text": {{"name": "Script.txt", "size": 10, "sign": "sig-2"}},
		"/Media/Movies":                          {{"name": "RJ00000003 Elsewhere", "is_dir": true}},
	}}
	envelope := func(w http.ResponseWriter, code int, data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": "synthetic", "data": data})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.logins.Add(1)
		if body.Username != "reader" || body.Password != fake.password {
			envelope(w, 400, nil)
			return
		}
		envelope(w, 200, map[string]string{"token": "synthetic-token"})
	})
	// The account is confined to /storage: listings are relative to it, and
	// download links name the full path.
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "synthetic-token" {
			envelope(w, 401, nil)
			return
		}
		envelope(w, 200, map[string]any{"username": "reader", "base_path": "/storage"})
	})
	mux.HandleFunc("POST /api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "synthetic-token" {
			envelope(w, 401, nil)
			return
		}
		var body struct {
			Path    string `json:"path"`
			Page    int    `json:"page"`
			PerPage int    `json:"per_page"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if status := fake.failStatus.Load(); status != 0 {
			w.WriteHeader(int(status))
			return
		}
		if fake.failRoot.Load() {
			envelope(w, 500, nil)
			return
		}
		fake.mu.Lock()
		entries, ok := fake.dirs[body.Path]
		fake.mu.Unlock()
		if !ok {
			// OpenList answers a path it does not have with code 500.
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 500, "message": "failed get objs: object not found", "data": nil})
			return
		}
		start := min((body.Page-1)*body.PerPage, len(entries))
		end := min(start+body.PerPage, len(entries))
		envelope(w, 200, map[string]any{"content": entries[start:end], "total": len(entries)})
	})
	fake.Server = httptest.NewServer(mux)
	t.Cleanup(fake.Close)
	return fake
}

// removeFolder deletes a folder, and what it holds, from the server's tree.
func (fake *fakeOpenListServer) removeFolder(dir string) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	parent, name := dir[:strings.LastIndex(dir, "/")], dir[strings.LastIndex(dir, "/")+1:]
	fake.dirs[parent] = slices.DeleteFunc(slices.Clone(fake.dirs[parent]), func(entry map[string]any) bool { return entry["name"] == name })
	for path := range fake.dirs {
		if path == dir || strings.HasPrefix(path, dir+"/") {
			delete(fake.dirs, path)
		}
	}
}

func createOpenListSourceForTest(t *testing.T, server *Server, actor account.User, upstream string) fileSourceSummary {
	t.Helper()
	recorder := httptest.NewRecorder()
	server.createFileSource(recorder, fileSourceCRUDRequest(http.MethodPost, "/api/file-sources", `{
		"displayName":"Example OpenList",
		"sourceType":"openlist",
		"enabled":false,
		"config":{"rootPath":"Media/ASMR/","scanDepth":2,"capabilities":["metadata"]},
		"endpoint":{"baseUrl":"`+upstream+`"},
		"credential":{"username":"reader","password":"synthetic-password"}
	}`, actor))
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "synthetic-password") {
		t.Fatal("the stored password was returned")
	}
	var created fileSourceSummary
	if err := json.NewDecoder(recorder.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	return created
}

// newOpenListTestServer is a server whose paced requests are not delayed, so
// index runs in tests take no longer than their requests.
func newOpenListTestServer(t *testing.T) (*Server, *sqlutil.DB) {
	t.Helper()
	db := openMigratedTestDB(t)
	if _, err := db.Exec(`INSERT INTO app_setting (key, value_json) VALUES ('remote_request_delay_base_seconds', '0'), ('remote_request_delay_random_seconds', '0')`); err != nil {
		t.Fatal(err)
	}
	server := NewServer(db, config.Config{})
	// A page of works fills its cards from DLsite; tests never reach it.
	server.dlsiteClient = &codeCardDLsiteClient{products: map[string]dlsite.Product{}}
	return server, db
}

// openListIndexCall calls one of a source's index endpoints.
func openListIndexCall(t *testing.T, handler http.HandlerFunc, actor account.User, method string, id int64, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := fileSourceCRUDRequest(method, "/api/file-sources/"+strconv.FormatInt(id, 10)+"/openlist-index"+target, body, actor)
	request.SetPathValue("id", strconv.FormatInt(id, 10))
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	return recorder
}

func waitOpenListIndexIdle(t *testing.T, server *Server, id int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for server.openListIndex.Active(id) {
		if time.Now().After(deadline) {
			t.Fatal("the index run did not end")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func listOpenListSourceWorks(t *testing.T, server *Server, actor account.User, id int64) (status string, total int, codes []string, index *openlist.Summary) {
	t.Helper()
	return searchOpenListSourceWorks(t, server, actor, id, "")
}

func searchOpenListSourceWorks(t *testing.T, server *Server, actor account.User, id int64, query string) (status string, total int, codes []string, index *openlist.Summary) {
	t.Helper()
	status, total, codes, index, _ = sortOpenListSourceWorks(t, server, actor, id, query, "code", "asc")
	return status, total, codes, index
}

func sortOpenListSourceWorks(t *testing.T, server *Server, actor account.User, id int64, query, sort, direction string) (status string, total int, codes []string, index *openlist.Summary, sortApplied bool) {
	t.Helper()
	list := httptest.NewRecorder()
	request := fileSourceCRUDRequest(http.MethodGet, "/api/remote-sources/"+strconv.FormatInt(id, 10)+"/works?sort="+sort+"&direction="+direction+"&q="+url.QueryEscape(query), "", actor)
	request.SetPathValue("id", strconv.FormatInt(id, 10))
	server.listRemoteSourceWorks(list, request)
	var page struct {
		Status      string `json:"status"`
		Total       int    `json:"total"`
		SortApplied bool   `json:"sortApplied"`
		Works       []struct {
			Code string `json:"remoteCode"`
		} `json:"works"`
		Index *openlist.Summary `json:"index"`
	}
	if err := json.NewDecoder(list.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	for _, work := range page.Works {
		codes = append(codes, work.Code)
	}
	return page.Status, page.Total, codes, page.Index, page.SortApplied
}

func TestOpenListSourceListsWorkFoldersBelowItsRootAndServesTheirFiles(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	server, db := newOpenListTestServer(t)
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	if created.Config.RootPath != "/Media/ASMR" || created.Catalog || created.Credential == nil || !created.Credential.HasPassword ||
		created.Credential.Username != "reader" || created.Config.Capabilities == nil || len(*created.Config.Capabilities) != 0 ||
		created.OpenListIndex == nil || created.OpenListIndex.Status != openlist.IndexNone {
		t.Fatalf("created = %#v", created)
	}
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}

	// A source not indexed yet lists nothing and says so, without an error.
	if status, total, _, index := listOpenListSourceWorks(t, server, actor, created.ID); status != "ok" || total != 0 || index == nil || index.Status != openlist.IndexNone {
		t.Fatalf("before indexing: status %q, total %d, index %+v", status, total, index)
	}
	started := openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	if started.Code != http.StatusAccepted {
		t.Fatalf("start status = %d, body = %s", started.Code, started.Body.String())
	}
	waitOpenListIndexIdle(t, server, created.ID)
	status, total, codes, index := listOpenListSourceWorks(t, server, actor, created.ID)
	if status != "ok" || total != 2 || strings.Join(codes, ",") != "RJ00000001,RJ00000002" || index == nil || index.Status != openlist.IndexComplete {
		t.Fatalf("after indexing: status %q, total %d, codes %v, index %+v", status, total, codes, index)
	}

	source, err := server.loadRemoteSourceForUse(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, work, tracks, err := server.loadRemoteWorkTracksCached(t.Context(), created.ID, "RJ00000001")
	if err != nil {
		t.Fatal(err)
	}
	if work.Title != "RJ00000001 First Work" || len(tracks) != 2 || tracks[0].Type != "folder" || tracks[1].Title != "01 Track.mp3" {
		t.Fatalf("work = %+v, tracks = %+v", work, tracks)
	}
	wantURL := upstream.URL + "/d/storage/Media/ASMR/RJ00000001%20First%20Work/01%20Track.mp3?sign=sig-1"
	if tracks[1].MediaDownloadURL != wantURL || tracks[1].Size == nil || *tracks[1].Size != 1234 {
		t.Fatalf("track = %+v, want download %s", tracks[1], wantURL)
	}

	if _, err := server.checkRemoteWorkAvailabilityWithClass(t.Context(), source, "RJ00000003", sourceRequestInteractive); !errors.Is(err, errRemoteWorkNotFound) {
		t.Fatalf("a work outside the root: err = %v, want not found from a complete index", err)
	}
	if upstream.logins.Load() != 1 {
		t.Fatalf("logins = %d, want one session reused", upstream.logins.Load())
	}
}

func TestOpenListIncompleteIndexIsNotAnAbsence(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	server, db := newOpenListTestServer(t)
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	source, err := server.loadRemoteSourceForUse(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	upstream.failRoot.Store(true)
	server.listOpenListRootSoon(t.Context(), created.ID, "")
	waitOpenListIndexIdle(t, server, created.ID)
	if result, err := server.checkOneWorkSourceAvailability(t.Context(), source, "RJ00000001", "manual"); err != nil || result.Status != "error" || !result.indexIncomplete {
		t.Fatalf("a root that failed to list: result = %+v, err = %v; want no answer", result, err)
	}

	upstream.failRoot.Store(false)
	server.listOpenListRootSoon(t.Context(), created.ID, "")
	waitOpenListIndexIdle(t, server, created.ID)
	// RJ00000005 is a library edition whose reissued edition is RJ00000001.
	editionID, err := metasync.NewDLsiteSyncer(db, nil).SyncProductOnly(t.Context(), dlsite.Product{WorkNo: "RJ00000005", ProductName: "Example Work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO work_code_alias (logical_work_id, provider_id, primary_code, source_work_id, relationship_kind)
		SELECT logical_work_id, provider_id, 'RJ00000001', work_id, 'provider_reissued' FROM work_edition WHERE work_id = ?`, editionID); err != nil {
		t.Fatal(err)
	}
	// The root lists RJ00000001; Circle is pending, so RJ00000002 below it
	// and a code no folder carries are both unknown, and RJ00000005 is found
	// through the edition the index holds.
	for code, want := range map[string]string{"RJ00000001": "available", "RJ00000005": "available", "RJ00000002": "error", "RJ00000009": "error"} {
		result, err := server.checkOneWorkSourceAvailability(t.Context(), source, code, sourcePresenceCheckWorkflowCode)
		if err != nil || result.Status != want || (want == "error") != result.indexIncomplete {
			t.Fatalf("%s: result = %+v, err = %v, want %s", code, result, err, want)
		}
	}
}

// indexedOpenListSource is an enabled OpenList source over the fake tree
// whose index is complete.
func indexedOpenListSource(t *testing.T) (*fakeOpenListServer, *Server, account.User, int64) {
	t.Helper()
	upstream := newFakeOpenListServer(t)
	server, db := newOpenListTestServer(t)
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, server, created.ID)
	return upstream, server, actor, created.ID
}

func TestOpenListSearchMatchesFolderNamesAndWhatDescribesEachCode(t *testing.T) {
	t.Parallel()
	_, server, actor, id := indexedOpenListSource(t)
	ctx := t.Context()
	// RJ00000001 is a library work a provider describes, whose card is not
	// shown; RJ00000002 has a card.
	if _, err := metasync.NewDLsiteSyncer(server.db, nil).SyncProductOnly(ctx, dlsite.Product{
		WorkNo: "RJ00000001", ProductName: "Library Title", MakerName: "Library Circle", RegistDate: "2026-06-01 00:00:00",
	}); err != nil {
		t.Fatal(err)
	}
	if err := server.libraryStore.RefreshSearchIndex(ctx); err != nil {
		t.Fatal(err)
	}
	for _, card := range []codecard.Card{
		{Code: "RJ00000001", Status: codecard.StatusFound, Title: "Card Title One", Circle: "Example Circle"},
		{Code: "RJ00000002", Status: codecard.StatusFound, Title: "Card Title Two", Circle: "Example Circle", ReleaseDate: "2026-02-01",
			Tags: []metadatatags.SourceTag{{ProviderTag: metadatatags.ProviderTag{Name: "Whisper"}}}, VoiceActors: []string{"Example Voice"}},
	} {
		if err := codecard.Save(ctx, server.db, card, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]string{
		"Work Second":          "RJ00000002",
		"first rj0000":         "RJ00000001",
		"First Second":         "",
		"whisper":              "RJ00000002",
		"library title":        "RJ00000001",
		"card title":           "RJ00000002",
		"circle:Example":       "RJ00000002",
		"va:example tag:whis":  "RJ00000002",
		"-circle:Example Work": "RJ00000001",
		"lang:ENG":             "",
	} {
		status, total, codes, _ := searchOpenListSourceWorks(t, server, actor, id, query)
		if status != "ok" || total != len(codes) || strings.Join(codes, ",") != want {
			t.Errorf("%q: status %q, total %d, codes %v; want %q", query, status, total, codes, want)
		}
	}
	// A release order reads the library work before its card, and both ways
	// lists a code nothing dates last; a random order lists by code and says
	// it was not applied.
	for _, test := range []struct {
		sort, direction, want string
		applied               bool
	}{
		{sort: "release", direction: "desc", want: "RJ00000001,RJ00000002", applied: true},
		{sort: "release", direction: "asc", want: "RJ00000002,RJ00000001", applied: true},
		{sort: "random", direction: "desc", want: "RJ00000002,RJ00000001"},
	} {
		_, _, codes, _, applied := sortOpenListSourceWorks(t, server, actor, id, "", test.sort, test.direction)
		if strings.Join(codes, ",") != test.want || applied != test.applied {
			t.Errorf("%s %s: codes %v, applied %v", test.sort, test.direction, codes, applied)
		}
	}
}

func TestOpenListWorkGoneFromTheServerIsNotFoundAndItsFolderIsListedAgain(t *testing.T) {
	t.Parallel()
	upstream, server, actor, id := indexedOpenListSource(t)
	if _, _, err := server.loadRemoteWorkCached(t.Context(), id, "RJ00000001"); err != nil {
		t.Fatal(err)
	}
	upstream.removeFolder("/Media/ASMR/RJ00000001 First Work")

	call := func(handler http.HandlerFunc, target string) *httptest.ResponseRecorder {
		request := fileSourceCRUDRequest(http.MethodGet, "/api/remote-sources/"+strconv.FormatInt(id, 10)+"/works/RJ00000001"+target, "", actor)
		request.SetPathValue("id", strconv.FormatInt(id, 10))
		request.SetPathValue("code", "RJ00000001")
		recorder := httptest.NewRecorder()
		handler(recorder, request)
		return recorder
	}
	if response := call(server.getRemoteSourceWorkTracks, "/tracks"); response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"not_found"`) {
		t.Fatalf("tracks of a removed work: status %d, body %s", response.Code, response.Body.String())
	}
	// The folder holding it is listed again, so the index is complete and
	// can say the work is gone.
	waitOpenListIndexIdle(t, server, id)
	status, total, codes, index := listOpenListSourceWorks(t, server, actor, id)
	if status != "ok" || total != 1 || strings.Join(codes, ",") != "RJ00000002" || index == nil || index.Status != openlist.IndexComplete {
		t.Fatalf("after the removal: status %q, total %d, codes %v, index %+v", status, total, codes, index)
	}
	if response := call(server.getRemoteSourceWork, ""); response.Code != http.StatusNotFound {
		t.Fatalf("the removed work: status %d, body %s", response.Code, response.Body.String())
	}
}

func TestOpenListWorkStaysIndexedWhileTheFolderAboveItStillListsIt(t *testing.T) {
	t.Parallel()
	upstream, server, actor, id := indexedOpenListSource(t)
	// The work folder cannot be read, but its parent still lists it, as when
	// the storage behind it is briefly unmounted.
	upstream.mu.Lock()
	delete(upstream.dirs, "/Media/ASMR/RJ00000001 First Work")
	upstream.mu.Unlock()

	request := fileSourceCRUDRequest(http.MethodGet, "/api/remote-sources/"+strconv.FormatInt(id, 10)+"/works/RJ00000001/tracks", "", actor)
	request.SetPathValue("id", strconv.FormatInt(id, 10))
	request.SetPathValue("code", "RJ00000001")
	response := httptest.NewRecorder()
	server.getRemoteSourceWorkTracks(response, request)
	if response.Code == http.StatusOK || response.Code == http.StatusNotFound {
		t.Fatalf("tracks of an unreadable work folder: status %d, body %s; want an error that is not an absence", response.Code, response.Body.String())
	}
	waitOpenListIndexIdle(t, server, id)
	status, total, codes, index := listOpenListSourceWorks(t, server, actor, id)
	if status != "ok" || total != 2 || strings.Join(codes, ",") != "RJ00000001,RJ00000002" || index == nil || index.Status != openlist.IndexComplete {
		t.Fatalf("after the failed read: status %q, total %d, codes %v, index %+v", status, total, codes, index)
	}
}

// A Track of an OpenList work waits for a retry when the server fails for a
// while, and fails at once when the server says its folder is missing.
func TestOpenListTrackRetriesOnlyAPassingFailure(t *testing.T) {
	t.Parallel()
	upstream, server, _, id := indexedOpenListSource(t)
	execFetchTestStatements(t, server.db, `INSERT INTO user_account (id, username, role) VALUES (1, 'synthetic-user', 'user')`)
	track := func(code string) (status string, retries int) {
		t.Helper()
		queued, err := server.enqueueRemoteWorkTrack(t.Context(), 1, id, code, "test")
		if err != nil {
			t.Fatal(err)
		}
		_ = server.runNextQueuedWorkflowJob(t.Context())
		status, _, _, _, retries = loadJobState(t, server.db, queued.JobID)
		return status, retries
	}

	// The parent folder still lists the work folder, so it is not gone.
	upstream.mu.Lock()
	delete(upstream.dirs, "/Media/ASMR/RJ00000001 First Work")
	upstream.mu.Unlock()
	if status, retries := track("RJ00000001"); status != "failed" || retries != 0 {
		t.Fatalf("missing folder: job %s after %d retries, want it failed at once", status, retries)
	}

	upstream.failStatus.Store(http.StatusServiceUnavailable)
	if status, retries := track("RJ00000002"); status != "queued" || retries != 1 {
		t.Fatalf("HTTP 503: job %s with %d retries, want it queued for its first retry", status, retries)
	}
}

func TestOpenListIndexPanelAnswersFoldersWorksAndRunRequests(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	server, db := newOpenListTestServer(t)
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)

	if response := openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`); response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "source_not_usable") {
		t.Fatalf("a disabled source: status %d, body %s", response.Code, response.Body.String())
	}
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	if response := openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"refresh"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("a refresh without a folder: status %d", response.Code)
	}
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"rebuild"}`)
	waitOpenListIndexIdle(t, server, created.ID)

	response := openListIndexCall(t, server.getOpenListIndexDir, actor, http.MethodGet, created.ID, "/dirs", "")
	var tree struct {
		Dir      openlist.Dir   `json:"dir"`
		Children []openlist.Dir `json:"children"`
	}
	if err := json.NewDecoder(response.Body).Decode(&tree); err != nil {
		t.Fatal(err)
	}
	if tree.Dir.Path != "/Media/ASMR" || tree.Dir.Name != "ASMR" || tree.Dir.Status != openlist.DirListed || tree.Dir.WorkCount != 1 ||
		tree.Dir.Subtree.Works != 2 || len(tree.Children) != 1 || tree.Children[0].Path != "/Media/ASMR/Circle" || tree.Children[0].Expandable {
		t.Fatalf("tree = %+v", tree)
	}
	response = openListIndexCall(t, server.getOpenListIndexWorks, actor, http.MethodGet, created.ID, "/works?path=/Media/ASMR/Circle", "")
	var works struct {
		Works []openlist.IndexedWork `json:"works"`
		Total int                    `json:"total"`
	}
	if err := json.NewDecoder(response.Body).Decode(&works); err != nil {
		t.Fatal(err)
	}
	if works.Total != 1 || len(works.Works) != 1 || works.Works[0].Code != "RJ00000002" || works.Works[0].ModifiedAt == nil {
		t.Fatalf("works = %+v", works)
	}
	if response := openListIndexCall(t, server.getOpenListIndexDir, actor, http.MethodGet, created.ID, "/dirs?path=/Media/Movies", ""); response.Code != http.StatusNotFound {
		t.Fatalf("a folder outside the index: status %d", response.Code)
	}
	response = openListIndexCall(t, server.stopOpenListIndexRun, actor, http.MethodDelete, created.ID, "/runs/current", "")
	var state openlist.State
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || state.Status != openlist.IndexComplete || state.Run != nil || state.RootPath != "/Media/ASMR" || state.ScanDepth != 2 {
		t.Fatalf("stop without a run: status %d, state %+v", response.Code, state)
	}
	if strings.Contains(response.Body.String(), "synthetic") {
		t.Fatal("the server's message reached the index state")
	}
}

func TestOpenListSourceIsCheckedOnceItsIndexIsComplete(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	fixture := newSourcePresenceCheckFixture(t)
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write"}}
	body := func(name, root string) string {
		encoded, _ := json.Marshal(map[string]any{
			"displayName": name, "sourceType": sourceTypeOpenList, "priority": 30, "enabled": true,
			"config":     map[string]any{"rootPath": root, "scanDepth": 2},
			"endpoint":   map[string]any{"baseUrl": upstream.URL},
			"credential": map[string]any{"username": "reader", "password": "synthetic-password"},
		})
		return string(encoded)
	}
	create := httptest.NewRecorder()
	fixture.server.createFileSource(create, fileSourceCRUDRequest(http.MethodPost, "/api/file-sources", body("Example OpenList", "/Media/ASMR"), actor))
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", create.Code, create.Body.String())
	}
	var created fileSourceSummary
	if err := json.NewDecoder(create.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	waitOpenListIndexIdle(t, fixture.server, created.ID)
	update := func(change string) {
		t.Helper()
		request := fileSourceCRUDRequest(http.MethodPatch, "/api/file-sources/"+strconv.FormatInt(created.ID, 10), change, actor)
		request.SetPathValue("id", strconv.FormatInt(created.ID, 10))
		response := httptest.NewRecorder()
		fixture.server.updateFileSource(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("update status = %d, body = %s", response.Code, response.Body.String())
		}
		waitOpenListIndexIdle(t, fixture.server, created.ID)
	}
	update(body("Example OpenList Renamed", "/Media/ASMR"))
	if runs := fixture.presenceCheckRuns(t, created.ID); len(runs) != 0 {
		t.Fatalf("checks while only the root is listed = %v, want none", runs)
	}

	openListIndexCall(t, fixture.server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, fixture.server, created.ID)
	want := []string{"source_change:source_created"}
	if runs := fixture.presenceCheckRuns(t, created.ID); !slices.Equal(runs, want) {
		t.Fatalf("checks once complete = %v, want %v", runs, want)
	}
	fixture.exec(t, `UPDATE workflow_run SET status = 'succeeded' WHERE workflow_code = ?`, sourcePresenceCheckWorkflowCode)

	// A new root starts a new index; its check waits for that one.
	update(body("Example OpenList Renamed", "/Media"))
	if runs := fixture.presenceCheckRuns(t, created.ID); !slices.Equal(runs, want) {
		t.Fatalf("checks after a new root = %v, want none until its index is complete", runs)
	}
	openListIndexCall(t, fixture.server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, fixture.server, created.ID)
	want = append(want, "source_change:source_endpoint_changed")
	if runs := fixture.presenceCheckRuns(t, created.ID); !slices.Equal(runs, want) {
		t.Fatalf("checks = %v, want %v", runs, want)
	}
	fixture.exec(t, `UPDATE workflow_run SET status = 'succeeded' WHERE workflow_code = ?`, sourcePresenceCheckWorkflowCode)

	// A source enabled again lists its root again before its check: the index
	// it kept while disabled may be stale, so a root that fails to list holds
	// the check back.
	update(strings.Replace(body("Example OpenList Renamed", "/Media"), `"enabled":true`, `"enabled":false`, 1))
	upstream.failRoot.Store(true)
	update(body("Example OpenList Renamed", "/Media"))
	if runs := fixture.presenceCheckRuns(t, created.ID); !slices.Equal(runs, want) {
		t.Fatalf("checks after enabling while the root fails = %v, want none until it lists", runs)
	}
	upstream.failRoot.Store(false)
	openListIndexCall(t, fixture.server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, fixture.server, created.ID)
	want = append(want, "source_change:source_enabled")
	if runs := fixture.presenceCheckRuns(t, created.ID); !slices.Equal(runs, want) {
		t.Fatalf("checks once the root lists = %v, want %v", runs, want)
	}
}

func TestOpenListSourceKeepsItsPasswordOnlyForTheSameSignIn(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	id := strconv.FormatInt(created.ID, 10)
	update := func(body string) (int, fileSourceSummary) {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := fileSourceCRUDRequest(http.MethodPatch, "/api/file-sources/"+id, body, actor)
		request.SetPathValue("id", id)
		server.updateFileSource(recorder, request)
		var summary fileSourceSummary
		_ = json.NewDecoder(recorder.Body).Decode(&summary)
		return recorder.Code, summary
	}
	base := `"displayName":"Example OpenList","sourceType":"openlist","enabled":false,"config":{"rootPath":"/Media"},"endpoint":{"baseUrl":"` + upstream.URL + `"}`

	if code, summary := update(`{` + base + `,"credential":{"username":"reader"}}`); code != http.StatusOK || !summary.Credential.HasPassword {
		t.Fatalf("same sign-in: status = %d, source = %#v", code, summary)
	}
	if code, summary := update(`{` + base + `,"credential":{"username":"another"}}`); code != http.StatusOK || summary.Credential.HasPassword {
		t.Fatalf("changed username: status = %d, source = %#v", code, summary)
	}
	if code, _ := update(`{"displayName":"Example OpenList","sourceType":"kikoeru_compatible","config":{},"endpoint":{"apiUrl":"` + upstream.URL + `"}}`); code != http.StatusBadRequest {
		t.Fatalf("type change status = %d, want 400", code)
	}
}
