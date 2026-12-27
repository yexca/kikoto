package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/library"
)

func TestForYouTemperatureIsSavedPerAccountAndValidated(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	if _, err := db.Exec(`INSERT INTO user_account (id, username, role) VALUES (1, 'synthetic-listener', 'user'), (2, 'synthetic-other', 'user')`); err != nil {
		t.Fatal(err)
	}
	server := NewServer(db, config.Config{})
	as := func(userID int64, request *http.Request) *http.Request {
		return request.WithContext(context.WithValue(request.Context(), currentUserKey, account.User{ID: userID, Role: "user", Permissions: account.PermissionsForRole("user")}))
	}
	patch := func(body string) int {
		response := httptest.NewRecorder()
		server.updateUserPreferences(response, as(1, httptest.NewRequest(http.MethodPatch, "/api/auth/me/preferences", strings.NewReader(body))))
		return response.Code
	}
	temperature := func(userID int64) library.ForYouTemperature {
		t.Helper()
		result, err := server.loadUserPreferences(httptest.NewRequest(http.MethodGet, "/api/auth/me/preferences", nil), userID)
		if err != nil {
			t.Fatal(err)
		}
		return result.ForYouTemperature
	}
	if got := temperature(1); got != library.DefaultForYouTemperature {
		t.Fatalf("default temperature = %d", got)
	}
	if code := patch(`{"forYouTemperature":5}`); code != http.StatusOK {
		t.Fatalf("patch status = %d", code)
	}
	for _, body := range []string{`{"forYouTemperature":0}`, `{"forYouTemperature":6}`, `{"forYouTemperature":"adventurous"}`} {
		if code := patch(body); code != http.StatusBadRequest {
			t.Fatalf("patch %s status = %d", body, code)
		}
	}
	if got, other := temperature(1), temperature(2); got != 5 || other != library.DefaultForYouTemperature {
		t.Fatalf("temperatures = %d, other account %d", got, other)
	}

	for _, body := range []string{`{"columns":["elsewhere"]}`, `{"columns":["maybe_like","maybe_like"]}`, `{"temperature":0}`, `{"temperature":"safe"}`, `{"query":"private"}`} {
		response := httptest.NewRecorder()
		server.drawForYou(response, as(1, httptest.NewRequest(http.MethodPost, "/api/for-you/draw", strings.NewReader(body))))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("draw %s status = %d, body = %s", body, response.Code, response.Body.String())
		}
	}
}

// A draw records its works as shown unless the client says it reports them,
// which the answer confirms with a draw id. The client's reports then count as
// the server's own do.
func TestForYouDrawLeavesImpressionsToAReportingClient(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	if _, err := db.Exec(`
		INSERT INTO user_account (id, username, role) VALUES (1, 'synthetic-listener', 'user');
		INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder');
		INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000001', 'Example One'), (2, 'RJ00000002', 'Example Two');
		INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability) VALUES
			(1, 1, 'local', 'available'), (2, 1, 'local', 'available');
	`); err != nil {
		t.Fatal(err)
	}
	publishRecommendationTestCatalog(t, server)
	post := func(handler http.HandlerFunc, target, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
		response := httptest.NewRecorder()
		handler(response, request.WithContext(context.WithValue(request.Context(), currentUserKey, account.User{ID: 1, Role: "user", Permissions: account.PermissionsForRole("user")})))
		return response
	}
	draw := func(query string) (string, int) {
		t.Helper()
		response := post(server.drawForYou, "/api/for-you/draw"+query, `{"columns":["maybe_like"]}`)
		var result struct {
			DrawID  string `json:"drawId"`
			Columns []struct {
				Items []json.RawMessage `json:"items"`
			} `json:"columns"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || len(result.Columns) != 1 {
			t.Fatalf("draw = %d %s", response.Code, response.Body.String())
		}
		return result.DrawID, len(result.Columns[0].Items)
	}
	impressions := func() int {
		t.Helper()
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM recommendation_event WHERE user_id = 1 AND event_type = 'impression' AND surface = 'for_you' AND context_id = 'maybe_like'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}

	drawID, drawn := draw("?reportImpressions=true")
	if drawID == "" || drawn != 2 || impressions() != 0 {
		t.Fatalf("reporting client: draw id %q, %d works, %d impressions", drawID, drawn, impressions())
	}
	if next, _ := draw("?reportImpressions=true"); next == drawID {
		t.Fatalf("two draws share the id %q", drawID)
	}
	report := post(server.recordRecommendationEvents, "/api/recommendation-events",
		`{"events":[{"workId":1,"eventType":"impression","contextId":"maybe_like","rank":1,"score":50,"surface":"for_you"}]}`)
	if report.Code != http.StatusCreated || impressions() != 1 {
		t.Fatalf("report = %d %s, %d impressions", report.Code, report.Body.String(), impressions())
	}
	if drawID, drawn := draw(""); drawID != "" || impressions() != 1+drawn {
		t.Fatalf("client that does not report: draw id %q, %d works, %d impressions", drawID, drawn, impressions())
	}
}
