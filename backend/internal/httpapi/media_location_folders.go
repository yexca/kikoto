package httpapi

import (
	"context"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

type mediaLocationFolder struct {
	id           int64
	fileSourceID int64
	root         string
}

// attachLocalLocationFolders names the work folder that holds each local
// location and the location's path below it. A folder holds a location when
// both are on the same file source and the folder's root contains the
// location's path, by the same normalized, case-sensitive rule the scan and
// cleanup use; the deepest such root wins, as it does for the scan.
func (s *Server) attachLocalLocationFolders(ctx context.Context, works []workMediaItems) error {
	query, args := sqlutil.Int64InQuery(`
		SELECT work_id, id, file_source_id, root_path
		FROM work_folder_location
		WHERE work_id IN (%s)
	`, mediaWorkIDs(works))
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	folders := map[int64][]mediaLocationFolder{}
	for rows.Next() {
		var workID int64
		var folder mediaLocationFolder
		if err := rows.Scan(&workID, &folder.id, &folder.fileSourceID, &folder.root); err != nil {
			return err
		}
		if folder.root = normalizeFolderRootPath(folder.root); folder.root != "" {
			folders[workID] = append(folders[workID], folder)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, work := range works {
		nameLocalLocationFolders(work.items, folders[work.workID])
	}
	return nil
}

func nameLocalLocationFolders(mediaItems []mediaItemDetail, folders []mediaLocationFolder) {
	for itemIndex := range mediaItems {
		for locationIndex := range mediaItems[itemIndex].Locations {
			location := &mediaItems[itemIndex].Locations[locationIndex]
			if location.LocationType != "local" {
				continue
			}
			if folder, relative, ok := localLocationFolder(location.FileSourceID, location.Path, folders); ok {
				folderID := folder.id
				location.FolderID = &folderID
				location.RelativePath = relative
			}
		}
	}
}

func localLocationFolder(fileSourceID int64, locationPath string, folders []mediaLocationFolder) (mediaLocationFolder, string, bool) {
	normalized := normalizeFolderRootPath(locationPath)
	var matched mediaLocationFolder
	for _, folder := range folders {
		if folder.fileSourceID != fileSourceID || len(folder.root) <= len(matched.root) {
			continue
		}
		if strings.HasPrefix(normalized, folder.root+"/") {
			matched = folder
		}
	}
	if matched.root == "" {
		return mediaLocationFolder{}, "", false
	}
	return matched, strings.TrimPrefix(normalized, matched.root+"/"), true
}
