package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/accesspolicy"
	"github.com/yexca/kikoto/backend/internal/outbound"
)

// The routes each kind of account may call, by the lowest one. Add a new route
// to its list, or to none when only an administrator may call it. A route whose
// permission also depends on the request body or on who owns the item is listed
// by what an empty body asks for; its own test covers the rest.
const (
	// Visitors who are not signed in, with anonymous access and anonymous
	// remote browsing on.
	anonymousRoutes = `
GET /api/app-update
GET /api/assets/covers/
GET /api/assets/manual/{file}
POST /api/auth/login
POST /api/auth/logout
GET /api/auth/me
POST /api/auth/setup
GET /api/circles
GET /api/circles/{externalId}
GET /api/library-sources
GET /api/library/migration/public
GET /api/media/{id}/asset
GET /api/media/{id}/download
GET /api/media/{id}/hls/{file}
GET /api/media/{id}/loudness
GET /api/media/{id}/playback
GET /api/media/{id}/stream
GET /api/media/{id}/subtitles/{file}
GET /api/media/{id}/text
GET /api/media/{id}/thumbnail
POST /api/playback/queue/resolve
GET /api/remote-sources/{id}/images/{token}
GET /api/remote-sources/{id}/works
GET /api/remote-sources/{id}/works/{code}
GET /api/remote-sources/{id}/works/{code}/media
GET /api/remote-sources/{id}/works/{code}/text
GET /api/remote-sources/{id}/works/{code}/tracks
GET /api/runtime-settings
GET /api/voice-routes/{routeKey}
GET /api/voices
GET /api/voices/{personId}
GET /api/voices/{personId}/remote-matches
GET /api/voices/{personId}/works
GET /api/works
GET /api/works/{code}/entity-links
GET /api/works/{code}/resolve
GET /api/works/{code}/source-availability
GET /api/works/{id}
GET /api/works/{id}/media
GET /api/works/{id}/recommendation
GET /health
`
	// Every account: reading the library and changing the account's own data.
	signedInRoutes = `
PATCH /api/auth/me
GET /api/auth/me/preferences
PATCH /api/auth/me/preferences
POST /api/auth/media-ticket
PUT /api/circles/{externalId}/tags
PATCH /api/circles/{externalId}/user-state
GET /api/dltree-listings
GET /api/dltree/circles
GET /api/dltree/new
POST /api/dltree/new/seen
GET /api/dltree/picks
GET /api/dltree/summary
GET /api/dltree/types
GET /api/dltree/works
GET /api/events
GET /api/favorite-lists
POST /api/favorite-lists
POST /api/favorite-lists/membership
POST /api/favorite-lists/membership/summary
POST /api/favorite-lists/rule-preview
GET /api/favorite-lists/rule-tags
DELETE /api/favorite-lists/{id}
PATCH /api/favorite-lists/{id}
POST /api/favorite-lists/{id}/convert
POST /api/favorite-lists/{id}/seen
GET /api/favorite-lists/{id}/work-ids
GET /api/favorite-works
POST /api/for-you/draw
GET /api/listening-breakdown
GET /api/listening-calendar
DELETE /api/listening-history
GET /api/listening-history
GET /api/listening-profile
GET /api/listening-sessions
POST /api/listening-sessions
GET /api/listening-statistics
POST /api/lyrics/parse
PATCH /api/media-items/{id}/progress
DELETE /api/media/{id}/lyrics-preference
PUT /api/media/{id}/lyrics-preference
GET /api/metadata-suggestions/circles
GET /api/metadata-suggestions/series
GET /api/metadata-suggestions/voices
GET /api/notifications
POST /api/notifications/clear-succeeded
POST /api/notifications/read
GET /api/notifications/summary
DELETE /api/notifications/{id}
POST /api/playback-reports
GET /api/rankings
GET /api/rankings/{id}
POST /api/rankings/{id}/seen
GET /api/rankings/{id}/snapshots
GET /api/recently-played-works
POST /api/recommendation-events
GET /api/recommendation-telemetry
GET /api/records
GET /api/records/assets/{id}
GET /api/records/assets/{id}/download
PUT /api/records/assets/{id}/favorite
GET /api/records/assets/{id}/hls/{file}
GET /api/records/assets/{id}/playback
GET /api/records/assets/{id}/progress
PUT /api/records/assets/{id}/progress
GET /api/records/assets/{id}/siblings
GET /api/records/assets/{id}/stream
GET /api/records/assets/{id}/subtitle
GET /api/records/assets/{id}/subtitles/{file}
GET /api/records/assets/{id}/thumbnail
GET /api/records/continue
GET /api/records/folders/{id}/artwork/{role}
PUT /api/records/folders/{id}/favorite
GET /api/records/tree
POST /api/remote-sources/{id}/recommendations
GET /api/remote-track-runs/{id}
GET /api/subscriptions
POST /api/subscriptions
GET /api/subscriptions/feed
POST /api/subscriptions/feed/seen
GET /api/subscriptions/feed/unread
GET /api/subscriptions/lookup
DELETE /api/subscriptions/{id}
PATCH /api/subscriptions/{id}
GET /api/tags
GET /api/user-data/export
POST /api/user-data/import
POST /api/user-data/import/preview
POST /api/user-data/kikoeru/account
POST /api/user-data/kikoeru/database
GET /api/user-data/kikoeru/options
GET /api/user-tags
DELETE /api/user-tags/{id}
PATCH /api/user-tags/{id}
POST /api/user-tags/{id}/merge
GET /api/voices/{personId}/alias-candidates
GET /api/voices/{personId}/merges
PUT /api/voices/{personId}/tags
PATCH /api/voices/{personId}/user-state
GET /api/works/{code}/dltree-listings
POST /api/works/{code}/entity-links/resolve
GET /api/works/{id}/cover-candidates
GET /api/works/{id}/favorite-lists
PUT /api/works/{id}/favorite-lists
GET /api/works/{id}/file-display-names
GET /api/works/{id}/manual-overrides
GET /api/works/{id}/metadata-tags
GET /api/works/{id}/playback-cursor
GET /api/works/{id}/resume-queue
PUT /api/works/{id}/tags
PATCH /api/works/{id}/user-state
`
	// Contributors: tracking and caching remote works, and following runs.
	contributorRoutes = `
GET /api/availability-watch
POST /api/availability-watch/track
POST /api/media/{id}/cache
POST /api/rankings/{id}/source-check
POST /api/remote-sources/{id}/works/{code}/cache
POST /api/remote-sources/{id}/works/{code}/sync
POST /api/remote-sources/{id}/works/{code}/track
POST /api/subscriptions/feed/source-check
PATCH /api/workflow-candidates/{id}
POST /api/workflow-candidates/{id}/archived-root-review
POST /api/workflow-candidates/{id}/local-cleanup
GET /api/workflow-definitions
GET /api/workflow-presets
POST /api/workflow-presets/{code}/runs
GET /api/workflow-runs
POST /api/workflow-runs/remote-bulk
GET /api/workflow-runs/{id}
GET /api/workflow-runs/{id}/candidates
GET /api/workflow-runs/{id}/events
GET /api/workflow-runs/{id}/events/stream
GET /api/workflow-runs/{id}/fetch-files
POST /api/workflow-runs/{id}/review
POST /api/workflow-runs/review
GET /api/workflow-status
GET /api/workflow-triggers
POST /api/workflow-triggers
POST /api/works/{code}/dltree-listings
POST /api/works/{code}/source-availability
DELETE /api/works/{id}/tracked-sources/{sourceId}
`
)

