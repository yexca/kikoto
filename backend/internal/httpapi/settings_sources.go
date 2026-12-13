package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/remotemetadata"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	sourceTypeKikoeruCompatible    = filesource.TypeKikoeruCompatible
	sourceTypeKikoeruCompatible178 = filesource.TypeKikoeruCompatible178
	historicalMisspelled178Type    = "kikoeru_compilable_number178"
	sourceTypeLocalFolder          = filesource.TypeLocalFolder
	sourceTypeOpenList             = filesource.TypeOpenList
	defaultRemoteWorkURLTemplate   = "/work/{code}"
	maxRemoteAllowedHostPatterns   = 64
	defaultDLsiteMetadataLanguage  = "ja-jp"
	defaultRemoteRequestLanguage   = filesource.DefaultRequestLanguage
	maxDLsiteMetadataLanguages     = 6
	dlsiteMetadataLanguageSetting  = "dlsite_metadata_language"
	dlsiteMetadataLanguagesSetting = "dlsite_metadata_languages"
)

func isRemoteSourceType(sourceType string) bool {
	return filesource.IsRemoteType(sourceType)
}

type fileSourceSummary struct {
	ID            int64              `json:"id"`
	Code          string             `json:"code"`
	DisplayName   string             `json:"displayName"`
	SourceType    string             `json:"sourceType"`
	Priority      int                `json:"priority"`
	Enabled       bool               `json:"enabled"`
	Config        fileSourceConfig   `json:"config"`
	Endpoint      fileSourceEndpoint `json:"endpoint"`
	HealthStatus  string             `json:"healthStatus"`
	LastCheckedAt *string            `json:"lastCheckedAt"`
	// PresenceCheck is listed for a remote source that answers work checks.
	PresenceCheck *fileSourcePresenceCheck `json:"presenceCheck,omitempty"`
	// Catalog reports whether the source's type describes works: lists them
	// with covers, tags, circles, and voice actors, and ranks popular works.
	Catalog bool `json:"catalog"`
	// Credential is listed for a source that signs in. The password itself
	// is never returned.
	Credential *fileSourceCredentialSummary `json:"credential,omitempty"`
	// Sync is a DLTree source's last mirror sync.
	Sync *dltree.SyncState `json:"sync,omitempty"`
	// OpenListIndex is an OpenList source's index at a glance.
	OpenListIndex *openListSourceIndex `json:"openListIndex,omitempty"`
}

type fileSourceHealthCheckResult struct {
	Healthy       bool    `json:"healthy"`
	HealthStatus  string  `json:"healthStatus"`
	LastCheckedAt *string `json:"lastCheckedAt"`
	ElapsedMS     int64   `json:"elapsedMs"`
}

// The stored source settings are read and decoded only by internal/filesource.
type (
	fileSourceConfig   = filesource.Config
	fileSourceEndpoint = filesource.Endpoint
)

type librarySource struct {
	ID              int64  `json:"id"`
	Code            string `json:"code"`
	DisplayName     string `json:"displayName"`
	SourceType      string `json:"sourceType"`
	Enabled         bool   `json:"enabled"`
	MetadataCapable bool   `json:"metadataCapable"`
	Catalog         bool   `json:"catalog"`
}

var sourceCodePattern = regexp.MustCompile(`[^a-z0-9_]+`)

