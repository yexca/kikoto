package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

type sourceAvailabilityResponse struct {
	WorkCode  string                      `json:"workCode"`
	CheckedAt string                      `json:"checkedAt"`
	Sources   []sourceAvailabilitySummary `json:"sources"`
}

type sourceAvailabilitySummary struct {
	SourceID    int64  `json:"sourceId"`
	SourceCode  string `json:"sourceCode"`
	DisplayName string `json:"displayName"`
	Status      string `json:"status"`
	RemoteID    string `json:"remoteId"`
	PrimaryCode string `json:"primaryCode"`
	EditionCode string `json:"editionCode"`
	RemoteCode  string `json:"remoteCode"`
	Title       string `json:"title"`
	CoverURL    string `json:"coverUrl"`
	WorkID      *int64 `json:"workId"`
	HasRemote   bool   `json:"hasRemote"`
	HasTracked  bool   `json:"hasTracked"`
	HasCache    bool   `json:"hasCache"`
	HasLocal    bool   `json:"hasLocal"`
	Error       string `json:"error"`
	ElapsedMS   int64  `json:"elapsedMs"`
	// indexIncomplete marks an error that is a code an incomplete source
	// index lacks: no answer about the work, and no failure of the source.
	indexIncomplete bool
	// failure is why the source did not answer.
	failure workflow.FailureCode
}

// availabilityFailure is the one reason the sources did not answer about a
// work.
func availabilityFailure(results []sourceAvailabilitySummary) workflow.FailureCode {
	var causes workflow.FailureTally
	for _, result := range results {
		if result.Status == "error" {
			causes.Add(result.failure)
		}
	}
	return causes.Code(0)
}

type sourceAvailabilityCheckRequest struct {
	SourceID int64 `json:"sourceId"`
	Force    bool  `json:"force"`
}

func (s *Server) getWorkSourceAvailability(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "work code is required", false)
		return
	}
	if !s.requireDemoWorkCode(w, r, code) {
		return
	}
	response, err := s.readWorkSourceAvailability(r.Context(), code)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.presentSourceAvailability(r.Context(), response))
}

// presentSourceAvailability shows each source's cover through the address
// visibility rule.
func (s *Server) presentSourceAvailability(ctx context.Context, response sourceAvailabilityResponse) sourceAvailabilityResponse {
	if !s.remoteAddressesHidden(ctx) {
		return response
	}
	sources := append([]sourceAvailabilitySummary(nil), response.Sources...)
	for index := range sources {
		sources[index].CoverURL = s.remoteImageProxyURL(sources[index].SourceID, sources[index].CoverURL)
	}
	response.Sources = sources
	return response
}

// checkWorkSourceAvailabilityNow asks remote sources on demand. Reading the
// recorded result stays open to every reader.
func (s *Server) checkWorkSourceAvailabilityNow(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "remote:track"); !ok {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "work code is required", false)
		return
	}
	if !s.requireDemoWorkCode(w, r, code) || refuseCustomWorkCode(w, code) {
		return
	}
	var payload sourceAvailabilityCheckRequest
	if !decodeOptionalJSONBody(w, r, &payload) {
		return
	}
	response, err := s.checkWorkSourceAvailabilityForSources(r.Context(), code, payload.SourceID, "manual", "work_detail_source_check")
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.presentSourceAvailability(r.Context(), response))
}

func (s *Server) checkWorkSourceAvailabilityForSources(ctx context.Context, code string, onlySourceID int64, triggerType string, triggerReason string) (sourceAvailabilityResponse, error) {
	return s.checkWorkSourceAvailabilityForSourcesWithHealth(ctx, code, onlySourceID, nil, triggerType, triggerReason)
}

