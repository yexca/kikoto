package openlist

import (
	"context"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Writing one listing into the index: the rows a folder holds are replaced in
// place, and the folders and works it no longer lists are dropped.

// populated reports whether an empty listing of a folder would empty a
// folder that is not empty: the root, which a source is not set up to list
// as empty, or a folder the index holds work folders or folders in.
func (s *Store) populated(ctx context.Context, scope Scope, dir string) (bool, error) {
	if dir == scope.Root {
		return true, nil
	}
	var held bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM openlist_index_dir WHERE file_source_id = ? AND parent_path = ?)
		OR EXISTS (SELECT 1 FROM openlist_index_work WHERE file_source_id = ? AND parent_path = ?)`,
		scope.SourceID, dir, scope.SourceID, dir).Scan(&held)
	return held, err
}

func (s *Store) markFailed(ctx context.Context, sourceID int64, dir, kind string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?, error_kind = ?, attempted_at = ?
		WHERE file_source_id = ? AND path = ?`, DirFailed, kind, s.stamp(), sourceID, dir)
	return err
}

// apply writes one folder's listing in short transactions and marks the
// folder listed last. It replaces in place: the folder's old rows stay
// readable while the new ones are written, and only then are the children the
// listing no longer has deleted, with their subtrees. Folders it adds are
// pending; folders it already had keep their status. With markAdded, a work
// folder it adds whose code the source's index held nowhere before is marked
// added (see AddedCodes). It reports how many work folders and folders it
// added.
func (s *Store) apply(ctx context.Context, scope Scope, dir string, depth int, entries []Entry, markAdded bool) (int, int, error) {
	works, dirs := listedChildren(dir, entries)
	if depth+1 >= scope.Depth {
		// Folders at the depth bound are not listed, so they are not kept.
		dirs = nil
	}
	existingDirs, err := s.childPaths(ctx, "openlist_index_dir", scope.SourceID, dir)
	if err != nil {
		return 0, 0, err
	}
	existingWorks, err := s.childPaths(ctx, "openlist_index_work", scope.SourceID, dir)
	if err != nil {
		return 0, 0, err
	}
	listedDirs := map[string]bool{}
	newDirs := []string{}
	for _, child := range dirs {
		listedDirs[child] = true
		if !existingDirs[child] {
			newDirs = append(newDirs, child)
		}
	}
	if len(newDirs) > 0 {
		var total int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM openlist_index_dir WHERE file_source_id = ?`, scope.SourceID).Scan(&total); err != nil {
			return 0, 0, err
		}
		if total+len(newDirs) > MaxIndexDirectories {
			return 0, 0, errTooManyDirs
		}
	}
	listedWorks := map[string]bool{}
	newWorks := 0
	addedCodes := []string{}
	for _, work := range works {
		listedWorks[work.Path] = true
		if !existingWorks[work.Path] {
			newWorks++
			addedCodes = append(addedCodes, work.Code)
		}
	}
	newCodes := map[string]bool{}
	if markAdded && len(addedCodes) > 0 {
		unheld, err := s.unheldCodes(ctx, scope.SourceID, addedCodes)
		if err != nil {
			return 0, 0, err
		}
		for _, code := range unheld {
			newCodes[code] = true
		}
	}
	stamp := s.stamp()
	for start := 0; start < len(works); start += writeBatchSize {
		if err := s.writeWorks(ctx, scope.SourceID, dir, works[start:min(start+writeBatchSize, len(works))], newCodes, stamp); err != nil {
			return 0, 0, err
		}
	}
	for start := 0; start < len(newDirs); start += writeBatchSize {
		if err := s.addDirs(ctx, scope.SourceID, dir, depth+1, newDirs[start:min(start+writeBatchSize, len(newDirs))]); err != nil {
			return 0, 0, err
		}
	}
	goneWorks := []string{}
	for workPath := range existingWorks {
		if !listedWorks[workPath] {
			goneWorks = append(goneWorks, workPath)
		}
	}
	for start := 0; start < len(goneWorks); start += writeBatchSize {
		if err := s.dropWorks(ctx, scope.SourceID, goneWorks[start:min(start+writeBatchSize, len(goneWorks))]); err != nil {
			return 0, 0, err
		}
	}
	for child := range existingDirs {
		if !listedDirs[child] {
			if err := s.dropSubtree(ctx, scope.SourceID, child); err != nil {
				return 0, 0, err
			}
		}
	}
	_, err = s.db.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?, error_kind = NULL, listed_at = ?, attempted_at = ?,
		dir_count = ?, work_count = ? WHERE file_source_id = ? AND path = ?`,
		DirListed, stamp, stamp, len(dirs), len(works), scope.SourceID, dir)
	return newWorks, len(newDirs), err
}

