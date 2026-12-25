package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func (s *Server) clearLocalWorkRoot(ctx context.Context, target mediaCleanupTarget) (bool, error) {
	// On an offline pool the folder Kikoto would find is not the indexed one,
	// and an empty mount point would mark every file unavailable.
	if err := s.ensureLibraryPathOnline(ctx, target.Path); err != nil {
		return false, err
	}
	// The lyrics folder's marker is never indexed, so no file target removes
	// it; it goes with the folder that holds it.
	if err := s.removeLyricsRootMarker(target.Path); err != nil {
		return false, err
	}
	// Nor are the sidecars a NAS or operating system keeps beside the files,
	// such as Thumbs.db or @eaDir; they go with the folder as in a merge.
	absoluteRoot, err := validateDestructivePath(s.cfg.DataRoot, target.Path, true, true)
	if err != nil {
		return false, err
	}
	if err := s.removeWorkFolderEditMergeSidecars(absoluteRoot); err != nil {
		return false, err
	}
	rootPath, err := validateDestructiveDirectoryTree(s.cfg.DataRoot, target.Path)
	if err != nil {
		return false, err
	}
	directories, err := collectLocalWorkRootDirectories(rootPath)
	if err != nil {
		return false, err
	}
	deleted, err := s.removeLocalWorkRootDirectories(rootPath, directories)
	if err != nil {
		return false, err
	}
	if err := s.markLocalWorkRootUnavailable(ctx, target); err != nil {
		return false, err
	}
	return deleted, nil
}

func collectLocalWorkRootDirectories(rootPath string) ([]string, error) {
	directories := []string{}
	err := filepath.WalkDir(rootPath, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) && path == rootPath {
				return nil
			}
			return walkErr
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		if unsafeFetchStagingEntry(info) || !entry.IsDir() {
			return fmt.Errorf("local work root still contains %s", filepath.ToSlash(path))
		}
		directories = append(directories, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(directories, func(i, j int) bool { return len(directories[i]) > len(directories[j]) })
	return directories, nil
}

func (s *Server) removeLocalWorkRootDirectories(rootPath string, directories []string) (bool, error) {
	deleted := false
	for _, directory := range directories {
		if _, err := validateDestructivePath(s.cfg.DataRoot, relativeDataPath(s.cfg.DataRoot, directory), false, true); err != nil {
			return false, err
		}
		if err := os.Remove(directory); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		} else if err == nil && directory == rootPath {
			deleted = true
		}
	}
	return deleted, nil
}

func (s *Server) markLocalWorkRootUnavailable(ctx context.Context, target mediaCleanupTarget) error {
	tx, err := beginTxWithDatabaseBusyRetry(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := markLocalWorkRootUnavailableTx(ctx, tx, target); err != nil {
		return err
	}
	return tx.Commit()
}

// markLocalWorkRootUnavailableTx records in tx that a local work root and its
// files left the library.
func markLocalWorkRootUnavailableTx(ctx context.Context, tx *sql.Tx, target mediaCleanupTarget) error {
	root := normalizeFolderRootPath(target.Path)
	if _, err := tx.ExecContext(ctx, `
		UPDATE media_file_location
		SET availability = 'unavailable', last_checked_at = CURRENT_TIMESTAMP
		WHERE file_source_id = ? AND location_type = 'local'
			AND media_item_id IN (SELECT id FROM media_item WHERE work_id = ?)
			AND (path = ? OR substr(path, 1, length(?) + 1) = ? || '/')
	`, target.SourceID, target.WorkID, root, root, root); err != nil {
		return err
	}
	if target.FolderID > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE work_folder_location
			SET state = 'ignored', cleanup_run_id = NULL, updated_at = CURRENT_TIMESTAMP
			WHERE id = ? AND work_id = ? AND file_source_id = ? AND root_path = ?
				AND state = 'pending_cleanup'
				AND (cleanup_run_id = ? OR (? = 0 AND cleanup_run_id IS NULL))
		`, target.FolderID, target.WorkID, target.SourceID, root, target.CleanupRunID, target.CleanupRunID); err != nil {
			return err
		}
	}
	var available int
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM media_file_location AS location
			INNER JOIN media_item AS item ON item.id = location.media_item_id
			WHERE item.work_id = ? AND location.file_source_id = ?
			AND location.location_type = 'local' AND location.availability = 'available'
		) OR EXISTS (
			SELECT 1 FROM work_folder_location
			WHERE work_id = ? AND file_source_id = ? AND state = 'active'
		)
	`, target.WorkID, target.SourceID, target.WorkID, target.SourceID).Scan(&available); err != nil {
		return err
	}
	remainingRoot := ""
	_ = tx.QueryRowContext(ctx, `
		SELECT root_path FROM work_folder_location
		WHERE work_id = ? AND file_source_id = ? AND state = 'active'
		ORDER BY is_primary DESC, updated_at DESC, id ASC LIMIT 1
	`, target.WorkID, target.SourceID).Scan(&remainingRoot)
	if _, err := tx.ExecContext(ctx, `
		UPDATE work_source_presence
		SET availability = CASE WHEN ? <> 0 THEN 'available' ELSE 'unavailable' END,
			source_url = CASE WHEN ? <> '' THEN ? ELSE source_url END,
			last_checked_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE work_id = ? AND file_source_id = ? AND presence_type = 'local'
	`, available, remainingRoot, remainingRoot, target.WorkID, target.SourceID); err != nil {
		return err
	}
	return nil
}
