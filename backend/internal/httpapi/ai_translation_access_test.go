package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
)

func TestAITranslationTagAcceptanceUsesItsTransaction(t *testing.T) {
	t.Parallel()
	f := newManualOverrideFixture(t, config.Config{})
	if _, err := f.db.Exec("UPDATE work SET age_rating = 'general' WHERE id = ?", f.workID); err != nil {
		t.Fatal(err)
	}
	provider := llmTestProvider(t, f, "https://source.example.invalid", "external", "safe")
	actor := translationActor(t, f.server, f.userID)
	result, err := f.db.Exec("INSERT INTO tag(namespace, normalized_name, display_name) VALUES('metadata', 'example tag', 'Example Tag')")
	if err != nil {
		t.Fatal(err)
	}
	tagID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO metadata_tag(tag_id) VALUES(?)", tagID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO work_tag(work_id, tag_id) VALUES(?, ?)", f.workID, tagID); err != nil {
		t.Fatal(err)
	}
	queued, err := f.server.submitAITranslation(context.Background(), actor, f.workID, aiTranslationRequest{
		Languages: []string{"en-us"}, Categories: []string{"tags"}, ProviderID: provider.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	var itemID int64
	if err := f.db.QueryRow("SELECT id FROM translation_item WHERE workflow_run_id = ? AND category = 'tag'", queued.RunID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("UPDATE translation_item SET state = 'ready', result_text = 'Example translated tag' WHERE id = ?", itemID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), testHangTimeout)
	defer cancel()
	if code, err := f.server.acceptTranslationItem(ctx, actor, itemID); code != "" || err != nil {
		t.Fatalf("accept tag on the single-connection database: %q %v", code, err)
	}
	var state, name string
	if err := f.db.QueryRow("SELECT state FROM translation_item WHERE id = ?", itemID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow("SELECT name FROM metadata_tag_llm_name WHERE tag_id = ? AND language = 'en-us'", tagID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if state != "accepted" || name != "Example translated tag" {
		t.Fatalf("accepted item = %s, tag = %q", state, name)
	}
	// The name translates the tag without changing its identity or the works
	// it belongs to, and a provider name takes priority over it.
	var tags, links int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM tag WHERE namespace = 'metadata'").Scan(&tags); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow("SELECT COUNT(*) FROM work_tag WHERE tag_id = ?", tagID).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if tags != 1 || links != 1 {
		t.Fatalf("translation changed identity or membership: tags = %d, links = %d", tags, links)
	}
	if names, err := metadatatags.LocalizedNames(context.Background(), f.db, []int64{tagID}, []string{"en-us"}); err != nil || names[tagID] != "Example translated tag" {
		t.Fatalf("names = %v %v", names, err)
	}
	if _, err := f.db.Exec("INSERT INTO metadata_tag_provider_name(tag_id, language, name, provider_id) VALUES(?, 'en-us', 'Example official tag', ?)", tagID, f.providerID); err != nil {
		t.Fatal(err)
	}
	if names, err := metadatatags.LocalizedNames(context.Background(), f.db, []int64{tagID}, []string{"en-us"}); err != nil || names[tagID] != "Example official tag" {
		t.Fatalf("names after a provider name = %v %v", names, err)
	}
}

func translationAccessRequest(actor currentUser, id int64) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/translation/runs/"+jsonNumber(id)+"/cancel", nil)
	r.SetPathValue("id", jsonNumber(id))
	return r.WithContext(context.WithValue(r.Context(), currentUserKey, actor))
}

func insertTranslationAccessRun(t *testing.T, f manualOverrideFixture, code, status string, requesterID int64) int64 {
	t.Helper()
	result, err := f.db.Exec(`INSERT INTO workflow_run(workflow_code, display_name, status, trigger_type, input_json)
		VALUES(?, 'Example translation run', ?, 'manual', ?)`, code, status,
		mustJSON(map[string]any{workflowRunRequesterKey: requesterID, "work_id": f.workID}))
	if err != nil {
		t.Fatal(err)
	}
	runID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO workflow_job(workflow_run_id, worker_type, status) VALUES(?, ?, ?)", runID, code, status); err != nil {
		t.Fatal(err)
	}
	return runID
}

