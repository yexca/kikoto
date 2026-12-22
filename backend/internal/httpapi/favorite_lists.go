package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/yexca/kikoto/backend/internal/personal"
)

func (s *Server) listFavoriteLists(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	lists, err := s.loadFavoriteLists(r.Context(), user.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lists)
}

func (s *Server) createFavoriteList(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	var payload struct {
		Name        string              `json:"name"`
		Description string              `json:"description"`
		Icon        string              `json:"icon"`
		Kind        string              `json:"kind"`
		Rule        *personal.SmartRule `json:"rule"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "name is required", false)
		return
	}
	description := strings.TrimSpace(payload.Description)
	icon, ok := personal.NormalizeFavoriteListIcon(payload.Icon)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list icon", false)
		return
	}
	kind := strings.TrimSpace(payload.Kind)
	if kind == "" {
		kind = "user"
	}
	if kind != "user" && kind != "smart" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list kind", false)
		return
	}
	if (kind == "smart") != (payload.Rule != nil) {
		writeAPIErrorDetails(w, http.StatusBadRequest, "invalid_smart_rule", "a smart list needs a rule and only a smart list has one", false, map[string]any{"reason": "rule"})
		return
	}
	if payload.Rule != nil {
		rule, err := s.personalStore().CheckSmartRule(r.Context(), user.ID, 0, *payload.Rule)
		if err != nil {
			writeFavoriteListError(w, err)
			return
		}
		payload.Rule = &rule
	}
	listID, err := s.personalStore().AddFavoriteList(r.Context(), user.ID, personal.FavoriteList{Name: name, Description: description, Icon: icon}, payload.Rule)
	if err != nil {
		writeFavoriteListError(w, err)
		return
	}
	item, err := s.loadFavoriteList(r.Context(), user.ID, listID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) updateFavoriteList(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	listID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list id", false)
		return
	}
	var payload struct {
		Name        *string             `json:"name"`
		Description *string             `json:"description"`
		Icon        *string             `json:"icon"`
		SortOrder   *int64              `json:"sortOrder"`
		Rule        *personal.SmartRule `json:"rule"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	current, err := s.loadFavoriteList(r.Context(), user.ID, listID)
	if err != nil {
		writeFavoriteListError(w, err)
		return
	}
	if current.Kind == "marked" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "system marked list cannot be edited", false)
		return
	}
	if payload.Rule != nil && current.Kind != "smart" {
		writeAPIErrorDetails(w, http.StatusBadRequest, "invalid_smart_rule", "only a smart list has a rule", false, map[string]any{"reason": "rule"})
		return
	}
	if payload.Rule != nil {
		rule, err := s.personalStore().CheckSmartRule(r.Context(), user.ID, listID, *payload.Rule)
		if err != nil {
			writeFavoriteListError(w, err)
			return
		}
		payload.Rule = &rule
	}
	next := current
	if payload.Name != nil {
		next.Name = strings.TrimSpace(*payload.Name)
	}
	if next.Name == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "name is required", false)
		return
	}
	if payload.Description != nil {
		next.Description = strings.TrimSpace(*payload.Description)
	}
	if payload.Icon != nil {
		var ok bool
		if next.Icon, ok = personal.NormalizeFavoriteListIcon(*payload.Icon); !ok {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list icon", false)
			return
		}
	}
	if payload.SortOrder != nil {
		next.SortOrder = *payload.SortOrder
	}
	if err := s.personalStore().SaveFavoriteList(r.Context(), user.ID, next, payload.Rule); err != nil {
		writeFavoriteListError(w, err)
		return
	}
	item, err := s.loadFavoriteList(r.Context(), user.ID, listID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteFavoriteList(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	listID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list id", false)
		return
	}
	if err := s.personalStore().DeleteFavoriteList(r.Context(), user.ID, listID); err != nil {
		writeFavoriteListError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": 1})
}

func (s *Server) listFavoriteListWorkIDs(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	listID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list id", false)
		return
	}
	scope, err := s.personalStore().FavoriteScope(r.Context(), user.ID, listID)
	if err != nil {
		writeError(w, err)
		return
	}
	if scope.Kind == "" {
		writeAPIError(w, http.StatusNotFound, "not_found", "favorite list not found", false)
		return
	}
	if scope.Kind == personal.ListKindSmart {
		workIDs, truncated, err := s.listSmartListWorkIDs(r.Context(), user.ID, scope)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"listId": listID, "workIds": workIDs, "truncated": truncated})
		return
	}
	listedWorkIDs, err := s.personalStore().ListedWorkIDs(r.Context(), user.ID, scope)
	if err != nil {
		writeError(w, err)
		return
	}
	workIDs := make([]int64, 0, len(listedWorkIDs))
	for _, workID := range listedWorkIDs {
		if s.cfg.IsDemo() {
			eligible, err := s.demoWorkEligible(r.Context(), workID)
			if err != nil {
				writeError(w, err)
				return
			}
			if !eligible {
				continue
			}
		}
		workIDs = append(workIDs, workID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"listId": listID, "workIds": workIDs})
}

func (s *Server) loadFavoriteLists(ctx context.Context, userID int64) ([]personal.FavoriteList, error) {
	lists, err := s.personalStore().FavoriteLists(ctx, userID)
	if err != nil {
		return nil, err
	}
	return lists, s.attachSmartRuleViews(ctx, userID, lists)
}

// loadFavoriteListsOfWork loads the user's lists and says which of them show
// the canonical work.
func (s *Server) loadFavoriteListsOfWork(ctx context.Context, userID, workID int64) ([]personal.FavoriteList, error) {
	lists, err := s.personalStore().FavoriteListsOfWork(ctx, userID, workID)
	if err != nil {
		return nil, err
	}
	return lists, s.attachSmartRuleViews(ctx, userID, lists)
}

func (s *Server) loadFavoriteList(ctx context.Context, userID, listID int64) (personal.FavoriteList, error) {
	list, err := s.personalStore().FavoriteList(ctx, userID, listID)
	if err != nil {
		return list, err
	}
	lists := []personal.FavoriteList{list}
	err = s.attachSmartRuleViews(ctx, userID, lists)
	return lists[0], err
}

// writeFavoriteListError answers a list the user does not have and a change
// the store refused.
func writeFavoriteListError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, personal.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "favorite list not found", false)
	case errors.Is(err, personal.ErrConflict):
		writeAPIError(w, http.StatusConflict, "conflict", "favorite list already exists", false)
	case errors.Is(err, personal.ErrLimit):
		writeAPIErrorDetails(w, http.StatusConflict, "smart_list_limit", "too many smart lists", false, map[string]any{"limit": personal.MaxSmartListsPerUser})
	case errors.Is(err, personal.ErrInvalidListID):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
	case errors.Is(err, personal.ErrMarkedList):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "system marked list cannot be deleted", false)
	case errors.Is(err, personal.ErrNotSmartList):
		writeAPIError(w, http.StatusBadRequest, "not_smart_list", "favorite list is not a smart list", false)
	case writeSmartRuleError(w, err):
	default:
		writeError(w, err)
	}
}
