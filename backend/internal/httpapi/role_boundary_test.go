package httpapi

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
)

type roleBoundaryFixture struct {
	server  *Server
	handler http.Handler
	cookies map[string]*http.Cookie
}

// newRoleBoundaryFixture signs in one real account per role through the
// login route, so requests carry exactly what each role's session grants.
func newRoleBoundaryFixture(t *testing.T) roleBoundaryFixture {
	t.Helper()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{Mode: config.ModeProduction, RootUsername: "root", DataRoot: t.TempDir(), CacheRoot: t.TempDir()})
	createTestAdministrator(t, server, "root", "synthetic-password")
	root, err := server.accountStore.LoadByUsername(context.Background(), "root")
	if err != nil {
		t.Fatal(err)
	}
	fixture := roleBoundaryFixture{server: server, handler: server.Routes(), cookies: map[string]*http.Cookie{}}
	for _, role := range []string{"user", "contributor", "admin"} {
		username := "synthetic-" + role
		if _, err := server.accountStore.CreateManagedUser(context.Background(), account.CreateUserInput{
			Username: username, DisplayName: username, Role: role, Password: "synthetic-password", Enabled: true, ActorUserID: root.ID,
		}); err != nil {
			t.Fatal(err)
		}
		fixture.cookies[role] = loginTestSession(t, fixture.handler, username, "synthetic-password")
	}
	return fixture
}

func (fixture roleBoundaryFixture) request(role, method, target, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(fixture.cookies[role])
	response := httptest.NewRecorder()
	fixture.handler.ServeHTTP(response, request)
	return response
}

func decodeAPIErrorCode(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("status %d body is not JSON (%v): %s", response.Code, err, response.Body.String())
	}
	return payload.Code
}

func assertPermissionDenied(t *testing.T, response *httptest.ResponseRecorder, label string) {
	t.Helper()
	if response.Code != http.StatusForbidden {
		t.Errorf("%s = %d, want 403: %s", label, response.Code, response.Body)
		return
	}
	if code := decodeAPIErrorCode(t, response); code != "permission_denied" {
		t.Errorf("%s error code = %q, want permission_denied: %s", label, code, response.Body)
	}
}

// assertAllowedOutcome verifies that an authorized request reached the handler
// itself (never a 401/403, a 500, or a plain-text ServeMux 404) and produced
// the exact expected status and API error code.
func assertAllowedOutcome(t *testing.T, response *httptest.ResponseRecorder, wantStatus int, wantCode string, label string) {
	t.Helper()
	if response.Code != wantStatus {
		t.Errorf("%s = %d, want %d: %s", label, response.Code, wantStatus, response.Body)
		return
	}
	if wantCode != "" {
		if code := decodeAPIErrorCode(t, response); code != wantCode {
			t.Errorf("%s error code = %q, want %q: %s", label, code, wantCode, response.Body)
		}
		return
	}
	if !json.Valid(response.Body.Bytes()) {
		t.Errorf("%s success response is not valid JSON: %s", label, response.Body)
	}
}

