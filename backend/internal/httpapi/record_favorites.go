package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/record"
)

func (s *Server) setRecordAssetFavorite(w http.ResponseWriter, r *http.Request) {
	s.setRecordFavorite(w, r, false)
}

func (s *Server) setRecordFolderFavorite(w http.ResponseWriter, r *http.Request) {
	s.setRecordFavorite(w, r, true)
}

// setRecordFavorite marks a file or a folder as the viewer's favorite, or
// takes the mark away, and answers with the favorites of the folder that holds
// it, so the open folder shows the change without being listed again.
func (s *Server) setRecordFavorite(w http.ResponseWriter, r *http.Request, folder bool) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	id, ok := parseRecordID(r)
	if !ok {
		if folder {
			writeAPIError(w, http.StatusBadRequest, "invalid_folder_id", "Invalid record folder.", false)
		} else {
			writeAPIError(w, http.StatusBadRequest, "invalid_asset_id", "Invalid record asset.", false)
		}
		return
	}
	var input struct {
		Favorite *bool `json:"favorite"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input); err != nil || input.Favorite == nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_record_favorite", "Invalid record favorite.", false)
		return
	}
	folderID, favorites, err := s.recordStore.SetFavorite(r.Context(), user.ID, id, folder, *input.Favorite)
	if errors.Is(err, sql.ErrNoRows) {
		if folder {
			writeAPIError(w, http.StatusNotFound, "record_folder_not_found", "Record folder not found.", false)
		} else {
			writeAPIError(w, http.StatusNotFound, "record_asset_not_found", "Record asset not found.", false)
		}
		return
	}
	if err != nil {
		writeAPIFailure(w, err, http.StatusInternalServerError, "record_favorite_failed", "The record favorite could not be saved.", true)
		return
	}
	decorateRecordFavorites(&favorites)
	writeJSON(w, http.StatusOK, map[string]any{"folderId": folderID, "favorites": favorites})
}

// decorateRecordFavorites names the URLs of a folder's favorites, as the
// section pages name those of its children.
func decorateRecordFavorites(favorites *record.Favorites) {
	for i := range favorites.Folders {
		decorateRecordFolder(&favorites.Folders[i])
	}
	for _, assets := range [][]record.Asset{favorites.Videos, favorites.Photos, favorites.Files} {
		for i := range assets {
			decorateRecordAsset(&assets[i])
		}
	}
}
