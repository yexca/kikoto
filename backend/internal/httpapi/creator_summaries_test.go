package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func TestListCirclesPagesSummariesWithLatestKnownWork(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	statements := []string{
		"INSERT INTO party (id, display_name) VALUES (1, 'Alpha circle'), (2, 'Beta circle')",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT 1, id, 'maker_id', 'RG00001' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT 2, id, 'maker_id', 'RG00002' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id, is_primary) SELECT 1, id, 'maker_id', 'RG00003', 1 FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO work (id, primary_code, title, release_date) VALUES (1, 'RJ00000001', 'Older work', '2024-01-01'), (2, 'RJ00000002', 'Latest work', '2025-02-03')",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) SELECT 1, id, 'RJ00000001', 'Older work', '2024-01-01' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) SELECT 1, id, 'RJ00000002', 'Latest work', '2025-02-03' FROM metadata_provider WHERE code = 'dlsite'",
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	server := &Server{db: db, libraryStore: library.NewStore(db)}
	request := httptest.NewRequest(http.MethodGet, "/api/circles?page=1&pageSize=1", nil)
	response := httptest.NewRecorder()
	server.listCircles(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var page circleSummaryPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || page.Page != 1 || page.PageSize != 1 || len(page.Circles) != 1 {
		t.Fatalf("page = %+v, want first of two circles", page)
	}
	if page.Circles[0].ExternalID != "RG00003" {
		t.Fatalf("external id = %q, want preferred identity of the merged circle", page.Circles[0].ExternalID)
	}
	latest := page.Circles[0].LatestWork
	if latest == nil || latest.PrimaryCode != "RJ00000002" || latest.Title != "Latest work" {
		t.Fatalf("latestWork = %+v, want latest release", latest)
	}
}

// The circle list aggregates every circle at once; its IN lists must stay under
// SQLite's 32766 bound-parameter limit however many circles exist.
func TestListCirclesLoadsMoreCirclesThanOneStatementCanBind(t *testing.T) {
	t.Parallel()
	if raceEnabled {
		t.Skip("the bind limit is a property of row volume, which the race detector slows many times over; the uninstrumented run checks it")
	}
	db := openMigratedTestDB(t)
	const circles = 32800
	for _, statement := range []string{
		"INSERT INTO user_account (id, username, role) VALUES (1, 'listener', 'user')",
		`WITH RECURSIVE ordinal(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM ordinal WHERE n + 1 < 32800)
		INSERT INTO party (id, display_name) SELECT n + 1, 'Example Circle ' || n FROM ordinal`,
		`INSERT INTO party_external_id (party_id, provider_id, id_type, external_id)
		SELECT party.id, provider.id, 'maker_id', printf('RG%08d', party.id - 1)
		FROM party CROSS JOIN metadata_provider AS provider WHERE provider.code = 'dlsite'`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	server := &Server{db: db, libraryStore: library.NewStore(db)}
	request := httptest.NewRequest(http.MethodGet, "/api/circles?pageSize=1", nil)
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, currentUser{ID: 1}))
	response := httptest.NewRecorder()
	server.listCircles(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var page circleSummaryPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != circles {
		t.Fatalf("total = %d, want %d", page.Total, circles)
	}
}

func TestCircleDetailReadDoesNotQueueARefreshWorkflow(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	statements := []string{
		"INSERT INTO party (id, display_name) VALUES (1, 'Example Circle')",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT 1, id, 'maker_id', 'RG00001' FROM metadata_provider WHERE code = 'dlsite'",
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	server := NewServer(db, config.Config{})
	if _, err := db.Exec(`INSERT INTO app_setting (key, value_json) VALUES ('anonymous_access_enabled', 'true')`); err != nil {
		t.Fatal(err)
	}
	if err := server.LoadAccessPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/circles/RG00001", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("detail GET status = %d, body = %s", response.Code, response.Body.String())
	}
	var runCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM workflow_run WHERE workflow_code = 'circle_metadata_refresh'").Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if runCount != 0 {
		t.Fatalf("detail GET created %d workflows, want none", runCount)
	}

	response = httptest.NewRecorder()
	legacyRequest := httptest.NewRequest(http.MethodPost, "/api/circles/RG00001/auto-refresh", nil)
	legacyRequest = legacyRequest.WithContext(context.WithValue(legacyRequest.Context(), currentUserKey, currentUser{ID: 1}))
	server.Routes().ServeHTTP(response, legacyRequest)
	if response.Code != http.StatusNotFound {
		t.Fatalf("legacy auto-refresh status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func circleSourceTagsOf(t *testing.T, server *Server, code string) []circleSourceStat {
	t.Helper()
	data, err := server.loadCreatorWorkData(context.Background(), 0, []creatorWorkRef{{Code: code}})
	if err != nil {
		t.Fatal(err)
	}
	return circleWorkSourceTags(data.source(code), nil)
}

func TestCircleWorkSourceTagsUsesAnEmptyArrayWhenNoSourceExists(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := &Server{db: db, libraryStore: library.NewStore(db)}

	tags := circleSourceTagsOf(t, server, "RJ00000000")
	if tags == nil {
		t.Fatal("source tags = nil, want an empty slice")
	}
	if len(tags) != 0 {
		t.Fatalf("source tags = %+v, want empty", tags)
	}
}

func TestCircleWorkSourceTagsKeepNotFoundAnswersWithoutMarkingRemote(t *testing.T) {
	db := openMigratedTestDB(t)
	server := &Server{db: db, libraryStore: library.NewStore(db)}
	for _, statement := range []string{
		`INSERT INTO file_source (id, code, display_name, source_type, enabled) VALUES
			(1, 'example_remote', 'Example Remote', 'kikoeru_compatible', 1),
			(2, 'example_second', 'Example Second', 'kikoeru_compatible', 1),
			(3, 'example_disabled', 'Example Disabled', 'kikoeru_compatible', 0)`,
		`INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000030', 'Missing Work'), (2, 'RJ00000031', 'Found Work')`,
		`INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability) VALUES
			(1, 1, 'source', 'missing'), (1, 2, 'source', 'unknown'), (1, 3, 'source', 'missing'),
			(2, 1, 'source', 'missing'), (2, 2, 'source', 'available')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	missing := circleSourceTagsOf(t, server, "RJ00000030")
	statuses := map[int64]string{}
	for _, tag := range missing {
		if tag.SourceID != nil {
			statuses[*tag.SourceID] = tag.Status
		}
	}
	if len(missing) != 2 || statuses[1] != "not_found" || statuses[2] != "unknown" {
		t.Fatalf("source tags = %+v, want not_found and unknown answers of the enabled sources", missing)
	}
	if _, remote := circleCatalogSourceFlags(missing); remote {
		t.Fatal("a work no source has is marked remote")
	}

	found := circleSourceTagsOf(t, server, "RJ00000031")
	if _, remote := circleCatalogSourceFlags(found); !remote {
		t.Fatalf("source tags = %+v, want the available source to mark the work remote", found)
	}
}

func TestLoadVoiceSummariesIncludesLatestKnownWork(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	statements := []string{
		"INSERT INTO work (id, primary_code, title, release_date) VALUES (1, 'RJ00000001', 'Older voice work', '2024-01-01'), (2, 'RJ00000002', 'Latest voice work', '2025-02-03')",
		"INSERT INTO person (id, display_name) VALUES (1, 'Example voice')",
		"INSERT INTO work_credit (work_id, person_id, role, source) VALUES (1, 1, 'voice_actor', 'test'), (2, 1, 'voice_actor', 'test')",
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	summaries, err := (&Server{db: db, libraryStore: library.NewStore(db)}).loadVoiceSummaries(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 || summaries[0].LatestWork == nil || summaries[0].LatestWork.PrimaryCode != "RJ00000002" {
		t.Fatalf("summaries = %+v, want latest voice work", summaries)
	}
}

func TestLoadCircleAvailableWorksCountsCanonicalUnionOnce(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	statements := []string{
		"INSERT INTO party (id, display_name) VALUES (1, 'Example Circle')",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT 1, id, 'maker_id', 'RG00001' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO metadata_provider (code, display_name) VALUES ('kikoeru_source_example_remote_a', 'Example Remote A')",
		"INSERT INTO file_source (id, code, display_name, source_type, priority, enabled) VALUES (11, 'example_local', 'Example Local', 'local_scan', 10, 1), (12, 'example_remote_a', 'Example Remote A', 'kikoeru_compatible', 20, 1)",
		"INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000001', 'Example Work 1'), (2, 'RJ00000002', 'Example Work 2')",
		"INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (1, 1, 'RJ00000001')",
		"INSERT INTO work_edition (work_id, logical_work_id, primary_code, base_code, is_canonical) VALUES (1, 1, 'RJ00000001', 'RJ00000001', 1), (2, 1, 'RJ00000002', 'RJ00000001', 0)",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title) SELECT 1, id, 'RJ00000001', 'Example Work 1' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title) SELECT 1, id, 'RJ00000002', 'Example Work 2' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title) SELECT 1, id, 'RJ00000003', 'Example Work 3' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title) SELECT 1, id, 'RJ00000002', 'Example Work 2' FROM metadata_provider WHERE code = 'kikoeru_source_example_remote_a'",
		"INSERT INTO media_item (id, work_id, kind, title) VALUES (1, 1, 'audio', 'Example Track')",
		"INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, availability) VALUES (1, 1, 11, 'local', 'Library/RJ00000001/track.mp3', 'available'), (2, 1, 12, 'cache', 'cache/RJ00000001/track.mp3', 'available')",
		"INSERT INTO work_source_presence (work_id, file_source_id, presence_type, remote_code, availability) VALUES (2, 12, 'source', 'RJ00000002', 'available')",
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	server := &Server{db: db, libraryStore: library.NewStore(db)}
	available, err := server.loadCircleAvailableWorks(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if available != 1 {
		t.Fatalf("available works = %d, want one canonical work across editions and sources", available)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/circles", nil)
	response := httptest.NewRecorder()
	server.listCircles(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var page circleSummaryPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Circles) != 1 {
		t.Fatalf("circles = %+v, want one circle", page.Circles)
	}
	summary := page.Circles[0]
	if summary.CatalogWorks != 2 || summary.PlayableWorks != 1 || summary.MissingWorks != 1 {
		t.Fatalf("summary = %+v, want catalog 2, available 1, and missing 1", summary)
	}
	if page.CatalogWorks != 2 || page.AvailableWorks != 1 {
		t.Fatalf("page totals = %+v, want catalog 2 and available 1", page)
	}
}

// Favorite and tag filters select creators before their counts and latest works
// are read; the selected creators must still be fully summarized.
func TestFavoriteCreatorFiltersStillSummarizeTheSelectedCreators(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	for _, statement := range []string{
		"INSERT INTO user_account (id, username, role) VALUES (1, 'listener', 'user')",
		"INSERT INTO party (id, display_name) VALUES (1, 'Example Circle 1'), (2, 'Example Circle 2')",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT 1, id, 'maker_id', 'RG00000001' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT 2, id, 'maker_id', 'RG00000002' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO work (id, primary_code, title, release_date) VALUES (1, 'RJ00000001', 'Example Work 1', '2024-01-01'), (2, 'RJ00000002', 'Example Work 2', '2025-02-03')",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) SELECT 1, id, 'RJ00000001', 'Example Work 1', '2024-01-01' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) SELECT 2, id, 'RJ00000002', 'Example Work 2', '2025-02-03' FROM metadata_provider WHERE code = 'dlsite'",
		"INSERT INTO user_party_state (user_id, party_id, favorite) VALUES (1, 2, 1)",
		"INSERT INTO person (id, display_name) VALUES (1, 'Example Voice 1'), (2, 'Example Voice 2')",
		"INSERT INTO work_credit (work_id, person_id, role, source) VALUES (1, 1, 'voice_actor', 'test'), (2, 2, 'voice_actor', 'test')",
		"INSERT INTO user_person_state (user_id, person_id, favorite) VALUES (1, 2, 1)",
		"INSERT INTO user_person_tag (id, user_id, name) VALUES (1, 1, 'Example Tag')",
		"INSERT INTO user_person_tag_assignment (user_id, person_id, user_person_tag_id) VALUES (1, 1, 1)",
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	server := &Server{db: db, libraryStore: library.NewStore(db)}
	get := func(path string, handler func(http.ResponseWriter, *http.Request), out any) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request = request.WithContext(context.WithValue(request.Context(), currentUserKey, currentUser{ID: 1}))
		response := httptest.NewRecorder()
		handler(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", path, response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}

	var circles circleSummaryPage
	get("/api/circles?filter=favorite", server.listCircles, &circles)
	if circles.Total != 1 || len(circles.Circles) != 1 || circles.Circles[0].ExternalID != "RG00000002" {
		t.Fatalf("favorite circles = %+v, want only RG00000002", circles)
	}
	if circle := circles.Circles[0]; circle.CatalogWorks != 1 || circle.LatestWork == nil || circle.LatestWork.PrimaryCode != "RJ00000002" {
		t.Fatalf("favorite circle = %+v, want its catalog count and latest work", circle)
	}
	if circles.CatalogWorks != 1 {
		t.Fatalf("page catalog works = %d, want the favorite circle's only", circles.CatalogWorks)
	}

	var voices voiceSummaryPage
	get("/api/voices?filter=favorite", server.listVoices, &voices)
	if voices.Total != 1 || len(voices.Voices) != 1 || voices.Voices[0].PersonID != 2 {
		t.Fatalf("favorite voices = %+v, want only person 2", voices)
	}
	if voice := voices.Voices[0]; voice.KnownWorks != 1 || voice.LatestWork == nil || voice.LatestWork.PrimaryCode != "RJ00000002" || voice.SyncState == "" {
		t.Fatalf("favorite voice = %+v, want its counts, latest work, and sync state", voice)
	}
	if len(voices.TagOptions) != 1 || voices.TagOptions[0] != "Example Tag" {
		t.Fatalf("tag options = %v, want the tags of every voice actor", voices.TagOptions)
	}

	get("/api/voices?tag=Example%20Tag", server.listVoices, &voices)
	if voices.Total != 1 || voices.Voices[0].PersonID != 1 || voices.Voices[0].LatestWork == nil {
		t.Fatalf("tagged voices = %+v, want person 1 with its latest work", voices)
	}
}

// The circle list reads counts and latest works only for the circles a step
// needs, and reads media locations differently for a page than for the whole
// library. Every filter must still page over the right circles, total all of
// them, and return each one complete.
func TestCircleFiltersReturnCompleteCirclesAndTotals(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder'), (2, 'example_remote_a', 'Example Remote A', 'kikoeru_compatible')")
	// Each circle has one work, and the kinds repeat every four circles: a
	// local work, a cached one, one a remote source lists, and a missing one.
	const circles = circlePageMaxSize + 8
	for id := 1; id <= circles; id++ {
		code, title := testfixture.WorkCodeAt(id), fmt.Sprintf("Example Work %03d", id)
		exec("INSERT INTO party (id, display_name) VALUES (?, ?)", id, fmt.Sprintf("Example Circle %03d", id))
		exec("INSERT INTO party_external_id (party_id, provider_id, id_type, external_id) SELECT ?, id, 'maker_id', ? FROM metadata_provider WHERE code = 'dlsite'", id, fmt.Sprintf("RG%08d", id))
		exec("INSERT INTO work (id, primary_code, title, release_date) VALUES (?, ?, ?, '2025-02-03')", id, code, title)
		exec("INSERT INTO work_party (work_id, party_id, role, source) VALUES (?, ?, 'circle', 'dlsite_snapshot')", id, id)
		exec("INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) SELECT ?, id, ?, ?, '2025-02-03' FROM metadata_provider WHERE code = 'dlsite'", id, code, title)
		switch id % 4 {
		case 1, 2:
			locationType := map[int]string{1: "local", 2: "cache"}[id%4]
			for track := range 2 {
				mediaID := id*10 + track
				exec("INSERT INTO media_item (id, work_id, kind, title) VALUES (?, ?, 'audio', 'Example Track')", mediaID, id)
				exec("INSERT INTO media_file_location (media_item_id, file_source_id, location_type, path, availability) VALUES (?, 1, ?, ?, 'available')", mediaID, locationType, fmt.Sprintf("Library/%s/track-%d.mp3", code, track))
			}
		case 3:
			exec("INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability) VALUES (?, 2, 'source', 'available')", id)
		}
	}
	// Only circle 5 was ever pulled, too long ago to be fresh.
	exec("INSERT INTO party_catalog_refresh_state (party_id, provider_code, last_success_at) VALUES (5, 'dlsite', '2020-01-01 00:00:00')")
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db}
	for _, test := range []struct {
		query     string
		total     int
		available int
		first     int
	}{
		{"", 108, 81, 1},
		{"filter=available", 81, 81, 1},
		{"filter=local", 27, 27, 1},
		{"filter=remote", 54, 54, 2},
		{"filter=missing", 27, 0, 4},
		{"filter=attention", 1, 1, 5},
		{"filter=never", 107, 80, 1},
		{"q=Example%20Circle%20107", 1, 1, 107},
		{"q=Example%20Work%20106", 1, 1, 106},
		{"q=Example%20Work%2010&filter=local", 2, 2, 101},
	} {
		response := httptest.NewRecorder()
		server.listCircles(response, httptest.NewRequest(http.MethodGet, "/api/circles?pageSize=3&"+test.query, nil))
		var page circleSummaryPage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total != test.total || page.CatalogWorks != test.total || page.AvailableWorks != test.available {
			t.Errorf("%q totals = %d circles, %d catalog, %d available; want %d, %d, %d", test.query, page.Total, page.CatalogWorks, page.AvailableWorks, test.total, test.total, test.available)
		}
		if len(page.Circles) != min(3, test.total) || page.Circles[0].ID != int64(test.first) {
			t.Fatalf("%q circles = %+v, want a page starting at circle %d", test.query, page.Circles, test.first)
		}
		for _, circle := range page.Circles {
			local, remote, missing := 0, 0, 0
			switch circle.ID % 4 {
			case 1:
				local = 1
			case 2, 3:
				remote = 1
			default:
				missing = 1
			}
			if circle.LocalWorks != local || circle.RemoteWorks != remote || circle.MissingWorks != missing || circle.PlayableWorks != 1-missing || len(circle.SourceSummaries) != local+remote {
				t.Errorf("%q circle %d = %+v, want local %d, remote %d, missing %d", test.query, circle.ID, circle, local, remote, missing)
			}
			if circle.LatestWork == nil || circle.LatestWork.PrimaryCode != testfixture.WorkCodeAt(int(circle.ID)) {
				t.Errorf("%q circle %d latest work = %+v, want its own work", test.query, circle.ID, circle.LatestWork)
			}
		}
	}
}

// The voice list reads every voice actor in one statement. Its union of credited
// and catalog works must be built once, not re-run for each person.
func TestVoiceSummaryQueryBuildsWorkRootsOnce(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	query, args := voiceSummaryQuery(0, 0, library.DemoVoiceFilter{})
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	materialized := false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if detail == "MATERIALIZE voice_work_roots" {
			materialized = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !materialized {
		t.Fatal("voice_work_roots is not materialized; the person join re-runs it per person")
	}
}
