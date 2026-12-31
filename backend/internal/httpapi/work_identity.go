package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/library"
)

func (s *Server) workCodeExists(ctx context.Context, code string) bool {
	_, ok := s.workIDForCode(ctx, code)
	return ok
}

func (s *Server) workIDForCode(ctx context.Context, code string) (int64, bool) {
	var id int64
	if err := s.db.QueryRowContext(ctx, "SELECT id FROM work WHERE UPPER(primary_code) = UPPER(?)", code).Scan(&id); err != nil {
		return 0, false
	}
	return id, true
}

// canonicalWorkForCode is LoadCanonicalWorks for one code.
func (s *Server) canonicalWorkForCode(ctx context.Context, code string) (library.CanonicalWork, error) {
	works, err := s.libraryStore.LoadCanonicalWorks(ctx, []string{code})
	return works[code], err
}

func (s *Server) familyWorkIDsForCode(ctx context.Context, code string) ([]int64, error) {
	code = normalizeWorkCode(code)
	if code == "" {
		return []int64{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT work.id
		FROM work
		WHERE UPPER(work.primary_code) = UPPER(?)
		UNION
		SELECT sibling.work_id
		FROM work AS current_work
		INNER JOIN work_edition AS current_edition ON current_edition.work_id = current_work.id
		INNER JOIN work_edition AS sibling ON sibling.logical_work_id = current_edition.logical_work_id
		WHERE UPPER(current_work.primary_code) = UPPER(?)
	`, code, code)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Server) loadWorkEditionMetadata(ctx context.Context, workID int64) (string, string, error) {
	var canonicalCode string
	var language string
	if err := s.db.QueryRowContext(ctx, `
		SELECT logical.canonical_code, edition.metadata_language
		FROM work_edition AS edition
		INNER JOIN logical_work AS logical ON logical.id = edition.logical_work_id
		WHERE edition.work_id = ?
	`, workID).Scan(&canonicalCode, &language); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", nil
		}
		return "", "", err
	}
	return canonicalCode, language, nil
}

func (s *Server) workEditionVisibleInLibrary(ctx context.Context, workID int64) (bool, error) {
	var canonicalID sql.NullInt64
	var isCanonical int
	if err := s.db.QueryRowContext(ctx, `
		SELECT logical.canonical_work_id, edition.is_canonical
		FROM work_edition AS edition
		INNER JOIN logical_work AS logical ON logical.id = edition.logical_work_id
		WHERE edition.work_id = ?
	`, workID).Scan(&canonicalID, &isCanonical); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		return false, err
	}
	if !canonicalID.Valid || canonicalID.Int64 == workID {
		return true, nil
	}
	return isCanonical != 0, nil
}

func (s *Server) resolveWorkCode(w http.ResponseWriter, r *http.Request) {
	code := normalizeWorkCode(r.PathValue("code"))
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid work code", false)
		return
	}
	resolved, err := s.resolveWorkCodeDetail(r.Context(), code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "work not found", false)
			return
		}
		writeError(w, err)
		return
	}
	if !s.requireDemoWork(w, r, resolved.WorkID) || s.refuseRemoteOnlyWork(w, r, resolved.WorkID) {
		return
	}
	writeJSON(w, http.StatusOK, resolved)
}

func (s *Server) resolveMediaWorkID(ctx context.Context, currentWorkID int64, translations []workTranslation) (int64, error) {
	if hasLocal, err := s.workHasAvailableLocalMedia(ctx, currentWorkID); err != nil {
		return 0, err
	} else if hasLocal {
		return currentWorkID, nil
	}
	canonical, err := s.workIsCanonicalEdition(ctx, currentWorkID)
	if err != nil {
		return 0, err
	}
	if !canonical {
		return currentWorkID, nil
	}
	for _, translation := range translations {
		if translation.WorkID == nil || *translation.WorkID == currentWorkID {
			continue
		}
		hasLocal, err := s.workHasAvailableLocalMedia(ctx, *translation.WorkID)
		if err != nil {
			return 0, err
		}
		if hasLocal {
			return *translation.WorkID, nil
		}
	}
	if hasMedia, err := s.workHasMedia(ctx, currentWorkID); err != nil {
		return 0, err
	} else if hasMedia {
		return currentWorkID, nil
	}
	for _, translation := range translations {
		if translation.WorkID != nil && *translation.WorkID != currentWorkID && translation.HasMedia {
			return *translation.WorkID, nil
		}
	}
	return currentWorkID, nil
}

func (s *Server) workIsCanonicalEdition(ctx context.Context, workID int64) (bool, error) {
	var isCanonical bool
	if err := s.db.QueryRowContext(ctx, "SELECT is_canonical FROM work_edition WHERE work_id = ?", workID).Scan(&isCanonical); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return isCanonical, nil
}