// unheldCodes returns, once each, the codes no work folder of the source's
// index carries.
func (s *Store) unheldCodes(ctx context.Context, sourceID int64, codes []string) ([]string, error) {
	held, err := s.heldCodes(ctx, sourceID, codes)
	if err != nil {
		return nil, err
	}
	unheld := []string{}
	for _, code := range codes {
		if !held[code] {
			held[code] = true
			unheld = append(unheld, code)
		}
	}
	return unheld, nil
}

// heldCodes returns which of the codes a work folder of the source carries.
func (s *Store) heldCodes(ctx context.Context, sourceID int64, codes []string) (map[string]bool, error) {
	held := map[string]bool{}
	for start := 0; start < len(codes); start += writeBatchSize {
		query, args := sqlutil.StringInQuery(`SELECT DISTINCT code FROM openlist_index_work WHERE file_source_id = ? AND code IN (%s)`,
			codes[start:min(start+writeBatchSize, len(codes))])
		if err := s.collectCodes(ctx, query, append([]any{sourceID}, args...), held); err != nil {
			return nil, err
		}
	}
	return held, nil
}

// collectCodes adds the codes a one-column query returns to codes.
func (s *Store) collectCodes(ctx context.Context, query string, args []any, codes map[string]bool) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return err
		}
		codes[code] = true
	}
	return rows.Err()
}

func (s *Store) childPaths(ctx context.Context, table string, sourceID int64, dir string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path FROM `+table+` WHERE file_source_id = ? AND parent_path = ?`, sourceID, dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	paths := map[string]bool{}
	for rows.Next() {
		var child string
		if err := rows.Scan(&child); err != nil {
			return nil, err
		}
		paths[child] = true
	}
	return paths, rows.Err()
}

// writeWorks writes work folders in one transaction. A folder it adds whose
// code is one of added is marked added at stamp; a folder already written
// keeps its mark.
func (s *Store) writeWorks(ctx context.Context, sourceID int64, dir string, works []WorkFolder, added map[string]bool, stamp string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	upsert, err := tx.PrepareContext(ctx, `
		INSERT INTO openlist_index_work (file_source_id, path, parent_path, code, name, modified_at, remote_id, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(file_source_id, path) DO UPDATE SET
			parent_path = excluded.parent_path, code = excluded.code, name = excluded.name,
			modified_at = excluded.modified_at, remote_id = excluded.remote_id`)
	if err != nil {
		return err
	}
	defer func() { _ = upsert.Close() }()
	for _, work := range works {
		var modified, addedAt any
		if !work.Modified.IsZero() {
			modified = work.Modified.UTC().Format(time.RFC3339)
		}
		if added[work.Code] {
			addedAt = stamp
		}
		if _, err := upsert.ExecContext(ctx, sourceID, work.Path, dir, work.Code, work.Name, modified, WorkID(work.Code), addedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) addDirs(ctx context.Context, sourceID int64, dir string, depth int, paths []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	insert, err := tx.PrepareContext(ctx, `INSERT INTO openlist_index_dir (file_source_id, path, parent_path, depth, status)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(file_source_id, path) DO NOTHING`)
	if err != nil {
		return err
	}
	defer func() { _ = insert.Close() }()
	for _, child := range paths {
		if _, err := insert.ExecContext(ctx, sourceID, child, dir, depth, DirPending); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) dropWorks(ctx context.Context, sourceID int64, paths []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, workPath := range paths {
		if _, err := tx.ExecContext(ctx, `DELETE FROM openlist_index_work WHERE file_source_id = ? AND path = ?`, sourceID, workPath); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dropSubtree deletes a folder the server no longer lists and everything
// below it.
func (s *Store) dropSubtree(ctx context.Context, sourceID int64, dir string) error {
	condition, args := subtreeRange("path", dir)
	args = append([]any{sourceID}, args...)
	if err := s.execInBatches(ctx, `DELETE FROM openlist_index_work WHERE rowid IN (
		SELECT rowid FROM openlist_index_work WHERE file_source_id = ? AND `+condition+` LIMIT ?)`, args...); err != nil {
		return err
	}
	return s.execInBatches(ctx, `DELETE FROM openlist_index_dir WHERE rowid IN (
		SELECT rowid FROM openlist_index_dir WHERE file_source_id = ? AND `+condition+` LIMIT ?)`, args...)
}
