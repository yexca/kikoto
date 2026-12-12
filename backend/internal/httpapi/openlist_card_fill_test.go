package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dlsite"
)

type cardFillAnswer struct {
	Cards *openListCardProgress `json:"cards"`
}

func waitOpenListCardFillIdle(t *testing.T, server *Server, id int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for server.codeCards.JobState(id).Running {
		if time.Now().After(deadline) {
			t.Fatal("the card fill did not end")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestOpenListCardFillAsksOnlyForWhatNothingDescribesInTheFolderAsked(t *testing.T) {
	upstream := newFakeOpenListServer(t)
	upstream.dirs["/Media/ASMR"] = append(upstream.dirs["/Media/ASMR"],
		map[string]any{"name": "RJ00000005 Unlisted", "is_dir": true}, map[string]any{"name": "RJ00000006 Carded", "is_dir": true})
	upstream.dirs["/Media/ASMR/Circle"] = append(upstream.dirs["/Media/ASMR/Circle"], map[string]any{"name": "RJ00000004 Fourth", "is_dir": true})
	server, db := newOpenListTestServer(t)
	server.cfg.CacheRoot = t.TempDir()
	product := func(code string) dlsite.Product {
		return dlsite.Product{WorkNo: code, WorkName: "Synthetic " + code, ImageMain: dlsite.Image{URL: "https://img.example.test/" + code + ".jpg"}}
	}
	dlsiteClient := &codeCardDLsiteClient{products: map[string]dlsite.Product{"RJ00000001": product("RJ00000001"), "RJ00000004": product("RJ00000004")}}
	server.dlsiteClient = dlsiteClient
	// RJ00000002 is a work this library has metadata for; RJ00000006 has a card.
	for _, statement := range []string{
		`INSERT INTO work (id, primary_code, title) VALUES (20, 'RJ00000002', 'Library Title')`,
		`INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json) VALUES (20, 2, 'RJ00000002', '{}')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := codecard.Save(t.Context(), db, codecard.Card{Code: "RJ00000006", Status: codecard.StatusFound}, time.Now()); err != nil {
		t.Fatal(err)
	}
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, server, created.ID)
	cards := func() codecard.Coverage {
		t.Helper()
		var answer cardFillAnswer
		recorder := openListIndexCall(t, server.getOpenListIndex, actor, http.MethodGet, created.ID, "", "")
		if err := json.NewDecoder(recorder.Body).Decode(&answer); err != nil || answer.Cards == nil {
			t.Fatalf("index state = %s, %v", recorder.Body.String(), err)
		}
		return answer.Cards.Coverage
	}
	if got := cards(); got != (codecard.Coverage{Codes: 5, Described: 1, Found: 1, Remaining: 3}) {
		t.Fatalf("cards before a fill = %+v", got)
	}

	// One folder, without covers.
	recorder := openListIndexCall(t, server.startOpenListCardFill, actor, http.MethodPost, created.ID, "/card-fills", `{"path":"/Media/ASMR/Circle","cacheCovers":false}`)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("start status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	waitOpenListCardFillIdle(t, server, created.ID)
	var folder struct {
		Cards codecard.Coverage `json:"cards"`
	}
	dir := openListIndexCall(t, server.getOpenListIndexDir, actor, http.MethodGet, created.ID, "/dirs?path=/Media/ASMR/Circle", "")
	if err := json.NewDecoder(dir.Body).Decode(&folder); err != nil || folder.Cards != (codecard.Coverage{Codes: 2, Described: 1, Found: 1}) {
		t.Fatalf("folder cards = %+v, %v", folder.Cards, err)
	}
	if dlsiteClient.requestCount("RJ00000004") != 1 || dlsiteClient.requestCount("RJ00000001") != 0 {
		t.Fatalf("requests after the folder fill = %v", dlsiteClient.requests)
	}
	coverOf := func(code string) string {
		return filepath.Join(server.cfg.CacheRoot, "cover", filepath.FromSlash(coverAssetRelativePath(code, ".jpg")))
	}
	if _, err := os.Stat(coverOf("RJ00000004")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a fill without covers cached one: %v", err)
	}

	// The rest of the source, with covers.
	recorder = openListIndexCall(t, server.startOpenListCardFill, actor, http.MethodPost, created.ID, "/card-fills", `{"cacheCovers":true}`)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("start status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	waitOpenListCardFillIdle(t, server, created.ID)
	if got := cards(); got != (codecard.Coverage{Codes: 5, Described: 1, Found: 3, NotFound: 1}) {
		t.Fatalf("cards after the fills = %+v", got)
	}
	for code, want := range map[string]int{"RJ00000001": 1, "RJ00000002": 0, "RJ00000004": 1, "RJ00000005": 1, "RJ00000006": 0} {
		if got := dlsiteClient.requestCount(code); got != want {
			t.Fatalf("requests of %s = %d, want %d", code, got, want)
		}
	}
	if _, err := os.Stat(coverOf("RJ00000001")); err != nil {
		t.Fatalf("a fill with covers cached none: %v", err)
	}
}
