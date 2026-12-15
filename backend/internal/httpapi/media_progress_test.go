package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
)

func TestUpdateMediaProgressUpsertsCanonicalWorkCursorWithLocationIdentity(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	userResult, err := db.Exec("INSERT INTO user_account (username, display_name, role) VALUES ('progress-user', 'Progress User', 'user')")
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	if _, err := db.Exec(`
		INSERT INTO work (id, primary_code, title) VALUES
			(701, 'RJ00000000', 'Canonical work'),
			(702, 'RJ00000001', 'Translated work');
		INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (700, 701, 'RJ00000000');
		INSERT INTO work_edition (work_id, logical_work_id, primary_code, is_canonical) VALUES
			(701, 700, 'RJ00000000', 1),
			(702, 700, 'RJ00000001', 0);
		INSERT INTO file_source (id, code, display_name, source_type) VALUES
			(711, 'example_remote', 'Example Remote', 'kikoeru_compatible');
		INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES
			(721, 702, 'audio', 'Translated track', 'progress-track');
		INSERT INTO media_file_location (
			id, media_item_id, file_source_id, location_type, path, stream_url, availability
		) VALUES (731, 721, 711, 'remote_stream', 'RJ00000001/track.mp3', 'https://example.invalid/track.mp3', 'remote');
	`); err != nil {
		t.Fatal(err)
	}
	user := account.User{ID: userID, Username: "progress-user", Role: "user", Permissions: account.PermissionsForRole("user")}

	response := patchMediaProgress(t, server, user, 721, `{"locationId":731,"positionSeconds":120,"durationSeconds":100,"completed":false}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var progress mediaProgressResponse
	if err := json.Unmarshal(response.Body.Bytes(), &progress); err != nil {
		t.Fatal(err)
	}
	if progress.WorkID != 701 || progress.MediaWorkID != 702 || progress.MediaItemID != 721 || progress.PositionSeconds != 100 || progress.DurationSeconds == nil || *progress.DurationSeconds != 100 {
		t.Fatalf("progress = %#v", progress)
	}
	if progress.FileSourceID == nil || *progress.FileSourceID != 711 || progress.LocationID == nil || *progress.LocationID != 731 || progress.LocationType != "remote_stream" {
		t.Fatalf("location identity = %#v", progress)
	}

	response = patchMediaProgress(t, server, user, 721, `{"locationId":731,"positionSeconds":45,"durationSeconds":100,"completed":true}`)
	if response.Code != http.StatusOK {
		t.Fatalf("completion status = %d, body = %s", response.Code, response.Body.String())
	}
	var stored struct {
		WorkID          int64
		MediaItemID     int64
		FileSourceID    int64
		LocationID      int64
		LocationType    string
		PositionSeconds float64
		Completed       bool
	}
	if err := db.QueryRow(`
		SELECT work_id, media_item_id, file_source_id, location_id, location_type,
			position_seconds, completed
		FROM user_work_playback_cursor
		WHERE user_id = ?
	`, userID).Scan(
		&stored.WorkID, &stored.MediaItemID, &stored.FileSourceID,
		&stored.LocationID, &stored.LocationType, &stored.PositionSeconds, &stored.Completed,
	); err != nil {
		t.Fatal(err)
	}
	var cursorCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM user_work_playback_cursor WHERE user_id = ?", userID).Scan(&cursorCount); err != nil {
		t.Fatal(err)
	}
	if cursorCount != 1 || stored.WorkID != 701 || stored.MediaItemID != 721 || stored.FileSourceID != 711 || stored.LocationID != 731 || stored.LocationType != "remote_stream" || stored.PositionSeconds != 45 || !stored.Completed {
		t.Fatalf("stored cursor = %#v", stored)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/works/702/playback-cursor", nil)
	request.SetPathValue("id", "702")
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, user))
	response = httptest.NewRecorder()
	server.getWorkPlaybackCursor(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("cursor status = %d, body = %s", response.Code, response.Body.String())
	}
	var cursorResponse struct {
		Cursor *workProgressSummary `json:"cursor"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &cursorResponse); err != nil {
		t.Fatal(err)
	}
	if cursorResponse.Cursor == nil || cursorResponse.Cursor.WorkID == nil || *cursorResponse.Cursor.WorkID != 701 || cursorResponse.Cursor.MediaWorkID == nil || *cursorResponse.Cursor.MediaWorkID != 702 || cursorResponse.Cursor.MediaItemID == nil || *cursorResponse.Cursor.MediaItemID != 721 || !cursorResponse.Cursor.Completed {
		t.Fatalf("cursor response = %#v", cursorResponse.Cursor)
	}
}