func (s *Server) listLibrarySources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, code, display_name, source_type, enabled, config_json
		FROM file_source
		WHERE source_type IN ('kikoeru_compatible', 'kikoeru_compatible_number178', 'openlist')
		ORDER BY priority ASC, id ASC
	`)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = rows.Close() }()
	sources := []librarySource{}
	for rows.Next() {
		var source librarySource
		var configJSON string
		if err := rows.Scan(&source.ID, &source.Code, &source.DisplayName, &source.SourceType, &source.Enabled, &configJSON); err != nil {
			writeError(w, err)
			return
		}
		source.MetadataCapable = remotemetadata.SupportsMetadata(source.SourceType, configJSON)
		source.Catalog = sourceHasCatalog(source.SourceType)
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sources)
}

func (s *Server) createFileSource(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	payload, ok := parseFileSourcePayload(w, r, false, false)
	if !ok {
		return
	}
	code := slugSourceCode(payload.DisplayName)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	sourceID, err := sqlutil.InsertID(r.Context(), tx, `
		INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
		VALUES (?, ?, ?, ?, ?, ?)
	`, code, payload.DisplayName, payload.SourceType, payload.Priority, payload.Enabled, mustJSON(payload.Config))
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO file_source_endpoint (
			file_source_id, base_url, api_url, fallback_url, work_url_template,
			restrict_outbound_hosts, allowed_host_patterns_json
		)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, sourceID, payload.Endpoint.BaseURL, payload.Endpoint.APIURL, payload.Endpoint.FallbackURL, payload.Endpoint.WorkURLTemplate,
		payload.Endpoint.RestrictOutboundHosts, mustJSON(payload.Endpoint.AllowedHostPatterns)); err != nil {
		writeError(w, err)
		return
	}
	if err := saveFileSourceCredentialTx(r.Context(), tx, sourceID, payload, nil); err != nil {
		writeError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, err)
		return
	}
	s.notifyFilesystemTriggerConfigChanged()
	source, err := s.loadFileSource(r, sourceID)
	if err != nil {
		writeError(w, err)
		return
	}
	if source.Enabled {
		s.afterFileSourceEnabled(context.WithoutCancel(r.Context()), source, "source_created")
	}
	writeJSON(w, http.StatusCreated, s.withSyncStarted(r.Context(), source))
}

func (s *Server) updateFileSource(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return
	}
	payload, ok := parseFileSourcePayload(w, r, true, true)
	if !ok {
		return
	}
	if err := s.validateFileSourceUpdate(r.Context(), id, payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
			return
		}
		if errors.Is(err, errLocalFolderSourceManaged) || errors.Is(err, errLegacySourceTypeSelection) || errors.Is(err, errSourceTypeChange) {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
			return
		}
		writeError(w, err)
		return
	}
	s.remoteSourceConfigMu.Lock()
	defer s.remoteSourceConfigMu.Unlock()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	// The save replaces the stored settings, so an undecodable one does not
	// matter here.
	previous, err := filesource.Get(r.Context(), tx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
			return
		}
		writeError(w, err)
		return
	}
	wasEnabled := previous.Enabled
	updated, err := updateFileSourceTx(r.Context(), tx, id, payload)
	if err != nil {
		writeError(w, err)
		return
	}
	if !updated {
		writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
		return
	}
	if err := saveFileSourceCredentialTx(r.Context(), tx, id, payload, &previous); err != nil {
		writeError(w, err)
		return
	}
	saved, err := filesource.Get(r.Context(), tx, id)
	if err != nil {
		writeError(w, err)
		return
	}
	listingChanged := sourceListingKey(previous) != sourceListingKey(saved)
	addressChanged := previous.Endpoint.APIURL != saved.Endpoint.APIURL
	if saved.SourceType == sourceTypeDLTree && addressChanged {
		if err := dltree.Clear(r.Context(), tx, id); err != nil {
			writeError(w, err)
			return
		}
	}
	if saved.SourceType == sourceTypeOpenList && saved.Config.AutoFillCards && !previous.Config.AutoFillCards {
		// The automatic card fill asks only for the codes added after it was
		// turned on.
		if err := openlist.ClearAdded(r.Context(), tx, id); err != nil {
			writeError(w, err)
			return
		}
	}
	var code string
	if err := tx.QueryRowContext(r.Context(), "SELECT code FROM file_source WHERE id = ?", id).Scan(&code); err != nil {
		writeError(w, err)
		return
	}
	if wasEnabled && !payload.Enabled {
		if err := pauseWorkflowTriggersForSourceTx(r.Context(), tx, id, workflowTriggerSourceDisabledMessage); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := remoteSourceChangedTx(r.Context(), tx, code); err != nil {
		writeError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, err)
		return
	}
	s.notifyFilesystemTriggerConfigChanged()
	s.invalidateRemoteWorkCache(id)
	indexChange := s.applyOpenListSettings(context.WithoutCancel(r.Context()), previous, saved)
	s.stopOpenListAutoFill(id, previous.Config.AutoFillCards, saved.Config.AutoFillCards, indexChange)
	source, err := s.loadFileSource(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.afterFileSourceUpdated(context.WithoutCancel(r.Context()), source, wasEnabled, previous.Config.AutoSync, listingChanged, addressChanged, indexChange)
	writeJSON(w, http.StatusOK, s.withSyncStarted(r.Context(), source))
}

var (
	errLocalFolderSourceManaged  = errors.New("local folder source is managed by local scan settings")
	errLegacySourceTypeSelection = errors.New("legacy number178 sources cannot be selected")
	errSourceTypeChange          = errors.New("an OpenList or DLTree source cannot change its type")
)

func (s *Server) validateFileSourceUpdate(ctx context.Context, id int64, payload fileSourcePayload) error {
	var existingSourceType string
	if err := s.db.QueryRowContext(ctx, "SELECT source_type FROM file_source WHERE id = ?", id).Scan(&existingSourceType); err != nil {
		return err
	}
	if existingSourceType == sourceTypeLocalFolder || payload.SourceType == sourceTypeLocalFolder {
		return errLocalFolderSourceManaged
	}
	if payload.SourceType == sourceTypeKikoeruCompatible178 && existingSourceType != sourceTypeKikoeruCompatible178 {
		return errLegacySourceTypeSelection
	}
	if existingSourceType != payload.SourceType && (sourceTypeFixed(existingSourceType) || sourceTypeFixed(payload.SourceType)) {
		return errSourceTypeChange
	}
	return nil
}

func updateFileSourceTx(ctx context.Context, tx *sql.Tx, id int64, payload fileSourcePayload) (bool, error) {
	result, err := tx.ExecContext(ctx, `
		UPDATE file_source
		SET display_name = ?,
			source_type = ?,
			priority = ?,
			enabled = ?,
			config_json = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, payload.DisplayName, payload.SourceType, payload.Priority, payload.Enabled, mustJSON(payload.Config), id)
	if err != nil {
		return false, err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO file_source_endpoint (
			file_source_id, base_url, api_url, fallback_url, work_url_template,
			restrict_outbound_hosts, allowed_host_patterns_json
		)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(file_source_id) DO UPDATE SET
			base_url = excluded.base_url,
			api_url = excluded.api_url,
			fallback_url = excluded.fallback_url,
			work_url_template = excluded.work_url_template,
			restrict_outbound_hosts = excluded.restrict_outbound_hosts,
			allowed_host_patterns_json = excluded.allowed_host_patterns_json
	`, id, payload.Endpoint.BaseURL, payload.Endpoint.APIURL, payload.Endpoint.FallbackURL, payload.Endpoint.WorkURLTemplate,
		payload.Endpoint.RestrictOutboundHosts, mustJSON(payload.Endpoint.AllowedHostPatterns)); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Server) deleteFileSource(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return
	}
	s.remoteSourceConfigMu.Lock()
	defer s.remoteSourceConfigMu.Unlock()
	// An index run would write rows of the source being deleted, and a card
	// fill would read them.
	s.openListIndex.Stop(id, openListIndexStopWait)
	s.codeCards.Forget(id)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	var code string
	if err := tx.QueryRowContext(r.Context(), "SELECT code FROM file_source WHERE id = ? AND source_type <> ?", id, sourceTypeLocalFolder).Scan(&code); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "source not found or cannot be deleted", false)
			return
		}
		writeError(w, err)
		return
	}
	if err := deleteSourcePresenceCheckTriggersTx(r.Context(), tx, id); err != nil {
		writeError(w, err)
		return
	}
	if err := pauseWorkflowTriggersForSourceTx(r.Context(), tx, id, workflowTriggerSourceRemovedMessage); err != nil {
		writeError(w, err)
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM file_source WHERE id = ?", id); err != nil {
		writeError(w, err)
		return
	}
	// The removed source's snapshots stay for provenance but rank last.
	if err := remoteSourceChangedTx(r.Context(), tx, code); err != nil {
		writeError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, err)
		return
	}
	s.notifyFilesystemTriggerConfigChanged()
	s.invalidateRemoteWorkCache(id)
	if err := s.forgetSourceProxyRoute(r.Context(), id); err != nil {
		slog.Warn("remote source proxy override cleanup failed", "source_id", id, "error", err)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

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

func (s *Server) loadFileSources(r *http.Request) ([]fileSourceSummary, error) {
	records, err := filesource.List(r.Context(), s.db, filesource.AllSources)
	if err != nil {
		return nil, err
	}
	sources := make([]fileSourceSummary, 0, len(records))
	for _, record := range records {
		summary, err := s.fileSourceSummaryWithSync(r.Context(), record)
		if err != nil {
			return nil, err
		}
		sources = append(sources, summary)
	}
	return sources, nil
}

func (s *Server) loadFileSource(r *http.Request, id int64) (fileSourceSummary, error) {
	record, err := filesource.Get(r.Context(), s.db, id)
	if err != nil {
		return fileSourceSummary{}, err
	}
	return s.fileSourceSummaryWithSync(r.Context(), record)
}

// fileSourceSummaryFrom lists a source as stored. A source whose stored
// settings cannot be decoded is listed as unavailable, with the settings that
// did decode, because nothing uses it until an administrator saves it again.
func fileSourceSummaryFrom(record filesource.Record) fileSourceSummary {
	summary := fileSourceSummary{
		ID:            record.ID,
		Code:          record.Code,
		DisplayName:   record.DisplayName,
		SourceType:    record.SourceType,
		Priority:      record.Priority,
		Enabled:       record.Enabled,
		Config:        record.Config,
		Endpoint:      record.Endpoint,
		HealthStatus:  record.HealthStatus,
		LastCheckedAt: record.LastCheckedAt,
	}
	if record.SettingsErr != nil {
		summary.HealthStatus = "unavailable"
	}
	summary.Catalog = sourceHasCatalog(record.SourceType)
	if sourceSignsIn(record.SourceType) {
		summary.Credential = &fileSourceCredentialSummary{Username: record.Credential.Username, HasPassword: record.Credential.Password != ""}
	}
	return summary
}

type fileSourcePayload struct {
	DisplayName string             `json:"displayName"`
	SourceType  string             `json:"sourceType"`
	Priority    int                `json:"priority"`
	Enabled     bool               `json:"enabled"`
	Config      fileSourceConfig   `json:"config"`
	Endpoint    fileSourceEndpoint `json:"endpoint"`
	// Credential is read for a source type that signs in.
	Credential *fileSourceCredentialInput `json:"credential"`
}

func parseFileSourcePayload(w http.ResponseWriter, r *http.Request, allowLocal bool, allowLegacy bool) (fileSourcePayload, bool) {
	payload, err := decodeFileSourcePayload(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return fileSourcePayload{}, false
	}
	normalizeFileSourcePayload(&payload)
	if err := validateFileSourcePayload(&payload, allowLocal, allowLegacy); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return fileSourcePayload{}, false
	}
	return payload, true
}

func decodeFileSourcePayload(r *http.Request) (fileSourcePayload, error) {
	var payload fileSourcePayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		return fileSourcePayload{}, errors.New(jsonBodyErrorMessage(err))
	}
	return payload, nil
}

func normalizeFileSourcePayload(payload *fileSourcePayload) {
	payload.DisplayName = strings.TrimSpace(payload.DisplayName)
	payload.SourceType = strings.TrimSpace(payload.SourceType)
	payload.Endpoint.BaseURL = strings.TrimSpace(payload.Endpoint.BaseURL)
	payload.Endpoint.APIURL = strings.TrimSpace(payload.Endpoint.APIURL)
	payload.Endpoint.FallbackURL = strings.TrimSpace(payload.Endpoint.FallbackURL)
	payload.Endpoint.WorkURLTemplate = remoteWorkURLTemplate(payload.Endpoint.WorkURLTemplate)
	if payload.SourceType == "" {
		payload.SourceType = sourceTypeKikoeruCompatible
	}
	if payload.Priority <= 0 {
		payload.Priority = 30
	}
	if !sourceSignsIn(payload.SourceType) {
		payload.Credential = nil
	} else if payload.Credential != nil {
		payload.Credential.Username = strings.TrimSpace(payload.Credential.Username)
	}
	filesource.NormalizeConfig(&payload.Config, payload.SourceType)
}

func validateFileSourcePayload(payload *fileSourcePayload, allowLocal, allowLegacy bool) error {
	if payload.DisplayName == "" {
		return errors.New("displayName is required")
	}
	if payload.SourceType == sourceTypeKikoeruCompatible178 && !allowLegacy {
		return errors.New("legacy number178 sources are disabled")
	}
	if payload.SourceType == sourceTypeDLTree {
		return validateDLTreeSourcePayload(payload)
	}
	if !isRemoteSourceType(payload.SourceType) && (!allowLocal || payload.SourceType != sourceTypeLocalFolder) {
		return errors.New("unsupported sourceType")
	}
	if isRemoteSourceType(payload.SourceType) {
		if strings.TrimSpace(payload.Config.RequestLanguage) == "" {
			return errors.New("config.requestLanguage must be a valid BCP-47-like language tag")
		}
		if !filesource.ValidUserAgent(payload.Config.UserAgent) {
			return fmt.Errorf("config.userAgent must be one line of printable ASCII, at most %d characters", filesource.MaxUserAgentLength)
		}
		if err := validateRemoteFileSourceEndpoint(&payload.Endpoint); err != nil {
			return err
		}
	}
	if payload.SourceType == sourceTypeOpenList {
		if err := validateOpenListSourcePayload(payload); err != nil {
			return err
		}
	}
	if payload.Endpoint.AllowedHostPatterns == nil {
		payload.Endpoint.AllowedHostPatterns = []string{}
	}
	return nil
}

func validateRemoteFileSourceEndpoint(endpoint *fileSourceEndpoint) error {
	for _, candidate := range []string{endpoint.BaseURL, endpoint.APIURL, endpoint.FallbackURL} {
		if candidate == "" {
			continue
		}
		if _, err := outbound.ParseHTTPURL(candidate); err != nil {
			return errors.New("endpoint URLs must be absolute HTTP(S) URLs without credentials")
		}
	}
	if !validRemoteWorkURLTemplate(endpoint.WorkURLTemplate) {
		return errors.New("workUrlTemplate must be a relative path containing {code} or {codeLower}")
	}
	if len(endpoint.AllowedHostPatterns) > maxRemoteAllowedHostPatterns {
		return errors.New("allowedHostPatterns must contain at most 64 entries")
	}
	normalizedPatterns := make([]string, 0, len(endpoint.AllowedHostPatterns))
	seenPatterns := make(map[string]bool, len(endpoint.AllowedHostPatterns))
	for _, value := range endpoint.AllowedHostPatterns {
		if strings.TrimSpace(value) == "" {
			continue
		}
		normalized, err := outbound.NormalizeHostPattern(value)
		if err != nil {
			return errors.New("allowedHostPatterns entries must be hostnames or leading-wildcard patterns such as *.media.example.invalid")
		}
		if !seenPatterns[normalized] {
			seenPatterns[normalized] = true
			normalizedPatterns = append(normalizedPatterns, normalized)
		}
	}
	endpoint.AllowedHostPatterns = normalizedPatterns
	return nil
}

func remoteWorkURLTemplate(value string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return defaultRemoteWorkURLTemplate
}

func validRemoteWorkURLTemplate(value string) bool {
	value = remoteWorkURLTemplate(value)
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return false
	}
	if !strings.Contains(value, "{code}") && !strings.Contains(value, "{codeLower}") {
		return false
	}
	remainder := strings.NewReplacer("{code}", "", "{codeLower}", "").Replace(value)
	return !strings.ContainsAny(remainder, "{}")
}

// publicRemoteSourceURL returns a diagnostic destination derived from the
// configured source endpoint. Query strings are intentionally removed because
// an operator may use them for tokens or other private request metadata.
func publicRemoteSourceURL(endpoint fileSourceEndpoint) string {
	for _, candidate := range []string{endpoint.APIURL, endpoint.BaseURL, endpoint.FallbackURL} {
		parsed, err := outbound.ParseHTTPURL(candidate)
		if err != nil {
			continue
		}
		parsed.User = nil
		parsed.RawQuery = ""
		parsed.ForceQuery = false
		parsed.Fragment = ""
		return strings.TrimRight(parsed.String(), "/")
	}
	return ""
}

func remoteSourceDiagnosticURL(ctx context.Context, endpoint fileSourceEndpoint) string {
	actor, ok := userFromContext(ctx)
	if !ok || !userHasPermission(actor, "sources:write") {
		return ""
	}
	return publicRemoteSourceURL(endpoint)
}

func publicRemoteWorkURL(endpoint fileSourceEndpoint, code string) string {
	baseURL, err := outbound.ParseHTTPURL(endpoint.BaseURL)
	if err != nil {
		return ""
	}
	template := remoteWorkURLTemplate(endpoint.WorkURLTemplate)
	if !validRemoteWorkURLTemplate(template) {
		return ""
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return ""
	}
	path := strings.NewReplacer(
		"{code}", url.PathEscape(code),
		"{codeLower}", url.PathEscape(strings.ToLower(code)),
	).Replace(template)
	reference, err := url.Parse(path)
	if err != nil {
		return ""
	}
	return baseURL.ResolveReference(reference).String()
}

func slugSourceCode(displayName string) string {
	base := strings.ToLower(strings.TrimSpace(displayName))
	base = sourceCodePattern.ReplaceAllString(base, "_")
	base = strings.Trim(base, "_")
	if base == "" {
		base = "remote_source"
	}
	if !strings.HasPrefix(base, "remote_") {
		base = "remote_" + base
	}
	return fmt.Sprintf("%s_%d", base, time.Now().Unix())
}

func stableSourceCode(displayName string) string {
	base := strings.ToLower(strings.TrimSpace(displayName))
	base = sourceCodePattern.ReplaceAllString(base, "_")
	base = strings.Trim(base, "_")
	if base == "" {
		return ""
	}
	if !strings.HasPrefix(base, "remote_") {
		base = "remote_" + base
	}
	return base
}

func sourcePriority(value int) int {
	if value <= 0 {
		return 30
	}
	return value
}

func (s *Server) listFileSources(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	sources, err := s.loadFileSources(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.attachSourcePresenceChecks(r.Context(), sources); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sources)
}