func (s *Server) checkWorkSourceAvailabilityForSourcesWithHealth(ctx context.Context, code string, onlySourceID int64, allowedSourceIDs map[int64]bool, triggerType string, triggerReason string) (sourceAvailabilityResponse, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	sources, err := s.loadRemoteSourcesForAvailability(ctx)
	if err != nil {
		return sourceAvailabilityResponse{}, err
	}
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	results := make([]sourceAvailabilitySummary, 0, len(sources))
	for _, source := range sources {
		if onlySourceID > 0 && source.ID != onlySourceID {
			continue
		}
		if allowedSourceIDs != nil && !allowedSourceIDs[source.ID] {
			continue
		}
		result, err := s.checkOneWorkSourceAvailability(ctx, source, code, triggerType)
		if err != nil {
			return sourceAvailabilityResponse{}, err
		}
		results = append(results, result)
	}
	if err := s.recordSourceAvailabilityObservation(ctx, code, results); err != nil {
		return sourceAvailabilityResponse{}, err
	}
	return sourceAvailabilityResponse{
		WorkCode: code, CheckedAt: checkedAt, Sources: results,
	}, nil
}

func (s *Server) checkOneWorkSourceAvailability(ctx context.Context, source remoteSourceForUse, code, triggerType string) (sourceAvailabilitySummary, error) {
	result := sourceAvailabilitySummary{SourceID: source.ID, SourceCode: source.Code, DisplayName: source.DisplayName, Status: "disabled", EditionCode: code}
	if !isRemoteSourceType(source.SourceType) {
		result.Status = "unavailable"
		result.Error = "source is not a supported kikoeru source"
		return result, s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code)
	}
	if !source.Enabled {
		return result, s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code)
	}
	requestClass := sourceRequestCrawl
	if triggerType == "manual" {
		requestClass = sourceRequestInteractive
	}
	// A source without a catalog answers from its index, which asks the
	// server nothing, so its answers say nothing about the source's health.
	setHealth := func(status string) {
		if sourceHasCatalog(source.SourceType) {
			s.setSourceHealthOrLog(ctx, source.ID, status)
		}
	}
	started := time.Now()
	remoteWork, err := s.checkRemoteWorkAvailabilityWithClass(ctx, source, code, requestClass)
	result.ElapsedMS = time.Since(started).Milliseconds()
	if err != nil {
		// The source answering that it has no such work is a result, not a
		// failure of the source.
		if errors.Is(err, errRemoteWorkNotFound) {
			result.Status = "not_found"
			result.Error = "work was not found"
			setHealth("healthy")
			return result, s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code)
		}
		// An index not complete yet cannot say a work is absent: the
		// question stays open, as for a failed lookup.
		if errors.Is(err, errOpenListIndexIncomplete) {
			result.Status = "error"
			result.Error = "source index is incomplete"
			result.indexIncomplete = true
			return result, s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code)
		}
		// Anything else, such as a lookup answered 404 whose listing fallback
		// failed, leaves the question open.
		result.Status = "error"
		result.Error = "remote source request failed"
		result.failure = runfailure.Classify(err)
		slog.Warn("remote source availability check failed", "source_id", source.ID, "work_code", code, "error", err)
		setHealth("unavailable")
		return result, s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code)
	}
	setHealth("healthy")
	workCode := normalizedRemoteWorkCode(remoteWork)
	if workCode == "" {
		workCode = code
	}
	result.Status = "available"
	result.RemoteID = strconv.FormatInt(remoteWork.ID, 10)
	result.PrimaryCode = workCode
	result.RemoteCode = workCode
	result.Title = firstNonBlankTrimmed(remoteWork.Title, remoteWork.Name, workCode)
	result.CoverURL = firstNonBlankTrimmed(remoteWork.MainCoverURL, remoteWork.SamCoverURL, remoteWork.ThumbnailCoverURL)
	return result, s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code)
}

func (s *Server) recordSourceAvailabilityObservation(ctx context.Context, code string, results []sourceAvailabilitySummary) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.recordAvailabilityPresence(ctx, tx, code, results); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) healthyRemoteSourceIDsForAvailability(ctx context.Context, onlySourceID int64) (map[int64]bool, error) {
	healthy, _, err := s.probeRemoteSourcesForAvailability(ctx, onlySourceID)
	return healthy, err
}