func TestUpdateMediaProgressRejectsLocationFromAnotherMediaItemWithoutReplacingCursor(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	userResult, err := db.Exec("INSERT INTO user_account (username, display_name, role) VALUES ('location-user', 'Location User', 'user')")
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	if _, err := db.Exec(`
		INSERT INTO work (id, primary_code, title) VALUES (741, 'RJ00000002', 'Location work');
		INSERT INTO file_source (id, code, display_name, source_type) VALUES (742, 'local-test', 'Local test', 'local');
		INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES
			(743, 741, 'audio', 'First', 'first'),
			(744, 741, 'audio', 'Second', 'second');
		INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, availability) VALUES
			(745, 743, 742, 'local', 'first.mp3', 'available'),
			(746, 744, 742, 'local', 'second.mp3', 'available');
	`); err != nil {
		t.Fatal(err)
	}
	user := account.User{ID: userID, Username: "location-user", Role: "user", Permissions: account.PermissionsForRole("user")}

	response := patchMediaProgress(t, server, user, 743, `{"locationId":745,"positionSeconds":10,"durationSeconds":100,"completed":false}`)
	if response.Code != http.StatusOK {
		t.Fatalf("initial status = %d, body = %s", response.Code, response.Body.String())
	}
	response = patchMediaProgress(t, server, user, 743, `{"locationId":746,"positionSeconds":20,"durationSeconds":100,"completed":false}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid location status = %d, body = %s", response.Code, response.Body.String())
	}
	var locationID int64
	var position float64
	if err := db.QueryRow("SELECT location_id, position_seconds FROM user_work_playback_cursor WHERE user_id = ? AND work_id = 741", userID).Scan(&locationID, &position); err != nil {
		t.Fatal(err)
	}
	if locationID != 745 || position != 10 {
		t.Fatalf("cursor changed to location %d at %v", locationID, position)
	}
}

func TestUpdateMediaProgressReturnsNotFoundWithoutCreatingCursor(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	userResult, err := db.Exec("INSERT INTO user_account (username, display_name, role) VALUES ('missing-progress-user', 'Missing Progress User', 'user')")
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	user := account.User{ID: userID, Username: "missing-progress-user", Role: "user", Permissions: account.PermissionsForRole("user")}

	response := patchMediaProgress(t, server, user, 999, `{"positionSeconds":10,"durationSeconds":100,"completed":false}`)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM user_work_playback_cursor WHERE user_id = ?", userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("cursor rows = %d", count)
	}
}

func TestCanceledMediaProgressPersistenceDoesNotBlockTheNextWriter(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	userResult, err := db.Exec("INSERT INTO user_account (username, display_name, role) VALUES ('cancel-progress-user', 'Cancel Progress User', 'user')")
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	if _, err := db.Exec(`
		INSERT INTO work (id, primary_code, title) VALUES (801, 'TEST-WORK-CANCEL-001', 'Cancellation work');
		INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES (802, 801, 'audio', 'Track', 'cancel-progress-track');
	`); err != nil {
		t.Fatal(err)
	}
	user := account.User{ID: userID, Username: "cancel-progress-user", Role: "user", Permissions: account.PermissionsForRole("user")}

	blocker, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback() }()
	requestCtx, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	// Exercise the write boundary directly. Watching pool occupancy during the
	// whole handler can cancel an earlier SELECT instead of the blocked write.
	// The following request still verifies recovery through the public handler.
	done := make(chan error, 1)
	go func() {
		_, err := server.persistMediaProgress(requestCtx, userID, 801, 802, nil, nil, "",
			mediaProgressUpdateRequest{PositionSeconds: 10}, "2026-01-01 00:00:00")
		done <- err
	}()

	// The blocked write waits for the writer connection the blocker holds.
	deadline := time.Now().Add(testHangTimeout)
	for db.WriterStats().WaitCount == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if db.WriterStats().WaitCount == 0 {
		_ = blocker.Rollback()
		t.Fatal("progress request did not reach the blocked database write")
	}
	cancelRequest()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked progress write error = %v, want context.Canceled", err)
		}
	case <-time.After(testHangTimeout):
		_ = blocker.Rollback()
		t.Fatal("canceled progress request did not return")
	}
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}

	next := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		next <- patchMediaProgress(t, server, user, 802, `{"positionSeconds":20,"durationSeconds":100,"completed":false}`)
	}()
	select {
	case response := <-next:
		if response.Code != http.StatusOK {
			t.Fatalf("next progress status = %d, body = %s", response.Code, response.Body.String())
		}
	case <-time.After(testHangTimeout):
		t.Fatal("next progress write remained blocked after cancellation")
	}
	// On Windows, sqlite3_interrupt cleanup may finish just after the handler
	// returns. Drain the pool before TempDir attempts to remove the database.
	for _, pool := range []*sql.DB{db.Writer(), db.Readers()} {
		pool.SetMaxIdleConns(0)
		closeDeadline := time.Now().Add(testHangTimeout)
		for pool.Stats().OpenConnections != 0 && time.Now().Before(closeDeadline) {
			time.Sleep(time.Millisecond)
		}
		if pool.Stats().OpenConnections != 0 {
			t.Fatalf("database connections remained open after cancellation: %+v", pool.Stats())
		}
	}
}

func patchMediaProgress(t *testing.T, server *Server, user account.User, mediaItemID int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPatch, "/api/media-items/1/progress", strings.NewReader(body))
	request.SetPathValue("id", strconv.FormatInt(mediaItemID, 10))
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, user))
	response := httptest.NewRecorder()
	server.updateMediaProgress(response, request)
	return response
}

// A legacy progress write keeps to the checkpoint order: it does not replace a
// cursor whose report occurred later.
func TestUpdateMediaProgressKeepsALaterReportedCursor(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	later := time.Now().Add(time.Hour).UnixMilli()
	for _, statement := range []string{
		`INSERT INTO user_account (id, username, role) VALUES (1, 'progress-user', 'user')`,
		`INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000000', 'Example Work')`,
		`INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES (1, 1, 'audio', 'Track', 'progress-order')`,
		fmt.Sprintf(`INSERT INTO user_work_playback_cursor (user_id, work_id, media_item_id, position_seconds, last_played_at, report_order, report_id)
			VALUES (1, 1, 1, 30, '2026-01-01 00:00:00', %d, 'synthetic-report')`, later),
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	user := account.User{ID: 1, Username: "progress-user", Role: "user", Permissions: account.PermissionsForRole("user")}
	response := patchMediaProgress(t, server, user, 1, `{"positionSeconds":90}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"stored":false`) {
		t.Fatalf("status = %d, body = %s; want the write reported as not stored", response.Code, response.Body.String())
	}
	var position float64
	var order int64
	if err := db.QueryRow(`SELECT position_seconds, report_order FROM user_work_playback_cursor WHERE user_id = 1`).Scan(&position, &order); err != nil {
		t.Fatal(err)
	}
	if position != 30 || order != later {
		t.Fatalf("cursor = %v at order %d, want the later report kept", position, order)
	}
}