// A dialog that shows every view of a work reads them in one request, each
// view in the order asked.
func TestTranslationItemsListSeveralViewsInOrder(t *testing.T) {
	t.Parallel()
	f := newManualOverrideFixture(t, config.Config{})
	runID := insertTranslationAccessRun(t, f, aiTranslationWorkflowCode, "running", f.userID)
	for _, item := range []struct{ category, state string }{
		{"title", "accepted"}, {"description", "failed"}, {"tag", "queued"}, {"file_name", "ready"},
	} {
		if _, err := f.db.Exec(`INSERT INTO translation_item(workflow_run_id, work_id, language, category, dedup_key, state)
			VALUES (?, ?, 'en-us', ?, ?, ?)`, runID, f.workID, item.category, "en-us|"+item.category, item.state); err != nil {
			t.Fatal(err)
		}
	}
	viewer := currentUser{ID: f.userID, Permissions: []string{"library:read", "library:write"}}
	list := func(query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/translation/items?"+query, nil)
		r = r.WithContext(context.WithValue(r.Context(), currentUserKey, viewer))
		response := httptest.NewRecorder()
		f.server.listTranslationItems(response, r)
		return response
	}

	response := list(fmt.Sprintf("view=review&view=active&view=attention&view=history&view=review&workId=%d", f.workID))
	var body struct {
		Items []translationItemResponse `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	states := []string{}
	for _, item := range body.Items {
		states = append(states, item.State)
	}
	if response.Code != http.StatusOK || strings.Join(states, ",") != "ready,queued,failed,accepted" {
		t.Fatalf("items = %d %v", response.Code, states)
	}
	if response := list("view=review&view=everything"); response.Code != http.StatusBadRequest {
		t.Fatalf("unknown view = %d %s", response.Code, response.Body.String())
	}
}

func TestAITranslationCancellationEnforcesFeatureAndOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, code, status string
		own, administrator bool
		permissions        []string
		want               int
	}{
		{name: "own queued translation", code: aiTranslationWorkflowCode, status: "queued", own: true, want: http.StatusOK},
		{name: "own running translation", code: aiTranslationWorkflowCode, status: "running", own: true, want: http.StatusOK},
		{name: "another translator", code: aiTranslationWorkflowCode, status: "running", want: http.StatusForbidden},
		{name: "workflow administrator", code: aiTranslationWorkflowCode, status: "running", administrator: true, want: http.StatusOK},
		{name: "unrelated workflow", code: "local_library_scan", status: "queued", own: true, want: http.StatusNotFound},
		{name: "finished translation", code: aiTranslationWorkflowCode, status: "succeeded", own: true, want: http.StatusConflict},
		{name: "read only", code: aiTranslationWorkflowCode, status: "queued", own: true, permissions: []string{"library:read"}, want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newManualOverrideFixture(t, config.Config{})
			if _, err := f.db.Exec("INSERT INTO user_account(username, display_name, role) VALUES('second-translator', 'Example Translator', 'user')"); err != nil {
				t.Fatal(err)
			}
			var otherID int64
			if err := f.db.QueryRow("SELECT id FROM user_account WHERE username = 'second-translator'").Scan(&otherID); err != nil {
				t.Fatal(err)
			}
			owner := otherID
			if tc.own {
				owner = f.userID
			}
			runID := insertTranslationAccessRun(t, f, tc.code, tc.status, owner)
			actor := currentUser{ID: f.userID, Permissions: []string{"library:write"}}
			if tc.permissions != nil {
				actor.Permissions = tc.permissions
			}
			if tc.administrator {
				actor.Permissions = append(actor.Permissions, "sources:write")
			}
			response := httptest.NewRecorder()
			f.server.cancelAITranslationRun(response, translationAccessRequest(actor, runID))
			if response.Code != tc.want {
				t.Fatalf("cancel = %d %s, want %d", response.Code, response.Body.String(), tc.want)
			}
			var runStatus, jobStatus string
			if err := f.db.QueryRow("SELECT status FROM workflow_run WHERE id = ?", runID).Scan(&runStatus); err != nil {
				t.Fatal(err)
			}
			if err := f.db.QueryRow("SELECT status FROM workflow_job WHERE workflow_run_id = ?", runID).Scan(&jobStatus); err != nil {
				t.Fatal(err)
			}
			wantStatus := tc.status
			if tc.want == http.StatusOK {
				wantStatus = "cancelled"
			}
			if runStatus != wantStatus || jobStatus != wantStatus {
				t.Fatalf("run/job = %s/%s, want %s", runStatus, jobStatus, wantStatus)
			}
		})
	}
}

func TestAITranslationCancellationRejectsAnonymousAndDemo(t *testing.T) {
	t.Parallel()
	for _, mode := range []config.Mode{"", config.ModeDemo} {
		f := newManualOverrideFixture(t, config.Config{Mode: mode})
		runID := insertTranslationAccessRun(t, f, aiTranslationWorkflowCode, "queued", f.userID)
		r := httptest.NewRequest(http.MethodPost, "/api/translation/runs/"+jsonNumber(runID)+"/cancel", nil)
		r.SetPathValue("id", jsonNumber(runID))
		want := http.StatusUnauthorized
		if mode == config.ModeDemo {
			r = translationAccessRequest(currentUser{ID: f.userID, Permissions: []string{"system:admin"}}, runID)
			want = http.StatusForbidden
		}
		response := httptest.NewRecorder()
		f.server.cancelAITranslationRun(response, r)
		if response.Code != want {
			t.Fatalf("mode %q cancel = %d %s, want %d", mode, response.Code, response.Body.String(), want)
		}
		var state string
		if err := f.db.QueryRow("SELECT status FROM workflow_run WHERE id = ?", runID).Scan(&state); err != nil || state != "queued" {
			t.Fatalf("run = %q %v", state, err)
		}
	}
}

func TestAITranslationPermissionDoesNotGrantGeneralWorkflowCancellation(t *testing.T) {
	t.Parallel()
	f := newManualOverrideFixture(t, config.Config{})
	runID := insertTranslationAccessRun(t, f, aiTranslationWorkflowCode, "queued", f.userID)
	actor := currentUser{ID: f.userID, Permissions: []string{"library:write"}}
	response := httptest.NewRecorder()
	f.server.cancelWorkflowRun(response, translationAccessRequest(actor, runID))
	if response.Code != http.StatusForbidden {
		t.Fatalf("general workflow cancellation = %d %s", response.Code, response.Body.String())
	}
	var state string
	if err := f.db.QueryRow("SELECT status FROM workflow_run WHERE id = ?", runID).Scan(&state); err != nil || state != "queued" {
		t.Fatalf("run = %q %v", state, err)
	}
}

func TestAITranslationRunListReportsCancellationPermission(t *testing.T) {
	t.Parallel()
	f := newManualOverrideFixture(t, config.Config{})
	actor := currentUser{ID: f.userID, Permissions: []string{"library:write"}}
	if _, err := f.db.Exec("INSERT INTO user_account(username, display_name, role) VALUES('other-translator', 'Example Translator', 'user')"); err != nil {
		t.Fatal(err)
	}
	var otherID int64
	if err := f.db.QueryRow("SELECT id FROM user_account WHERE username = 'other-translator'").Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	own := insertTranslationAccessRun(t, f, aiTranslationWorkflowCode, "queued", f.userID)
	other := insertTranslationAccessRun(t, f, aiTranslationWorkflowCode, "queued", otherID)
	for _, administrator := range []bool{false, true} {
		viewer := actor
		if administrator {
			viewer.Permissions = append([]string{"sources:write"}, actor.Permissions...)
		}
		r := httptest.NewRequest(http.MethodGet, "/api/translation/runs?view=queued", nil)
		r = r.WithContext(context.WithValue(r.Context(), currentUserKey, viewer))
		response := httptest.NewRecorder()
		f.server.listTranslationRuns(response, r)
		var body struct {
			Runs []translationRunResponse `json:"runs"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil {
			t.Fatalf("list = %d %s", response.Code, response.Body.String())
		}
		if len(body.Runs) != 2 {
			t.Fatalf("runs = %+v", body.Runs)
		}
		for _, run := range body.Runs {
			if want := administrator || run.RunID == own; run.CanCancel != want {
				t.Errorf("run %d canCancel = %v, want %v (other run %d)", run.RunID, run.CanCancel, want, other)
			}
		}
	}
}
