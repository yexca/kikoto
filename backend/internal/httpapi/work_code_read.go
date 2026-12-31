package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
)

type resolvedWorkIdentity struct {
	WorkID   int64
	Code     string
	BaseCode string
	Metadata dlsiteSnapshotMetadata
}

// Both direct-link reads use the same read-only alias/edition resolution as
// resolve GET. Provider relationships still belong to ingestion, never a read.
func (s *Server) resolveWorkCodeIdentity(ctx context.Context, code string) (resolvedWorkIdentity, error) {
	code = normalizeWorkCode(code)
	if code == "" {
		return resolvedWorkIdentity{}, sql.ErrNoRows
	}
	workID, primaryCode, metadata, err := s.loadWorkCodeMetadata(ctx, code)
	if errors.Is(err, sql.ErrNoRows) {
		ref, resolveErr := s.canonicalWorkForCode(ctx, code)
		if resolveErr != nil {
			return resolvedWorkIdentity{}, resolveErr
		}
		if ref.Known {
			workID, primaryCode, metadata, err = s.loadWorkCodeMetadata(ctx, ref.Code)
		}
	}
	if err != nil {
		return resolvedWorkIdentity{}, err
	}
	identity := resolvedWorkIdentity{WorkID: workID, Code: primaryCode, BaseCode: metadata.BaseCode, Metadata: metadata}
	if canonical, err := s.canonicalWorkForCode(ctx, primaryCode); err != nil {
		return resolvedWorkIdentity{}, err
	} else if canonical.ByEdition && canonical.Known && canonical.Code != "" {
		identity.WorkID, identity.Code, identity.BaseCode = canonical.WorkID, canonical.Code, canonical.Code
	} else if identity.BaseCode != "" {
		// Snapshots that predate the persisted family resolve through the base code.
		if baseID, ok := s.workIDForCode(ctx, identity.BaseCode); ok {
			identity.WorkID = baseID
			identity.Code = normalizeWorkCode(identity.BaseCode)
		}
	}
	return identity, nil
}

var errInvalidWorkReadID = errors.New("invalid work id or code")

// Numeric GETs keep their exact edition semantics. Codes select the canonical
// identity, allowing summary and directory reads to start in one network round.
func (s *Server) workReadID(r *http.Request) (int64, error) {
	if id, err := parseInt64PathValue(r, "id"); err == nil {
		return id, nil
	}
	code := normalizeWorkCode(r.PathValue("id"))
	if code == "" {
		return 0, errInvalidWorkReadID
	}
	identity, err := s.resolveWorkCodeIdentity(r.Context(), code)
	return identity.WorkID, err
}

func writeWorkReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errInvalidWorkReadID):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid work id", false)
	case errors.Is(err, sql.ErrNoRows):
		writeAPIError(w, http.StatusNotFound, "not_found", "work not found", false)
	default:
		writeError(w, err)
	}
}