// probeRemoteSourcesForAvailability returns the enabled sources that answer,
// and the one reason the others do not. Without an enabled source the reason
// is the source settings.
func (s *Server) probeRemoteSourcesForAvailability(ctx context.Context, onlySourceID int64) (map[int64]bool, workflow.FailureCode, error) {
	sources, err := s.loadRemoteSourcesForAvailability(ctx)
	if err != nil {
		return nil, "", err
	}
	healthy := map[int64]bool{}
	var causes workflow.FailureTally
	for _, source := range sources {
		if onlySourceID > 0 && source.ID != onlySourceID {
			continue
		}
		if !isRemoteSourceType(source.SourceType) || !source.Enabled {
			continue
		}
		if strings.TrimSpace(source.Endpoint.APIURL) == "" {
			s.setSourceHealthOrLog(ctx, source.ID, "unavailable")
			causes.Add(workflow.FailureSourceMisconfigured)
			continue
		}
		checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.checkRemoteSourceHealthWithClass(checkCtx, source, sourceRequestCrawl)
		cancel()
		if err != nil {
			s.setSourceHealthOrLog(ctx, source.ID, "unavailable")
			causes.Add(runfailure.ClassifySource(err))
			continue
		}
		s.setSourceHealthOrLog(ctx, source.ID, "healthy")
		healthy[source.ID] = true
	}
	if len(healthy) == 0 && causes.Count() == 0 {
		return healthy, workflow.FailureSourceMisconfigured, nil
	}
	return healthy, causes.Code(0), nil
}

func (s *Server) checkRemoteSourceHealth(ctx context.Context, source remoteSourceForUse) error {
	return s.checkRemoteSourceHealthWithClass(ctx, source, sourceRequestInteractive)
}

func (s *Server) checkRemoteSourceHealthWithClass(ctx context.Context, source remoteSourceForUse, class sourceRequestClass) error {
	client := s.remoteClientForSourceClass(ctx, source, class)
	err := client.Health(ctx)
	// A catalog source without a health endpoint answers a one-work list; a
	// source without a catalog lists its works from its index, which says
	// nothing about the source.
	if err == nil || !sourceHasCatalog(source.SourceType) {
		return err
	}
	_, err = client.ListWorks(ctx, 1, 1, "")
	return err
}

func (s *Server) readWorkSourceAvailability(ctx context.Context, code string) (sourceAvailabilityResponse, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	sources, err := s.loadRemoteSourcesForAvailability(ctx)
	if err != nil {
		return sourceAvailabilityResponse{}, err
	}
	checkedAt, err := s.latestSourceAvailabilityCheckedAt(ctx, code)
	if err != nil {
		return sourceAvailabilityResponse{}, err
	}
	results := make([]sourceAvailabilitySummary, 0, len(sources))
	for _, source := range sources {
		result := sourceAvailabilitySummary{
			SourceID: source.ID, SourceCode: source.Code, DisplayName: source.DisplayName, Status: "unknown", EditionCode: code,
		}
		if !isRemoteSourceType(source.SourceType) {
			result.Status = "unavailable"
			result.Error = "source is not a supported kikoeru source"
		} else if !source.Enabled {
			result.Status = "disabled"
		}
		if err := s.attachCachedSourcePresence(ctx, &result, source.ID, code); err != nil {
			return sourceAvailabilityResponse{}, err
		}
		if err := s.attachSourceAvailabilityFlags(ctx, &result, source.ID, code); err != nil {
			return sourceAvailabilityResponse{}, err
		}
		results = append(results, result)
	}
	return sourceAvailabilityResponse{WorkCode: code, CheckedAt: checkedAt, Sources: results}, nil
}

