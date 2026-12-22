package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/yexca/kikoto/backend/internal/metasync"
)

type workEntityLinkRequest struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type workEntityLinkResponse struct {
	Kind     string `json:"kind"`
	Route    string `json:"route"`
	Resolved bool   `json:"resolved"`
	Fetched  bool   `json:"fetched"`
}

func (s *Server) resolveWorkEntityLink(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	code := normalizeWorkCode(r.PathValue("code"))
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid work code", false)
		return
	}
	request, err := decodeWorkEntityLinkRequest(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	// Only a metadata:sync user may fetch from the provider, and only for a
	// code the provider publishes; everything else resolves from what this
	// site already stores.
	canFetch := userHasPermission(actor, "metadata:sync") && normalizeDLsiteCode(code) != ""
	resolution, stage, err := s.resolveWorkEntityLinkRoute(r.Context(), code, request, canFetch)
	if err != nil {
		if stage == "metadata" {
			writeAPIFailure(w, err, http.StatusBadGateway, "upstream_unavailable", "Could not load entity metadata for this work.", true)
			return
		}
		if stage == "catalog" {
			writeAPIFailure(w, err, http.StatusBadGateway, "upstream_unavailable", "Could not load the series catalog for this circle.", true)
			return
		}
		writeError(w, err)
		return
	}
	if resolution.Route != "" {
		writeJSON(w, http.StatusOK, workEntityLinkResponse{Kind: request.Kind, Route: resolution.Route, Resolved: true, Fetched: resolution.Fetched})
		return
	}
	if !canFetch {
		writeAPIError(w, http.StatusNotFound, "entity_not_in_database", fmt.Sprintf("No %s link is stored for this work.", request.Kind), false)
		return
	}

	writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("No %s link was found for this work.", request.Kind), false)
}

// lookupWorkEntityLink resolves a route from already persisted relationships
// only. Unlike the POST resolver it never hydrates snapshots or contacts a
// provider, so it stays inside Demo's read-only boundary.
func (s *Server) lookupWorkEntityLink(w http.ResponseWriter, r *http.Request) {
	code := normalizeWorkCode(r.PathValue("code"))
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid work code", false)
		return
	}
	request, err := normalizeWorkEntityLinkRequest(workEntityLinkRequest{
		Kind: r.URL.Query().Get("kind"),
		Name: r.URL.Query().Get("name"),
	})
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if !s.requireDemoWorkCode(w, r, code) {
		return
	}
	route, err := s.findWorkEntityRoute(r.Context(), code, request)
	if err != nil {
		writeError(w, err)
		return
	}
	if route == "" {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("No %s link was found for this work.", request.Kind), false)
		return
	}
	writeJSON(w, http.StatusOK, workEntityLinkResponse{Kind: request.Kind, Route: route, Resolved: true})
}

func decodeWorkEntityLinkRequest(r *http.Request) (workEntityLinkRequest, error) {
	var request workEntityLinkRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return workEntityLinkRequest{}, errors.New("invalid json")
	}
	return normalizeWorkEntityLinkRequest(request)
}

func normalizeWorkEntityLinkRequest(request workEntityLinkRequest) (workEntityLinkRequest, error) {
	request.Kind = strings.ToLower(strings.TrimSpace(request.Kind))
	request.Name = strings.TrimSpace(request.Name)
	if request.Kind != "circle" && request.Kind != "series" && request.Kind != "voice" {
		return workEntityLinkRequest{}, errors.New("kind must be circle, series, or voice")
	}
	return request, nil
}

type workEntityLinkResolution struct {
	Route   string
	Fetched bool
}

// errAmbiguousWorkEntityLink is a name several credited voice actors of the
// work share. It links to none of them, and a provider request cannot settle
// it, so none is made.
var errAmbiguousWorkEntityLink = errors.New("several credited voice actors share the name")

func (s *Server) resolveWorkEntityLinkRoute(ctx context.Context, code string, request workEntityLinkRequest, canFetch bool) (workEntityLinkResolution, string, error) {
	resolution, stage, err := s.resolveWorkEntityLinkRouteSteps(ctx, code, request, canFetch)
	if errors.Is(err, errAmbiguousWorkEntityLink) {
		return workEntityLinkResolution{}, "", nil
	}
	return resolution, stage, err
}