type routePatternRecorder []string

func (recorder *routePatternRecorder) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	*recorder = append(*recorder, pattern)
}

// endingRecorder ends the request once its response begins, so an event stream
// does not keep the test waiting.
type endingRecorder struct {
	*httptest.ResponseRecorder
	end context.CancelFunc
}

func (recorder endingRecorder) WriteHeader(status int) {
	recorder.ResponseRecorder.WriteHeader(status)
	recorder.end()
}

func (recorder endingRecorder) Write(body []byte) (int, error) {
	defer recorder.end()
	return recorder.ResponseRecorder.Write(body)
}

var routeParameter = regexp.MustCompile(`\{[^}]+\}`)

// requestRoute calls a route with an empty body as a role, or as a visitor for
// an empty role, and returns the status and API error code.
func (fixture roleBoundaryFixture) requestRoute(role, pattern string) (int, string) {
	method, path, _ := strings.Cut(pattern, " ")
	target := routeParameter.ReplaceAllStringFunc(path, func(name string) string {
		if name == "{code}" {
			return "RJ00000001"
		}
		return "1"
	})
	ctx, end := context.WithCancel(context.Background())
	defer end()
	request := httptest.NewRequestWithContext(ctx, method, target, strings.NewReader("{}"))
	request.Header.Set("Content-Type", "application/json")
	if role != "" {
		request.AddCookie(fixture.cookies[role])
	}
	response := httptest.NewRecorder()
	fixture.handler.ServeHTTP(endingRecorder{ResponseRecorder: response, end: end}, request)
	var payload struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(response.Body.Bytes(), &payload)
	return response.Code, payload.Code
}