func (s *Server) latestSourceAvailabilityCheckedAt(ctx context.Context, code string) (string, error) {
	var checkedAt sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT MAX(presence.last_checked_at)
		FROM work_source_presence AS presence
		INNER JOIN work ON work.id = presence.work_id
		WHERE work.primary_code = ?
			AND presence.presence_type = ?
	`, code, sourcePresenceTypeRemoteSource).Scan(&checkedAt)
	if err != nil {
		return "", err
	}
	if !checkedAt.Valid {
		return "", nil
	}
	return checkedAt.String, nil
}

func (s *Server) attachCachedSourcePresence(ctx context.Context, result *sourceAvailabilitySummary, sourceID int64, workCode string) error {
	var availability, remoteID, remoteCode, rawJSON sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT presence.availability, presence.remote_id, presence.remote_code, presence.raw_json
		FROM work_source_presence AS presence
		INNER JOIN work ON work.id = presence.work_id
		WHERE work.primary_code = ?
			AND presence.file_source_id = ?
			AND presence.presence_type = ?
	`, workCode, sourceID, sourcePresenceTypeRemoteSource).Scan(&availability, &remoteID, &remoteCode, &rawJSON)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	switch availability.String {
	case "available":
		result.Status = "available"
	case "missing":
		result.Status = "not_found"
	case "disabled":
		result.Status = "disabled"
	case "unavailable":
		result.Status = "error"
	case "unknown":
		if result.Status == "" {
			result.Status = "unknown"
		}
	}
	result.RemoteID = remoteID.String
	if rawJSON.Valid {
		var cached struct {
			PrimaryCode string `json:"primary_code"`
			Title       string `json:"title"`
			CoverURL    string `json:"cover_url"`
			Error       string `json:"error"`
			ElapsedMS   int64  `json:"elapsed_ms"`
		}
		if json.Unmarshal([]byte(rawJSON.String), &cached) == nil {
			result.PrimaryCode = cached.PrimaryCode
			result.RemoteCode = cached.PrimaryCode
			result.Title = cached.Title
			result.CoverURL = cached.CoverURL
			result.Error = cached.Error
			result.ElapsedMS = cached.ElapsedMS
		}
	}
	result.RemoteCode = firstNonBlankTrimmed(remoteCode.String, result.PrimaryCode)
	result.PrimaryCode = result.RemoteCode
	return nil
}

func (s *Server) attachSourceAvailabilityFlags(ctx context.Context, result *sourceAvailabilitySummary, sourceID int64, workCode string) error {
	flags, err := s.sourceAvailabilityFlags(ctx, sourceID, workCode)
	if err != nil {
		return err
	}
	result.WorkID = flags.WorkID
	result.HasRemote = flags.HasRemote
	result.HasTracked = flags.HasTracked
	result.HasCache = flags.HasCache
	result.HasLocal = flags.HasLocal
	return nil
}

// loadRemoteSourcesForAvailability lists the remote sources by priority. A
// source whose stored settings cannot be decoded is left out, as no request
// may run on it; remoteSourceForUseFrom logs it.
func (s *Server) loadRemoteSourcesForAvailability(ctx context.Context) ([]remoteSourceForUse, error) {
	records, err := filesource.List(ctx, s.db, filesource.RemoteSources)
	if err != nil {
		return nil, err
	}
	sources := make([]remoteSourceForUse, 0, len(records))
	for _, record := range records {
		source, err := remoteSourceForUseFrom(record)
		if err != nil {
			continue
		}
		sources = append(sources, source)
	}
	return sources, nil
}

func (s *Server) checkRemoteWorkAvailabilityWithClass(ctx context.Context, source remoteSourceForUse, code string, class sourceRequestClass) (kikoeru.Work, error) {
	if strings.TrimSpace(source.Endpoint.APIURL) == "" {
		return kikoeru.Work{}, fmt.Errorf("source has no API endpoint")
	}
	client := s.remoteClientForSourceClass(ctx, source, class)
	remoteWork, _, err := s.resolveRemoteEdition(ctx, source, client, code)
	return remoteWork, err
}

type sourceAvailabilityState struct {
	WorkID     *int64
	HasRemote  bool
	HasTracked bool
	HasCache   bool
	HasLocal   bool
}