func (s *Server) resolveWorkEntityLinkRouteSteps(ctx context.Context, code string, request workEntityLinkRequest, canFetch bool) (workEntityLinkResolution, string, error) {
	if route, err := s.findWorkEntityRoute(ctx, code, request); err != nil {
		return workEntityLinkResolution{}, "", err
	} else if route != "" {
		return workEntityLinkResolution{Route: route}, "", nil
	}
	// Relationships can lag behind an already persisted snapshot. Materialize
	// those local relationships before deciding that a provider request is
	// necessary.
	if err := s.hydrateWorkEntityLinksFromSnapshots(ctx, code); err != nil {
		return workEntityLinkResolution{}, "", err
	}
	if route, err := s.findWorkEntityRoute(ctx, code, request); err != nil {
		return workEntityLinkResolution{}, "", err
	} else if route != "" || !canFetch {
		return workEntityLinkResolution{Route: route}, "", nil
	}
	if err := s.syncWorkEntityMetadata(ctx, code); err != nil {
		return workEntityLinkResolution{}, "metadata", err
	}
	if route, err := s.findWorkEntityRoute(ctx, code, request); err != nil {
		return workEntityLinkResolution{}, "", err
	} else if route != "" {
		return workEntityLinkResolution{Route: route, Fetched: true}, "", nil
	}
	if request.Kind != "series" {
		return workEntityLinkResolution{}, "", nil
	}
	partyID, makerID, err := s.workCircleIdentity(ctx, code)
	if err != nil {
		return workEntityLinkResolution{}, "", err
	}
	if partyID <= 0 || makerID == "" {
		return workEntityLinkResolution{}, "", nil
	}
	if _, err := s.runCircleCatalogRefresh(ctx, partyID, makerID, "incremental", s.newDLsiteClient()); err != nil {
		return workEntityLinkResolution{}, "catalog", err
	}
	route, err := s.findWorkEntityRoute(ctx, code, request)
	if err != nil {
		return workEntityLinkResolution{}, "", err
	}
	return workEntityLinkResolution{Route: route, Fetched: route != ""}, "", nil
}

