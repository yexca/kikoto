package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dlsite"
)

// heldDLsiteClient holds the request of one code until release is closed. A
// request is counted when it is asked, before the hold: a stopped job no
// longer reports running while its held request is still out, so a count
// taken once the job reads idle must not depend on that request returning.
type heldDLsiteClient struct {
	*codeCardDLsiteClient
	held     string
	started  chan struct{}
	released chan struct{}
}

func (client *heldDLsiteClient) FetchProduct(ctx context.Context, workno string) (dlsite.Product, error) {
	product, err := client.codeCardDLsiteClient.FetchProduct(ctx, workno)
	if workno == client.held {
		close(client.started)
		<-client.released
	}
	return product, err
}

func TestOpenListAutomaticCardFillAsksOnlyForNewCodesUntilTurnedOff(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	server, _ := newOpenListTestServer(t)
	server.cfg.CacheRoot = t.TempDir()
	client := &heldDLsiteClient{
		codeCardDLsiteClient: &codeCardDLsiteClient{products: map[string]dlsite.Product{
			"RJ00000007": {WorkNo: "RJ00000007", WorkName: "Synthetic RJ00000007"},
		}},
		held: "RJ00000007", started: make(chan struct{}), released: make(chan struct{}),
	}
	server.dlsiteClient = client
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	id := strconv.FormatInt(created.ID, 10)
	save := func(autoFill bool) fileSourceSummary {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := fileSourceCRUDRequest(http.MethodPatch, "/api/file-sources/"+id, `{
			"displayName":"Example OpenList","sourceType":"openlist","enabled":true,
			"config":{"rootPath":"Media/ASMR/","scanDepth":2,"capabilities":["metadata"],
				"autoFillCards":`+strconv.FormatBool(autoFill)+`,"autoFillCovers":true},
			"endpoint":{"baseUrl":"`+upstream.URL+`"},
			"credential":{"username":"reader"}
		}`, actor)
		request.SetPathValue("id", id)
		server.updateFileSource(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("save status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
		var saved fileSourceSummary
		if err := json.NewDecoder(recorder.Body).Decode(&saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	if saved := save(false); saved.Config.AutoFillCards || saved.Config.AutoFillCovers {
		t.Fatalf("a source without automatic fill keeps its cover option: %+v", saved.Config)
	}
	waitOpenListIndexIdle(t, server, created.ID)
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, server, created.ID)
	if saved := save(true); !saved.Config.AutoFillCards || !saved.Config.AutoFillCovers {
		t.Fatalf("saved config = %+v", saved.Config)
	}

	upstream.mu.Lock()
	upstream.dirs["/Media/ASMR/Circle"] = append(upstream.dirs["/Media/ASMR/Circle"],
		map[string]any{"name": "RJ00000007 New", "is_dir": true}, map[string]any{"name": "RJ00000008 Newer", "is_dir": true})
	upstream.mu.Unlock()
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"refresh","path":"/Media/ASMR/Circle"}`)
	select {
	case <-client.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the automatic fill did not ask for the new code")
	}
	cards := func() *openListCardProgress {
		t.Helper()
		var answer cardFillAnswer
		recorder := openListIndexCall(t, server.getOpenListIndex, actor, http.MethodGet, created.ID, "", "")
		if err := json.NewDecoder(recorder.Body).Decode(&answer); err != nil || answer.Cards == nil {
			t.Fatalf("index state = %s, %v", recorder.Body.String(), err)
		}
		return answer.Cards
	}
	if running := cards(); !running.Running || !running.Auto || !running.CacheCovers || running.Left == nil || *running.Left != 2 {
		t.Fatalf("cards while the automatic fill runs = %+v", running)
	}

	save(false)
	close(client.released)
	waitOpenListCardFillIdle(t, server, created.ID)
	if stopped := cards(); stopped.StopReason == nil || *stopped.StopReason != codecard.StopAutoOff {
		t.Fatalf("cards after turning the fill off = %+v", stopped)
	}
	// The codes the index held before have no card either, and were never
	// asked for.
	for code, want := range map[string]int{"RJ00000001": 0, "RJ00000002": 0, "RJ00000007": 1, "RJ00000008": 0} {
		if got := client.requestCount(code); got != want {
			t.Fatalf("requests of %s = %d, want %d", code, got, want)
		}
	}
}

// A restart drops the automatic fill; the server asks again for the codes
// added since the fill was turned on, and never for those added before.
func TestOpenListAutomaticCardFillPicksUpAfterARestartWhatItLeft(t *testing.T) {
	t.Parallel()
	upstream := newFakeOpenListServer(t)
	server, _ := newOpenListTestServer(t)
	client := &codeCardDLsiteClient{products: map[string]dlsite.Product{
		"RJ00000007": {WorkNo: "RJ00000007", WorkName: "Synthetic RJ00000007"},
		"RJ00000008": {WorkNo: "RJ00000008", WorkName: "Synthetic RJ00000008"},
	}}
	server.dlsiteClient = client
	actor := account.User{ID: 1, Role: "admin", Permissions: []string{"sources:write", "library:read"}}
	created := createOpenListSourceForTest(t, server, actor, upstream.URL)
	id := strconv.FormatInt(created.ID, 10)
	save := func(autoFill bool) {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := fileSourceCRUDRequest(http.MethodPatch, "/api/file-sources/"+id, `{
			"displayName":"Example OpenList","sourceType":"openlist","enabled":true,
			"config":{"rootPath":"Media/ASMR/","scanDepth":2,"capabilities":["metadata"],"autoFillCards":`+strconv.FormatBool(autoFill)+`},
			"endpoint":{"baseUrl":"`+upstream.URL+`"},
			"credential":{"username":"reader"}
		}`, actor)
		request.SetPathValue("id", id)
		server.updateFileSource(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("save status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
	}
	addFolder := func(name string) {
		t.Helper()
		upstream.mu.Lock()
		upstream.dirs["/Media/ASMR/Circle"] = append(upstream.dirs["/Media/ASMR/Circle"], map[string]any{"name": name, "is_dir": true})
		upstream.mu.Unlock()
		openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"refresh","path":"/Media/ASMR/Circle"}`)
		waitOpenListIndexIdle(t, server, created.ID)
	}
	save(false)
	waitOpenListIndexIdle(t, server, created.ID)
	openListIndexCall(t, server.startOpenListIndexRun, actor, http.MethodPost, created.ID, "/runs", `{"action":"continue"}`)
	waitOpenListIndexIdle(t, server, created.ID)
	// Added while the automatic fill is off.
	addFolder("RJ00000007 Before")
	save(true)

	// The fill an index run starts reads codeCards under this lock, and may
	// still be reading it once the run reports idle.
	swapCodeCards := func(filler *codecard.Filler) {
		server.remoteSourceConfigMu.Lock()
		defer server.remoteSourceConfigMu.Unlock()
		server.codeCards = filler
	}

	// A fill that cannot start, as during a shutdown, drops what it was
	// handed.
	running := server.codeCards
	swapCodeCards(codecard.NewFiller(func(func(context.Context)) bool { return false }, server.fillCodeCard, codeCardPause))
	addFolder("RJ00000008 After")
	if client.requestCount("RJ00000008") != 0 {
		t.Fatal("a fill that could not start asked for a code")
	}

	// After the restart, the startup hands the fill what it left.
	swapCodeCards(running)
	source, err := server.loadRemoteSourceForUse(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	server.autoFillOpenListCards(context.Background(), openListScope(source))
	deadline := time.Now().Add(10 * time.Second)
	for client.requestCount("RJ00000008") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the fill did not ask for the code it left")
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitOpenListCardFillIdle(t, server, created.ID)
	for code, want := range map[string]int{"RJ00000001": 0, "RJ00000002": 0, "RJ00000007": 0, "RJ00000008": 1} {
		if got := client.requestCount(code); got != want {
			t.Fatalf("requests of %s = %d, want %d", code, got, want)
		}
	}
}
