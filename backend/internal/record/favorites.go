package record

import (
	"context"
	"database/sql"
	"errors"
)

// Favorites are the children of one folder a viewer marked as favorites, split
// and ordered as the folder's sections are. They come whole: each was marked
// by hand, one at a time. The sections list the same children in their own
// places, so a favorite changes no page, position, or playback order.
type Favorites struct {
	Folders []Folder `json:"folders"`
	Videos  []Asset  `json:"videos"`
	Photos  []Asset  `json:"photos"`
	Files   []Asset  `json:"files"`
}

// favoriteAssets and favoriteFolders select, on record_asset a and
// record_folder f, the rows marked by the viewer in the next argument.
const (
	favoriteAssets  = `a.id IN (SELECT st.asset_id FROM record_asset_state st WHERE st.user_id=? AND st.favorite=1)`
	favoriteFolders = `f.id IN (SELECT st.folder_id FROM record_folder_state st WHERE st.user_id=? AND st.favorite=1)`
)

// favorites lists the available favorites among a folder's children, with
// userID's progress on them. Folder 0, a root never scanned, holds none.
func (s *Store) favorites(ctx context.Context, folderID, userID int64) (Favorites, error) {
	out := Favorites{Folders: []Folder{}, Videos: []Asset{}, Photos: []Asset{}, Files: []Asset{}}
	if folderID == 0 {
		return out, nil
	}
	// A negative limit is none.
	folders, _, err := s.queryFolders(ctx, userID, folderID, favoriteFolders, -1, userID)
	if err != nil {
		return Favorites{}, err
	}
	out.Folders = folders
	for _, list := range []struct {
		section string
		assets  *[]Asset
	}{{SectionVideos, &out.Videos}, {SectionPhotos, &out.Photos}, {SectionFiles, &out.Files}} {
		assets, _, err := s.queryAssets(ctx, userID,
			`a.folder_id=? AND a.availability='available' AND `+assetSectionFilters[list.section]+` AND `+favoriteAssets,
			`a.sort_key, a.name, a.id`, -1, folderID, userID)
		if err != nil {
			return Favorites{}, err
		}
		*list.assets = assets
	}
	return out, s.pairSubtitles(ctx, folderID, out.Videos)
}

// SetFavorite marks one available file, or with folder one active folder
// other than the root, as userID's favorite, or takes the mark away. It
// returns the folder that holds the item, 0 for the root as a listing names
// it, with that folder's favorites after the change. An item the catalog does
// not list is sql.ErrNoRows.
func (s *Store) SetFavorite(ctx context.Context, userID, id int64, folder, favorite bool) (int64, Favorites, error) {
	if err := s.ensureDerived(ctx); err != nil {
		return 0, Favorites{}, err
	}
	parent := `SELECT p.id, p.path_key='.' FROM record_asset a JOIN record_folder p ON p.id=a.folder_id WHERE a.id=? AND a.availability='available'
		AND (` + assetSectionFilters[SectionVideos] + ` OR (` + assetSectionFilters[SectionPhotos] + `) OR ` + assetSectionFilters[SectionFiles] + `)`
	save := `INSERT INTO record_asset_state(user_id, asset_id, favorite) VALUES (?, ?, ?)
		ON CONFLICT(user_id, asset_id) DO UPDATE SET favorite=excluded.favorite, updated_at=CURRENT_TIMESTAMP`
	if folder {
		parent = `SELECT p.id, p.path_key='.' FROM record_folder f JOIN record_folder p ON p.id=f.parent_id WHERE f.id=? AND f.state='active'`
		save = `INSERT INTO record_folder_state(user_id, folder_id, favorite) VALUES (?, ?, ?)
			ON CONFLICT(user_id, folder_id) DO UPDATE SET favorite=excluded.favorite, updated_at=CURRENT_TIMESTAMP`
	}
	var parentID int64
	var inRoot bool
	if err := s.db.QueryRowContext(ctx, parent, id).Scan(&parentID, &inRoot); err != nil {
		return 0, Favorites{}, err
	}
	if _, err := s.db.ExecContext(ctx, save, userID, id, favorite); err != nil {
		// An item deleted since the check has nothing left to mark.
		if gone := s.db.QueryRowContext(ctx, parent, id).Scan(&parentID, &inRoot); errors.Is(gone, sql.ErrNoRows) {
			return 0, Favorites{}, gone
		}
		return 0, Favorites{}, err
	}
	favorites, err := s.favorites(ctx, parentID, userID)
	if err != nil {
		return 0, Favorites{}, err
	}
	if inRoot {
		parentID = 0
	}
	return parentID, favorites, nil
}