func (s *Server) hydrateWorkEntityLinksFromSnapshots(ctx context.Context, code string) error {
	if err := s.syncPartyForWorkFromSnapshot(ctx, code); err != nil {
		return err
	}
	var workID int64
	if err := s.db.QueryRowContext(ctx, "SELECT id FROM work WHERE UPPER(primary_code) = UPPER(?)", code).Scan(&workID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	return s.syncCreditsForWorkFromSnapshots(ctx, workID)
}

func (s *Server) syncWorkEntityMetadata(ctx context.Context, code string) error {
	_, err := s.syncWorkMetadataFamily(ctx, code)
	return err
}

func (s *Server) syncWorkMetadataFamily(ctx context.Context, code string) (metasync.DLsiteFamilySyncResult, error) {
	return s.syncWorkMetadataFamilyWithBonus(ctx, code, s.settingBoolContext(ctx, purchaseBonusAutoLinkSetting, true))
}

func (s *Server) syncWorkMetadataFamilyWithBonus(ctx context.Context, code string, autoLink bool) (metasync.DLsiteFamilySyncResult, error) {
	syncer := metasync.NewDLsiteSyncer(s.db, s.dlsiteClient).
		WithCoordinator(s.metadataCoordinator).
		WithProductURLBuilder(s.dlsiteEndpoints.ProductURL).
		WithCacheRoot(s.cfg.CacheRoot).
		WithMetadataPriority(s.instanceMetadataLanguages(ctx)).
		WithLanguages(dlsiteLanguageFallbacksForLanguages(s.instanceMetadataLanguages(ctx))).
		// A single-work refresh also retries a bonus whose parent was not found.
		WithPurchaseBonusLinking(autoLink, true).
		WithRequestPacing(
			durationFromSettingSeconds(s.settingFloatContext(ctx, "remote_request_delay_base_seconds", 0.5)),
			durationFromSettingSeconds(s.settingFloatContext(ctx, "remote_rate_limit_backoff_seconds", 30)),
			durationFromSettingSeconds(s.settingFloatContext(ctx, "remote_max_backoff_seconds", 300)),
		)
	family, err := syncer.SyncFamily(ctx, code)
	if err != nil {
		return family, err
	}
	codes := append([]string{code, family.CanonicalCode}, family.SyncedCodes...)
	seen := map[int64]bool{}
	for _, candidate := range codes {
		if err := s.syncPartyForWorkFromSnapshot(ctx, candidate); err != nil {
			return family, err
		}
		var workID int64
		if err := s.db.QueryRowContext(ctx, "SELECT id FROM work WHERE UPPER(primary_code) = UPPER(?)", candidate).Scan(&workID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return family, err
		}
		if seen[workID] {
			continue
		}
		seen[workID] = true
		if err := s.syncCreditsForWorkFromSnapshots(ctx, workID); err != nil {
			return family, err
		}
	}
	return family, nil
}

func (s *Server) findWorkEntityRoute(ctx context.Context, code string, request workEntityLinkRequest) (string, error) {
	switch request.Kind {
	case "circle":
		_, makerID, err := s.workCircleIdentity(ctx, code)
		if err != nil || makerID == "" {
			return "", err
		}
		return "/circles/" + url.PathEscape(makerID), nil
	case "series":
		var makerID, titleID string
		err := s.db.QueryRowContext(ctx, `
			SELECT external.external_id, series.title_id
			FROM party_series_work AS member
			INNER JOIN party_series AS series ON series.id = member.series_id
			INNER JOIN party_external_id AS external ON external.party_id = series.party_id
			INNER JOIN metadata_provider AS provider ON provider.id = external.provider_id
			WHERE UPPER(member.primary_code) = UPPER(?)
				AND provider.code = 'dlsite'
				AND external.id_type = 'maker_id'
			ORDER BY external.is_primary DESC, series.last_seen_at DESC, series.id DESC
			LIMIT 1
		`, code).Scan(&makerID, &titleID)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return "/circles/" + url.PathEscape(makerID) + "/series/" + url.PathEscape(titleID), nil
	case "voice":
		var routeKey string
		query := `
			SELECT ` + voiceRouteKeySQL("person.id") + `
			FROM work
			INNER JOIN work_credit AS credit ON credit.work_id = work.id AND credit.role = 'voice_actor'
			INNER JOIN person ON person.id = credit.person_id
			WHERE UPPER(work.primary_code) = UPPER(?)`
		args := []any{code}
		if request.Name != "" {
			query += ` AND (LOWER(person.display_name) = LOWER(?) OR EXISTS (
				SELECT 1 FROM person_alias WHERE person_alias.person_id = person.id AND LOWER(person_alias.alias) = LOWER(?)
			))`
			args = append(args, request.Name, request.Name)
		}
		// Two credited voice actors may share a name; a name that matches
		// several of them links to none rather than to a guess.
		query += " GROUP BY person.id ORDER BY person.id ASC LIMIT 2"
		rows, err := s.db.QueryContext(ctx, query, args...)
		if err != nil {
			return "", err
		}
		defer func() { _ = rows.Close() }()
		matches := 0
		for rows.Next() {
			if err := rows.Scan(&routeKey); err != nil {
				return "", err
			}
			matches++
		}
		if err := rows.Err(); err != nil {
			return "", err
		}
		if matches > 1 {
			return "", errAmbiguousWorkEntityLink
		}
		if matches == 0 {
			return "", nil
		}
		return "/voices/" + url.PathEscape(routeKey), nil
	}
	return "", nil
}

func (s *Server) workCircleIdentity(ctx context.Context, code string) (int64, string, error) {
	var partyID int64
	var makerID string
	err := s.db.QueryRowContext(ctx, `
		SELECT projection.party_id, projection.external_id
		FROM work
		INNER JOIN work_primary_circle AS projection ON projection.work_id = work.id
		WHERE UPPER(work.primary_code) = UPPER(?)
		LIMIT 1
	`, code).Scan(&partyID, &makerID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return partyID, makerID, err
}

func (s *Server) voiceCreditsForWork(ctx context.Context, workID int64) ([]voiceCredit, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT person.id, person.display_name
		FROM work_credit AS credit
		INNER JOIN person ON person.id = credit.person_id
		WHERE credit.work_id = ? AND credit.role = 'voice_actor'
		ORDER BY person.display_name ASC, person.id ASC
	`, workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	credits := []voiceCredit{}
	for rows.Next() {
		var credit voiceCredit
		if err := rows.Scan(&credit.PersonID, &credit.DisplayName); err != nil {
			return nil, err
		}
		credits = append(credits, credit)
	}
	return credits, rows.Err()
}
