package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/personal"
)

// maxFavoriteMembershipBatchWorks bounds one bulk membership request. The
// Favorites selection covers at most one loaded page, so this is a safety cap
// rather than a user-visible limit.
const maxFavoriteMembershipBatchWorks = 500

var errInvalidFavoriteMembershipBatch = errors.New("invalid favorite list membership batch")

type favoriteListMembershipSummary struct {
	Total int                            `json:"total"`
	Lists []personal.FavoriteMemberCount `json:"lists"`
}

// summarizeFavoriteListMembership reports how many of the given works each of
// the user's own lists contains, so a bulk editor can show all/some/none states.
// It is a POST because the work selection can exceed a practical URL length.
func (s *Server) summarizeFavoriteListMembership(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	var payload struct {
		WorkIDs []int64 `json:"workIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	workIDs, err := normalizeFavoriteMembershipWorkIDs(payload.WorkIDs)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	// Membership belongs to each family's canonical work.
	if _, workIDs, err = s.canonicalWorkIDs(r.Context(), workIDs); err != nil {
		writeError(w, err)
		return
	}
	counts, err := s.personalStore().FavoriteMemberCounts(r.Context(), user.ID, workIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, favoriteListMembershipSummary{Total: len(workIDs), Lists: counts})
}

// loadWorkMemberListsBatch returns, for each work, the lists its card names.
// A work without any has no entry.
func (s *Server) loadWorkMemberListsBatch(ctx context.Context, userID int64, workIDs []int64) (map[int64][]personal.WorkFavoriteList, error) {
	canonical, unique, err := s.canonicalWorkIDs(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	lists, err := s.personalStore().WorkFavoriteLists(ctx, userID, unique)
	if err != nil {
		return nil, err
	}
	result := byRequestedWork(workIDs, canonical, lists, func() []personal.WorkFavoriteList { return nil })
	for id, value := range result {
		if value == nil {
			delete(result, id)
		}
	}
	return result, nil
}

// updateFavoriteListMembership adds and removes the given works to and from the
// named lists in one transaction. Lists that are named in neither set keep
// their current membership, unlike the per-work PUT which replaces it.
func (s *Server) updateFavoriteListMembership(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	var payload struct {
		WorkIDs       []int64 `json:"workIds"`
		AddListIDs    []int64 `json:"addListIds"`
		RemoveListIDs []int64 `json:"removeListIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	workIDs, err := normalizeFavoriteMembershipWorkIDs(payload.WorkIDs)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	change, err := normalizeFavoriteMembershipListChanges(payload.AddListIDs, payload.RemoveListIDs)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if err := s.personalStore().ChangeFavoriteMembership(r.Context(), user.ID, workIDs, change); errors.Is(err, personal.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "work not found", false)
		return
	} else if err != nil {
		writeFavoriteListError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": len(workIDs)})
}

func normalizeFavoriteMembershipWorkIDs(ids []int64) ([]int64, error) {
	seen := make(map[int64]bool, len(ids))
	workIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, errInvalidFavoriteMembershipBatch
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		workIDs = append(workIDs, id)
	}
	if len(workIDs) == 0 || len(workIDs) > maxFavoriteMembershipBatchWorks {
		return nil, errInvalidFavoriteMembershipBatch
	}
	return workIDs, nil
}

// normalizeFavoriteMembershipListChanges maps each named list to whether it
// gains the works or loses them.
func normalizeFavoriteMembershipListChanges(addIDs, removeIDs []int64) (map[int64]bool, error) {
	change := map[int64]bool{}
	for _, id := range addIDs {
		if id <= 0 {
			return nil, personal.ErrInvalidListID
		}
		change[id] = true
	}
	for _, id := range removeIDs {
		if id <= 0 || change[id] {
			return nil, personal.ErrInvalidListID
		}
		change[id] = false
	}
	if len(change) == 0 {
		return nil, errInvalidFavoriteMembershipBatch
	}
	return change, nil
}

func (s *Server) getWorkFavoriteLists(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	workID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid work id", false)
		return
	}
	if err := s.requireWorkExists(r.Context(), workID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "work not found", false)
			return
		}
		writeError(w, err)
		return
	}
	if workID, err = s.canonicalWorkID(r.Context(), workID); err != nil {
		writeError(w, err)
		return
	}
	lists, err := s.loadFavoriteListsOfWork(r.Context(), user.ID, workID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lists)
}

func (s *Server) setWorkFavoriteLists(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	workID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid work id", false)
		return
	}
	if err := s.requireWorkExists(r.Context(), workID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "work not found", false)
			return
		}
		writeError(w, err)
		return
	}
	requestedID := workID
	if workID, err = s.canonicalWorkID(r.Context(), workID); err != nil {
		writeError(w, err)
		return
	}
	var payload struct {
		ListIDs []int64 `json:"listIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	selected := map[int64]bool{}
	for _, id := range payload.ListIDs {
		if id > 0 {
			selected[id] = true
		}
	}
	favorite, err := s.personalStore().SetWorkFavoriteLists(r.Context(), user.ID, workID, selected)
	if err != nil {
		writeFavoriteListError(w, err)
		return
	}
	lists, err := s.loadFavoriteListsOfWork(r.Context(), user.ID, workID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workId": requestedID, "favorite": favorite, "lists": lists})
}
