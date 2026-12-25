package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/storage"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

func TestDatabaseBackupWorkflowWritesListedBackup(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	insertUnlinkedMaintenanceUser(t, db, 1)
	backupDir := t.TempDir()
	server := NewServer(db, config.Config{DatabaseBackupDir: backupDir})

	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, databaseMaintenanceRequest(http.MethodPost, "/api/maintenance/database/backups", `{}`))
	if response.Code != http.StatusAccepted {
		t.Fatalf("backup status = %d, body = %s", response.Code, response.Body.String())
	}
	var queued databaseOptimizeQueuedResult
	if err := json.Unmarshal(response.Body.Bytes(), &queued); err != nil {
		t.Fatal(err)
	}
	if err := server.runNextQueuedWorkflowJob(context.Background()); err != nil {
		t.Fatalf("run backup job: %v", err)
	}
	var status string
	if err := db.QueryRow("SELECT status FROM workflow_run WHERE id = ?", queued.RunID).Scan(&status); err != nil || status != "succeeded" {
		t.Fatalf("run status = %q, err = %v", status, err)
	}
	assertUnlinkedMaintenanceCount(t, db, "SELECT COUNT(*) FROM audit_log WHERE action = 'database.backup' AND actor_user_id = 1", 1)

	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, databaseMaintenanceRequest(http.MethodGet, "/api/maintenance/database/backups", ""))
	if response.Code != http.StatusOK {
		t.Fatalf("list status = %d", response.Code)
	}
	if strings.Contains(response.Body.String(), filepath.ToSlash(backupDir)) || strings.Contains(response.Body.String(), backupDir) {
		t.Fatalf("backup list must not reveal the backup directory: %s", response.Body.String())
	}
	var listed databaseBackupListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if !listed.Available || len(listed.Backups) != 1 || listed.Backups[0].Kind != storage.BackupKindManual || listed.Backups[0].SizeBytes <= 0 {
		t.Fatalf("listed backups = %+v", listed)
	}
}

// A failed scheduled backup is retried as a manual one, whose success settles
// the failure for every account.
func TestFailedScheduledBackupIsRetriedAsAManualOne(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	insertUnlinkedMaintenanceUser(t, db, 1)
	backupDir := filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(backupDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	server := NewServer(db, config.Config{DatabaseBackupDir: backupDir})
	failed, err := server.enqueueDatabaseBackup(context.Background(), storage.BackupKindScheduled, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The job is tried once more by itself, after a wait, before its run fails.
	for range 2 {
		if _, err := db.Exec("UPDATE workflow_job SET available_at = NULL"); err != nil {
			t.Fatal(err)
		}
		_ = server.runNextQueuedWorkflowJob(context.Background())
	}
	request := func(method, target string, into any) {
		t.Helper()
		request := httptest.NewRequest(method, target, nil)
		actor := currentUser{ID: 1, Permissions: []string{"sources:write", "system:admin", "workflows:run"}}
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), currentUserKey, actor)))
		if err := json.Unmarshal(response.Body.Bytes(), into); err != nil || response.Code >= http.StatusBadRequest {
			t.Fatalf("%s %s = %d: %s (%v)", method, target, response.Code, response.Body, err)
		}
	}
	runPath := "/api/workflow-runs/" + strconv.FormatInt(failed.RunID, 10)
	var run struct {
		Status   string `json:"status"`
		CanRetry bool   `json:"canRetry"`
	}
	if request(http.MethodGet, runPath, &run); run.Status != "failed" || !run.CanRetry {
		t.Fatalf("failed backup = %+v", run)
	}

	if err := os.Remove(backupDir); err != nil {
		t.Fatal(err)
	}
	var retried workflowRunActionResult
	if request(http.MethodPost, runPath+"/retry", &retried); retried.NewRunID == nil {
		t.Fatalf("retry = %+v", retried)
	}
	if err := server.runNextQueuedWorkflowJob(context.Background()); err != nil {
		t.Fatal(err)
	}
	backups, err := storage.ListBackups(backupDir)
	if err != nil || len(backups) != 1 || backups[0].Kind != storage.BackupKindManual {
		t.Fatalf("backups after the retry = %+v, %v", backups, err)
	}
	// The account that did not retry has no review of the failure of its own.
	attention, err := server.workflowStore.ListRuns(context.Background(), workflow.ListRunsOptions{View: "attention", Page: 1, PageSize: 10, ViewerUserID: 2, CanViewAll: true})
	if err != nil || attention.Total != 0 {
		t.Fatalf("runs that need attention after the retry = %+v, %v", attention.Runs, err)
	}
}

func TestDatabaseBackupUnavailableWithoutBackupDirectory(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	insertUnlinkedMaintenanceUser(t, db, 1)
	server := NewServer(db, config.Config{})
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, databaseMaintenanceRequest(http.MethodPost, "/api/maintenance/database/backups", `{}`))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "database_backup_unavailable") {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestQueueDueDatabaseBackupHonorsRecentRoutineBackup(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	backupDir := t.TempDir()
	server := NewServer(db, config.Config{DatabaseBackupDir: backupDir})
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	countQueued := func() int {
		t.Helper()
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM workflow_job WHERE worker_type = 'database_backup'").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(backupDir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// A recent pre-migration snapshot is not a routine backup.
	write(storage.BackupFileName(storage.BackupKindPreMigration, now.Add(-time.Hour), "v001-to-v002"))
	write(storage.BackupFileName(storage.BackupKindManual, now.Add(-2*time.Hour), ""))
	server.queueDueDatabaseBackup(context.Background(), now)
	if got := countQueued(); got != 0 {
		t.Fatalf("a manual backup within the period must defer the scheduled one, queued = %d", got)
	}
	server.queueDueDatabaseBackup(context.Background(), now.Add(23*time.Hour))
	if got := countQueued(); got != 1 {
		t.Fatalf("a backup older than the period must queue one, queued = %d", got)
	}
	server.queueDueDatabaseBackup(context.Background(), now.Add(23*time.Hour))
	if got := countQueued(); got != 1 {
		t.Fatalf("an active backup run must be reused, queued = %d", got)
	}
}
