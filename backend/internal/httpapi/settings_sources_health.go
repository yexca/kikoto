package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

func (s *Server) checkFileSourceHealth(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return
	}
	source, err := s.loadRemoteSourceForUse(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
			return
		}
		writeError(w, err)
		return
	}
	if !source.Enabled {
		writeAPIError(w, http.StatusConflict, "conflict", "source is disabled", false)
		return
	}
	if !isRemoteSourceType(source.SourceType) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "source type does not support health checks", false)
		return
	}
	if strings.TrimSpace(source.Endpoint.APIURL) == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "source API endpoint is not configured", false)
		return
	}

	started := time.Now()
	probe, err := s.checkAndRecordRemoteSourceHealth(r.Context(), source)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.loadFileSource(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, fileSourceHealthCheckResult{
		Healthy:       probe.Err == nil,
		HealthStatus:  updated.HealthStatus,
		LastCheckedAt: updated.LastCheckedAt,
		ElapsedMS:     time.Since(started).Milliseconds(),
	})
}

// remoteSourceHealthCheckTimeout bounds one explicit source health check.
const remoteSourceHealthCheckTimeout = 10 * time.Second

// remoteSourceHealthProbe is the outcome of one explicit health check. Err
// keeps the upstream failure for protected logs; callers expose only Status.
type remoteSourceHealthProbe struct {
	Status string
	Err    error
}

// checkAndRecordRemoteSourceHealth probes one remote source and always
// records the result with a fresh check time, so the source settings list
// shows it. A cancelled caller records nothing and returns its context error.
func (s *Server) checkAndRecordRemoteSourceHealth(ctx context.Context, source remoteSourceForUse) (remoteSourceHealthProbe, error) {
	checkCtx, cancel := context.WithTimeout(ctx, remoteSourceHealthCheckTimeout)
	probeErr := s.checkRemoteSourceHealth(checkCtx, source)
	cancel()
	if err := ctx.Err(); err != nil {
		return remoteSourceHealthProbe{}, err
	}
	probe := remoteSourceHealthProbe{Status: "healthy", Err: probeErr}
	if probeErr != nil {
		probe.Status = "unavailable"
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE file_source_endpoint
		SET health_status = ?, last_checked_at = CURRENT_TIMESTAMP
		WHERE file_source_id = ?
	`, probe.Status, source.ID); err != nil {
		return remoteSourceHealthProbe{}, err
	}
	return probe, nil
}

func (s *Server) updateSourceHealth(ctx context.Context, sourceID int64, status string) error {
	if s.cfg.IsDemo() {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE file_source_endpoint
		SET health_status = ?,
			last_checked_at = CURRENT_TIMESTAMP
		WHERE file_source_id = ?
			AND (
				health_status IS NULL
				OR health_status <> ?
				OR last_checked_at IS NULL
				OR last_checked_at <= datetime('now', '-10 minutes')
			)
	`, status, sourceID, status)
	return err
}
