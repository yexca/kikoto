package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dlsite"
)

// codeCardDLsiteClient answers the products it holds, fails the codes in
// failures, answers no product for any other code, and saves a placeholder
// cover.
type codeCardDLsiteClient struct {
	mu       sync.Mutex
	products map[string]dlsite.Product
	failures map[string]error
	requests map[string]int
}

func (client *codeCardDLsiteClient) FetchProduct(_ context.Context, workno string) (dlsite.Product, error) {
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.requests == nil {
		client.requests = map[string]int{}
	}
	client.requests[workno]++
	if err := client.failures[workno]; err != nil {
		return dlsite.Product{}, err
	}
	product, ok := client.products[workno]
	if !ok {
		return dlsite.Product{}, dlsite.ErrNoProduct
	}
	return product, nil
}

func (client *codeCardDLsiteClient) DownloadCover(_ context.Context, product dlsite.Product, cacheRoot string) (string, error) {
	relative := coverAssetRelativePath(product.WorkNo, ".jpg")
	path := filepath.Join(cacheRoot, "cover", filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return relative, os.WriteFile(path, []byte("synthetic cover"), 0o644)
}

func (client *codeCardDLsiteClient) requestCount(code string) int {
	client.mu.Lock()
	defer client.mu.Unlock()
	return client.requests[code]
}

type folderCardPage struct {
	CardMetadata *struct {
		Pending int `json:"pending"`
		Failed  int `json:"failed"`
	} `json:"cardMetadata"`
	Works []struct {
		RemoteCode  string   `json:"remoteCode"`
		Title       string   `json:"title"`
		Circle      string   `json:"circle"`
		CoverURL    string   `json:"coverUrl"`
		ReleaseDate string   `json:"releaseDate"`
		Tags        []string `json:"tags"`
		VoiceActors []string `json:"voiceActors"`
	} `json:"works"`
}

func listFolderCards(t *testing.T, server *Server, actor account.User, id int64) folderCardPage {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := fileSourceCRUDRequest(http.MethodGet, "/api/remote-sources/"+strconv.FormatInt(id, 10)+"/works?sort=code&direction=asc", "", actor)
	request.SetPathValue("id", strconv.FormatInt(id, 10))
	server.listRemoteSourceWorks(recorder, request)
	var page folderCardPage
	if err := json.NewDecoder(recorder.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestOpenListCardsShowWhatIsKnownAndFillTheRestFromDLsite(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	upstream.dirs["/Media/ASMR"] = append(upstream.dirs["/Media/ASMR"], map[string]any{"name": "RJ00000004 Unlisted", "is_dir": true})
	server, db := newOpenListTestServer(t)
	server.cfg.CacheRoot = t.TempDir()
	dlsiteClient := &codeCardDLsiteClient{products: map[string]dlsite.Product{
		"RJ00000001": {
			WorkNo: "RJ00000001", WorkName: "Synthetic Title", MakerName: "Example Circle", RegistDate: "2026-01-02 00:00:00",
			AgeCategoryString: "adult", Genres: []dlsite.Genre{{Name: "Example Tag"}},
			Creators: dlsite.Creators{"voice_by": {{Name: "Example Voice"}}}, ImageMain: dlsite.Image{URL: "https://img.example.test/cover.jpg"},
		},
	}}
	server.dlsiteClient = dlsiteClient
	// RJ00000002 is a work this library has metadata for.
	if _, err := db.Exec(`INSERT INTO work (id, primary_code, title) VALUES (20, 'RJ00000002', 'Library Title')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json) VALUES (20, 2, 'RJ00000002', '{}')`); err != nil {
		t.Fatal(err)
	}
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	if _, err := db.Exec("UPDATE file_source SET enabled = 1 WHERE id = ?", created.ID); err != nil {
		t.Fatal(err)
	}
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, server, created.ID)

	first := listFolderCards(t, server, actor, created.ID)
	// The two codes nothing describes are being requested.
	if len(first.Works) != 3 || first.CardMetadata == nil || first.CardMetadata.Pending == 0 || first.CardMetadata.Failed != 0 {
		t.Fatalf("first page = %+v", first)
	}
	deadline := time.Now().Add(10 * time.Second)
	for server.codeCards.Pending([]string{"RJ00000001", "RJ00000004"}) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("the card fill did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}

	page := listFolderCards(t, server, actor, created.ID)
	if page.CardMetadata != nil || len(page.Works) != 3 {
		t.Fatalf("page = %+v", page)
	}
	filled, library, unlisted := page.Works[0], page.Works[1], page.Works[2]
	if filled.RemoteCode != "RJ00000001" || filled.Title != "Synthetic Title" || filled.Circle != "Example Circle" ||
		filled.ReleaseDate != "2026-01-02" || strings.Join(filled.Tags, ",") != "Example Tag" ||
		strings.Join(filled.VoiceActors, ",") != "Example Voice" || !strings.HasPrefix(filled.CoverURL, "/api/assets/covers/") {
		t.Fatalf("filled card = %+v", filled)
	}
	if library.RemoteCode != "RJ00000002" || library.Title != "Library Title" {
		t.Fatalf("library card = %+v", library)
	}
	if unlisted.RemoteCode != "RJ00000004" || unlisted.Title != "RJ00000004 Unlisted" || unlisted.CoverURL != "" {
		t.Fatalf("unlisted card = %+v", unlisted)
	}
	// A described work and a code DLsite does not list are never requested
	// again; each filled code was requested once.
	if dlsiteClient.requestCount("RJ00000002") != 0 || dlsiteClient.requestCount("RJ00000001") != 1 || dlsiteClient.requestCount("RJ00000004") != 1 {
		t.Fatalf("requests = %v", dlsiteClient.requests)
	}

	// Cleanup deletes the cards and the cover the fill cached.
	if _, err := db.Exec(`INSERT INTO user_account (id, username, display_name, role) VALUES (1, 'synthetic-admin', 'Admin', 'admin')`); err != nil {
		t.Fatal(err)
	}
	cleanup := httptest.NewRecorder()
	server.cleanupDatabase(cleanup, fileSourceCRUDRequest(http.MethodPost, "/api/maintenance/database/cleanup", `{"tasks":["code_cards"]}`, actor))
	if cleanup.Code != http.StatusOK || !strings.Contains(cleanup.Body.String(), `"removed":2`) {
		t.Fatalf("cleanup status = %d, body = %s", cleanup.Code, cleanup.Body.String())
	}
	cover := filepath.Join(server.cfg.CacheRoot, "cover", filepath.FromSlash(coverAssetRelativePath("RJ00000001", ".jpg")))
	if _, err := os.Stat(cover); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cover after cleanup: %v", err)
	}
}

// A failure that would be the same for every code pauses the card fill
// instead of failing the code, like a rate limit: a refusal of this server's
// network, or no response at all. A failure of one code's request, and a code
// DLsite does not list, are that code's alone.
func TestCodeCardFillPausesOnlyForFailuresOfDLsiteItself(t *testing.T) {
	t.Parallel()
	server, db := newOpenListTestServer(t)
	server.dlsiteClient = &codeCardDLsiteClient{failures: map[string]error{
		"RJ00000002": dlsite.HTTPStatusError{Status: "403 Forbidden", StatusCode: http.StatusForbidden},
		"RJ00000003": fmt.Errorf("%w: %w", dlsite.ErrUnreachable, errors.New("synthetic connection refused")),
		"RJ00000004": errors.New("synthetic malformed product"),
	}}
	for code, pauses := range map[string]bool{"RJ00000002": true, "RJ00000003": true, "RJ00000004": false} {
		err := server.fillCodeCard(context.Background(), code, codecard.FillOptions{})
		if err == nil || errors.Is(err, codecard.ErrProviderUnavailable) != pauses {
			t.Errorf("fillCodeCard(%s) = %v, want a provider pause %v", code, err, pauses)
		}
		// Only the refusal may be the code's own, so only it is checked
		// against another code.
		if refused := errors.Is(err, codecard.ErrProviderRefused); refused != (code == "RJ00000002") {
			t.Errorf("fillCodeCard(%s) = %v, refusal %v", code, err, refused)
		}
	}
	if err := server.fillCodeCard(context.Background(), "RJ00000005", codecard.FillOptions{}); err != nil {
		t.Fatalf("fillCodeCard() of an unlisted code = %v", err)
	}
	var stored int
	if err := db.QueryRow(`SELECT COUNT(*) FROM code_card`).Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("stored cards = %d, err %v; want only the unlisted code's", stored, err)
	}
}