func (s *Server) sourceAvailabilityFlags(ctx context.Context, sourceID int64, workCode string) (sourceAvailabilityState, error) {
	var flags sourceAvailabilityState
	ref, err := s.canonicalWorkForCode(ctx, workCode)
	if err != nil {
		return flags, err
	}
	if !ref.Known || ref.WorkID <= 0 {
		return flags, nil
	}
	flags.WorkID = &ref.WorkID
	ids, err := s.familyWorkIDsForCode(ctx, ref.Code)
	if err != nil {
		return flags, err
	}
	for _, workID := range ids {
		flags.HasRemote = flags.HasRemote || s.workHasLocationType(ctx, workID, sourceID, "remote_stream") || s.workHasSourcePresence(ctx, workID, sourceID, sourcePresenceTypeRemoteSource, "available")
		flags.HasTracked = flags.HasTracked || s.workHasSourcePresence(ctx, workID, sourceID, "tracked", "available")
		flags.HasCache = flags.HasCache || s.workHasLocationType(ctx, workID, sourceID, "cache")
		flags.HasLocal = flags.HasLocal || s.workHasLocationType(ctx, workID, 0, "local") || s.workHasSourcePresence(ctx, workID, 0, "local", "available")
	}
	return flags, nil
}

func (s *Server) workHasLocationType(ctx context.Context, workID int64, sourceID int64, locationType string) bool {
	query := `
		SELECT 1
		FROM media_file_location AS location
		INNER JOIN media_item AS item ON item.id = location.media_item_id
		WHERE item.work_id = ?
			AND location.location_type = ?
			AND location.availability = 'available'
	`
	args := []any{workID, locationType}
	if sourceID > 0 {
		query += " AND location.file_source_id = ?"
		args = append(args, sourceID)
	}
	query += " LIMIT 1"
	var found int
	return s.db.QueryRowContext(ctx, query, args...).Scan(&found) == nil
}

func (s *Server) workHasSourcePresence(ctx context.Context, workID int64, sourceID int64, presenceType string, availability string) bool {
	query := `
		SELECT 1
		FROM work_source_presence
		WHERE work_id = ?
			AND presence_type = ?
			AND availability = ?
	`
	args := []any{workID, presenceType, availability}
	if sourceID > 0 {
		query += " AND file_source_id = ?"
		args = append(args, sourceID)
	}
	query += " LIMIT 1"
	var found int
	return s.db.QueryRowContext(ctx, query, args...).Scan(&found) == nil
}

func (s *Server) recordAvailabilityPresence(ctx context.Context, tx *sql.Tx, code string, results []sourceAvailabilitySummary) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil
	}
	var workID int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM work WHERE primary_code = ?", code).Scan(&workID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	for _, result := range results {
		if result.SourceID <= 0 {
			continue
		}
		availability := "unknown"
		switch result.Status {
		case "available":
			availability = "available"
		case "not_found":
			availability = "missing"
		case "disabled":
			availability = "disabled"
		case "unavailable":
			availability = "unavailable"
		case "error":
			// A failed lookup, timeout, or program error is no answer about
			// the work: the stored presence keeps what the source last said.
			// Only the time it was asked advances, so a presence check moves
			// on to works it asked longest ago.
			if err := touchFailedSourcePresenceCheck(ctx, tx, workID, result.SourceID); err != nil {
				return err
			}
			continue
		}
		if err := upsertWorkSourcePresence(ctx, tx, workSourcePresence{
			WorkID:       workID,
			FileSourceID: result.SourceID,
			PresenceType: sourcePresenceTypeRemoteSource,
			RemoteID:     result.RemoteID,
			RemoteCode:   result.PrimaryCode,
			Availability: availability,
			RawJSON: mustJSON(map[string]any{
				"status":       result.Status,
				"primary_code": result.PrimaryCode,
				"title":        result.Title,
				"cover_url":    result.CoverURL,
				"error":        result.Error,
				"elapsed_ms":   result.ElapsedMS,
			}),
		}); err != nil {
			return err
		}
	}
	return nil
}

// touchFailedSourcePresenceCheck records that a source was asked about a work
// without an answer. A stored presence keeps its availability; a work never
// answered for gets an `unknown` presence.
func touchFailedSourcePresenceCheck(ctx context.Context, tx *sql.Tx, workID, sourceID int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability, last_checked_at)
		VALUES (?, ?, ?, 'unknown', CURRENT_TIMESTAMP)
		ON CONFLICT(work_id, file_source_id, presence_type) DO UPDATE SET
			last_checked_at = CURRENT_TIMESTAMP
	`, workID, sourceID, sourcePresenceTypeRemoteSource)
	return err
}