// A handler checks its own permission, so one that forgets to would let every
// account call it. This test calls every registered route as each kind of
// account below the one it is for and wants a refusal before anything else,
// also before a missing item or an invalid body.
func TestEveryRouteRefusesAccountsBelowItsAccess(t *testing.T) {
	t.Parallel()
	fixture := newRoleBoundaryFixture(t)
	fixture.server.appUpdateEndpoints.policyFor = func(*url.URL) (*outbound.Policy, error) {
		return nil, errors.New("no outbound requests in this test")
	}
	on := true
	if _, err := fixture.server.accessPolicy.UpdatePolicy(context.Background(), 1, accesspolicy.PolicyUpdate{
		AnonymousAccessEnabled: &on, AnonymousRemoteBrowsingEnabled: &on,
	}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO app_setting (key, value_json) VALUES ('` + recordLibraryEnabledSetting + `', 'true')`,
		// No requester is recorded, so the run is not the contributor's.
		`INSERT INTO workflow_run (id, workflow_code, display_name, status, trigger_type, input_json) VALUES (1, 'remote_work_fetch', 'Fetch RJ00000001', 'failed', 'manual', '{}')`,
	} {
		if _, err := fixture.server.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	var registered routePatternRecorder
	fixture.server.registerRoutes(&registered)

	roles := []string{"", "user", "contributor"}
	access := map[string]int{}
	for level, routes := range []string{anonymousRoutes, signedInRoutes, contributorRoutes} {
		for pattern := range strings.SplitSeq(strings.TrimSpace(routes), "\n") {
			if _, listed := access[pattern]; listed || !slices.Contains(registered, pattern) {
				t.Errorf("%s is listed twice or is not a route", pattern)
			}
			access[pattern] = level
		}
	}
	for _, pattern := range registered {
		level, listed := access[pattern]
		if !listed {
			level = len(roles)
		}
		for _, role := range roles[:level] {
			// The app words a refusal by its code.
			wantStatus, wantCode := http.StatusForbidden, "permission_denied"
			if role == "" {
				wantStatus, wantCode = http.StatusUnauthorized, "authentication_required"
			}
			if status, code := fixture.requestRoute(role, pattern); status != wantStatus || code != wantCode {
				t.Errorf("%s as %q = %d %s, want %d %s: check the permission first, or list the route for this account", pattern, role, status, code, wantStatus, wantCode)
			}
		}
		if listed {
			if status, code := fixture.requestRoute(roles[level], pattern); status == http.StatusUnauthorized || status == http.StatusForbidden {
				t.Errorf("%s as %q = %d %s, but it is listed for this account", pattern, roles[level], status, code)
			}
		}
	}
}
