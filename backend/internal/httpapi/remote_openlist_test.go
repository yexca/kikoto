package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
)

// fakeOpenListServer serves a synthetic OpenList tree that requires a
// sign-in.
type fakeOpenListServer struct {
	*httptest.Server
	dirs     map[string][]map[string]any
	logins   atomic.Int32
	password string
	failRoot atomic.Bool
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
		if fake.failRoot.Load() {
			envelope(w, 500, nil)
			return
		}
		entries, ok := fake.dirs[body.Path]
		if !ok {
			envelope(w, 500, nil)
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

func TestOpenListSourceListsWorkFoldersBelowItsRootAndServesTheirFiles(t *testing.T) {
	upstream := newFakeOpenListServer(t)
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	if created.Config.RootPath != "/Media/ASMR" || created.Catalog || created.Credential == nil || !created.Credential.HasPassword ||
		created.Credential.Username != "reader" || created.Config.Capabilities == nil || len(*created.Config.Capabilities) != 0 {
		t.Fatalf("created = %#v", created)
	}
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(created.ID, 10)

	list := httptest.NewRecorder()
	listRequest := fileSourceCRUDRequest(http.MethodGet, "/api/remote-sources/"+id+"/works?sort=code&direction=asc", "", actor)
	listRequest.SetPathValue("id", id)
	server.listRemoteSourceWorks(list, listRequest)
	var page struct {
		Status string `json:"status"`
		Total  int    `json:"total"`
		Works  []struct {
			Code  string `json:"remoteCode"`
			Title string `json:"title"`
		} `json:"works"`
	}
	if err := json.NewDecoder(list.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if page.Status != "ok" || page.Total != 2 || len(page.Works) != 2 || page.Works[0].Code != "RJ00000001" || page.Works[1].Code != "RJ00000002" {
		t.Fatalf("list status = %d, page = %+v", list.Code, page)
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

	if _, err := server.checkRemoteWorkAvailabilityWithClass(t.Context(), source, "RJ00000003", sourceRequestInteractive); err == nil {
		t.Fatal("a work outside the root was found")
	}
	if upstream.logins.Load() != 1 {
		t.Fatalf("logins = %d, want one session reused", upstream.logins.Load())
	}
}

func TestOpenListSourceOutageIsNotAnAbsence(t *testing.T) {
	upstream := newFakeOpenListServer(t)
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	source, err := server.loadRemoteSourceForUse(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	upstream.failRoot.Store(true)

	_, err = server.checkRemoteWorkAvailabilityWithClass(t.Context(), source, "RJ00000001", sourceRequestInteractive)
	if err == nil || err == errRemoteWorkNotFound {
		t.Fatalf("err = %v, want a failure that is not an absence", err)
	}
}

func TestOpenListSourceKeepsItsPasswordOnlyForTheSameSignIn(t *testing.T) {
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