func TestRemoteActionsRequireTrackOrFetchCapability(t *testing.T) {
	t.Parallel()
	fixture := newRoleBoundaryFixture(t)
	// No remote source is configured, so an allowed request reaches the
	// handler and ends in a deterministic status and API error code without
	// making any outbound request.
	routes := []struct {
		method, target, body string
		contributorAllowed   bool
		allowedStatus        int
		allowedCode          string
	}{
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/track", `{}`, true, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/sync", `{"triggerReason":"mark_interest"}`, true, http.StatusNotFound, "not_found"},
		{http.MethodDelete, "/api/works/1/tracked-sources/1", ``, true, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/works/RJ00000001/source-availability", `{}`, true, http.StatusOK, ""},
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/cache", `{"path":"track.mp3"}`, true, http.StatusConflict, "conflict"},
		{http.MethodPost, "/api/media/1/cache", ``, true, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/fetch-plan", `{}`, false, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/fetch", `{}`, false, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/save-plan", `{}`, false, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/remote-sources/1/works/RJ00000001/save", `{}`, false, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/workflow-runs/remote-bulk", `{"action":"track","sourceId":1,"codes":["RJ00000001"]}`, true, http.StatusAccepted, ""},
		{http.MethodPost, "/api/workflow-runs/remote-bulk", `{"action":"fetch","sourceId":1,"codes":["RJ00000001"]}`, false, http.StatusAccepted, ""},
	}
	for _, route := range routes {
		assertPermissionDenied(t, fixture.request("user", route.method, route.target, route.body), "user "+route.method+" "+route.target)
		contributorResponse := fixture.request("contributor", route.method, route.target, route.body)
		if route.contributorAllowed {
			assertAllowedOutcome(t, contributorResponse, route.allowedStatus, route.allowedCode, "contributor "+route.method+" "+route.target)
		} else {
			assertPermissionDenied(t, contributorResponse, "contributor "+route.method+" "+route.target)
		}
		assertAllowedOutcome(t, fixture.request("admin", route.method, route.target, route.body), route.allowedStatus, route.allowedCode, "admin "+route.method+" "+route.target)
	}
}

func TestContributorKeepsNoAdministrativeSurface(t *testing.T) {
	t.Parallel()
	fixture := newRoleBoundaryFixture(t)
	routes := []struct {
		method, target, body string
		adminStatus          int
		adminCode            string
	}{
		{http.MethodDelete, "/api/media/1/local", ``, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/media/cleanup", `{"locationIds":[1]}`, http.StatusBadRequest, "invalid_request"},
		{http.MethodPost, "/api/cache/cleanup", `{}`, http.StatusOK, ""},
		{http.MethodDelete, "/api/cache/transcodes", ``, http.StatusOK, ""},
		{http.MethodPost, "/api/works/1/lyrics-edit/plan", `{}`, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/works/1/lyrics-edit", `{}`, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/workflow-runs/local-scan", `{}`, http.StatusAccepted, ""},
		{http.MethodPost, "/api/workflow-runs/local-media-index", `{}`, http.StatusAccepted, ""},
		{http.MethodPost, "/api/workflow-runs/source-presence-check", `{}`, http.StatusBadRequest, "invalid_request"},
		{http.MethodPost, "/api/rankings/refresh", `{}`, http.StatusConflict, "conflict"},
		{http.MethodPut, "/api/rankings/retention", `{"fullDays":30,"dailyDays":365}`, http.StatusOK, ""},
		{http.MethodPost, "/api/works/1/metadata-sync", `{}`, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/works/1/metadata-preview", `{}`, http.StatusNotFound, "not_found"},
		{http.MethodPost, "/api/works/1/metadata-preview/apply", `{}`, http.StatusNotFound, "not_found"},
		{http.MethodPatch, "/api/works/1/manual-overrides", `{}`, http.StatusNotFound, "not_found"},
		{http.MethodPatch, "/api/settings", `{}`, http.StatusOK, ""},
		{http.MethodPost, "/api/file-sources", `{}`, http.StatusBadRequest, "invalid_request"},
		{http.MethodGet, "/api/users", ``, http.StatusOK, ""},
		{http.MethodPost, "/api/workflow-runs/recover-stale", ``, http.StatusOK, ""},
	}
	for _, route := range routes {
		assertPermissionDenied(t, fixture.request("contributor", route.method, route.target, route.body), "contributor "+route.method+" "+route.target)
		assertAllowedOutcome(t, fixture.request("admin", route.method, route.target, route.body), route.adminStatus, route.adminCode, "admin "+route.method+" "+route.target)
	}
	if response := fixture.request("contributor", http.MethodGet, "/api/workflow-runs", ``); response.Code != http.StatusOK {
		t.Fatalf("contributor run list = %d: %s", response.Code, response.Body)
	}
	assertPermissionDenied(t, fixture.request("user", http.MethodGet, "/api/workflow-runs", ``), "user GET /api/workflow-runs")
}

func TestContributorManagesOnlyRunsItStarted(t *testing.T) {
	t.Parallel()
	fixture := newRoleBoundaryFixture(t)
	contributor, err := fixture.server.accountStore.LoadByUsername(context.Background(), "synthetic-contributor")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := fixture.server.accountStore.LoadByUsername(context.Background(), "synthetic-admin")
	if err != nil {
		t.Fatal(err)
	}
	db := fixture.server.db
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type, input_json) VALUES (1, 'remote_work_fetch', 'Fetch RJ00000001', 'running', 'manual', ?)`, []any{mustJSON(map[string]any{workflowRunRequesterKey: contributor.ID})}},
		{`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type, input_json) VALUES (2, 'remote_work_fetch', 'Fetch RJ00000002', 'running', 'manual', ?)`, []any{mustJSON(map[string]any{workflowRunRequesterKey: admin.ID})}},
		{`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type, input_json) VALUES (3, 'remote_work_fetch', 'Fetch RJ00000003', 'partial', 'manual', ?)`, []any{mustJSON(map[string]any{workflowRunRequesterKey: contributor.ID})}},
		{`INSERT INTO workflow_candidate (id, workflow_run_id, candidate_type, external_key, status, payload_json) VALUES (1, 3, 'local_fetch_merge_cleanup', 'RJ00000003', 'pending', '{}')`, nil},
	} {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	// Another account's run stays visible but cannot be changed.
	if response := fixture.request("contributor", http.MethodGet, "/api/workflow-runs/2", ``); response.Code != http.StatusOK {
		t.Fatalf("contributor view of another run = %d: %s", response.Code, response.Body)
	}
	assertPermissionDenied(t, fixture.request("contributor", http.MethodPost, "/api/workflow-runs/2/cancel", ``), "contributor cancel of another run")
	assertPermissionDenied(t, fixture.request("contributor", http.MethodPost, "/api/workflow-runs/2/retry", ``), "contributor retry of another run")
	if response := fixture.request("contributor", http.MethodPost, "/api/workflow-runs/1/cancel", ``); response.Code != http.StatusOK {
		t.Fatalf("contributor cancel of its own run = %d: %s", response.Code, response.Body)
	}
	if response := fixture.request("admin", http.MethodPost, "/api/workflow-runs/2/cancel", ``); response.Code != http.StatusOK {
		t.Fatalf("admin cancel = %d: %s", response.Code, response.Body)
	}
	// Resolving a Fetch archive review changes local files, which a
	// contributor may not do even for its own run. Run the non-mutating
	// reviews before resolving candidate 1 so admin passes the permission check
	// on every route against the same pending candidate.
	for _, route := range []struct {
		method, target, body string
		adminStatus          int
		adminCode            string
	}{
		{http.MethodPost, "/api/workflow-candidates/1/local-cleanup", `{"action":"delete_files"}`, http.StatusBadRequest, "invalid_request"},
		{http.MethodPost, "/api/workflow-candidates/1/archived-root-review", `{"action":"keep_archived"}`, http.StatusBadRequest, "invalid_request"},
		{http.MethodPatch, "/api/workflow-candidates/1", `{"status":"resolved"}`, http.StatusOK, ""},
	} {
		assertPermissionDenied(t, fixture.request("contributor", route.method, route.target, route.body), "contributor "+route.method+" "+route.target)
		assertAllowedOutcome(t, fixture.request("admin", route.method, route.target, route.body), route.adminStatus, route.adminCode, "admin "+route.method+" "+route.target)
	}
}

// The run lists and the header bell offer a retry exactly where the retry
// endpoint allows it.
func TestRunListsOfferOnlyTheRetriesAnAccountMayMake(t *testing.T) {
	t.Parallel()
	fixture := newRoleBoundaryFixture(t)
	contributor, err := fixture.server.accountStore.LoadByUsername(context.Background(), "synthetic-contributor")
	if err != nil {
		t.Fatal(err)
	}
	const downloadOfItsOwn, downloadOfAnother, scanOfItsOwn, unrecoverable = 1, 2, 3, 4
	for _, run := range []struct {
		id, requester int64
		workflowCode  string
		recoverable   bool
	}{
		{downloadOfItsOwn, contributor.ID, "remote_media_cache", true},
		{downloadOfAnother, contributor.ID + 1000, "remote_media_cache", true},
		{scanOfItsOwn, contributor.ID, "local_library_scan", false},
		{unrecoverable, contributor.ID, "remote_media_cache", false},
	} {
		if _, err := fixture.server.db.Exec(`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type, input_json, finished_at)
			VALUES (?, ?, 'Example run', 'failed', 'manual', ?, CURRENT_TIMESTAMP)`,
			run.id, run.workflowCode, mustJSON(map[string]any{workflowRunRequesterKey: run.requester, "example": run.id})); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.server.db.Exec(`INSERT INTO workflow_job (workflow_run_id, worker_type, status, payload_json, recoverable)
			VALUES (?, ?, 'failed', '{}', ?)`, run.id, run.workflowCode, run.recoverable); err != nil {
			t.Fatal(err)
		}
	}
	type offeredRun struct {
		ID       int64 `json:"id"`
		CanRetry bool  `json:"canRetry"`
	}
	read := func(role, path string, into any) {
		t.Helper()
		response := fixture.request(role, http.MethodGet, path, ``)
		if err := json.Unmarshal(response.Body.Bytes(), into); err != nil || response.Code != http.StatusOK {
			t.Fatalf("%s %s = %d: %s (%v)", role, path, response.Code, response.Body, err)
		}
	}
	offered := func(role string) map[int64]bool {
		t.Helper()
		var page struct {
			Runs []offeredRun `json:"runs"`
		}
		read(role, "/api/workflow-runs?view=attention&pageSize=20", &page)
		result := map[int64]bool{}
		for _, run := range page.Runs {
			result[run.ID] = run.CanRetry
		}
		var summary struct {
			Bell struct {
				NeedsAction struct {
					Items []struct {
						Run offeredRun `json:"run"`
					} `json:"items"`
				} `json:"needsAction"`
			} `json:"bell"`
		}
		read(role, "/api/notifications/summary", &summary)
		inBell := map[int64]bool{}
		for _, item := range summary.Bell.NeedsAction.Items {
			inBell[item.Run.ID] = item.Run.CanRetry
		}
		if !maps.Equal(inBell, result) {
			t.Fatalf("retries the bell offers to %s = %v, the run list %v", role, inBell, result)
		}
		return result
	}
	if got, want := offered("contributor"), (map[int64]bool{downloadOfItsOwn: true, downloadOfAnother: false, scanOfItsOwn: false, unrecoverable: false}); !maps.Equal(got, want) {
		t.Fatalf("retries offered to a contributor = %v, want %v", got, want)
	}
	if got, want := offered("admin"), (map[int64]bool{downloadOfItsOwn: true, downloadOfAnother: true, scanOfItsOwn: true, unrecoverable: false}); !maps.Equal(got, want) {
		t.Fatalf("retries offered to an admin = %v, want %v", got, want)
	}
	assertPermissionDenied(t, fixture.request("contributor", http.MethodPost, "/api/workflow-runs/3/retry", ``), "contributor retry of its own scan")
	if response := fixture.request("contributor", http.MethodPost, "/api/workflow-runs/1/retry", ``); response.Code != http.StatusAccepted {
		t.Fatalf("contributor retry of its own download = %d: %s", response.Code, response.Body)
	}
}

func TestContributorCannotChangeTriggersItCouldNotCreate(t *testing.T) {
	t.Parallel()
	fixture := newRoleBoundaryFixture(t)
	var definitionID, triggerID int64
	if err := fixture.server.db.QueryRow(`SELECT id FROM workflow_definition WHERE code = 'local_library_scan'`).Scan(&definitionID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.db.QueryRow(`SELECT id FROM workflow_trigger WHERE workflow_definition_id = ? ORDER BY id LIMIT 1`, definitionID).Scan(&triggerID); err != nil {
		t.Fatal(err)
	}
	var displayName, triggerType, scheduleJSON, configJSON string
	if err := fixture.server.db.QueryRow(`SELECT display_name, trigger_type, schedule_json, config_json FROM workflow_trigger WHERE id = ?`, triggerID).Scan(&displayName, &triggerType, &scheduleJSON, &configJSON); err != nil {
		t.Fatal(err)
	}
	pause := mustJSON(map[string]any{
		"workflowDefinitionId": definitionID, "displayName": displayName, "triggerType": triggerType,
		"enabled": false, "scheduleJson": scheduleJSON, "configJson": configJSON,
	})
	target := "/api/workflow-triggers/" + mustJSON(triggerID)
	assertPermissionDenied(t, fixture.request("contributor", http.MethodPatch, target, pause), "contributor pause of a local scan trigger")
	assertPermissionDenied(t, fixture.request("contributor", http.MethodDelete, target, ``), "contributor delete of a local scan trigger")
	if response := fixture.request("admin", http.MethodPatch, target, pause); response.Code != http.StatusOK {
		t.Fatalf("admin pause = %d: %s", response.Code, response.Body)
	}
}

func TestContributorRoleAssignment(t *testing.T) {
	t.Parallel()
	if got := strings.Join(account.PermissionsForRole("contributor"), ","); got != "library:read,playback:use,favorites:write,tags:write,workflows:run,remote:track,remote:fetch" {
		t.Fatalf("contributor permissions = %s", got)
	}
	if got := strings.Join(account.PermissionsForRole("user"), ","); got != "library:read,playback:use,favorites:write,tags:write" {
		t.Fatalf("user permissions = %s", got)
	}
	if err := account.ValidateUserWrite(account.User{Role: "admin"}, "contributor", "", false); err != nil {
		t.Fatalf("admin assigning contributor: %v", err)
	}
}
