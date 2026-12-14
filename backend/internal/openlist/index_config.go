package openlist

import "context"

// This file brings an index to its source's settings, and holds the source
// change whose work check waits for the index to be complete.

// Change is what Configure did to an index.
type Change int

const (
	// ChangeNone kept the index as it was.
	ChangeNone Change = iota
	// ChangeNew started an empty index.
	ChangeNew
	// ChangeScope dropped an index read under another address, username,
	// or root, and started an empty one.
	ChangeScope
	// ChangeDepth kept what is still in scope at a new folder depth.
	ChangeDepth
)

// Configure brings a source's index to its current settings. Another
// address, username, or root drops every row; another folder depth keeps the
// rows still in scope: a deeper index marks its deepest listed folders
// pending, to find the folders below them, and a shallower one drops what lies
// below it. Either change stops an active run first.
func (s *Store) Configure(ctx context.Context, scope Scope) (Change, error) {
	scope = scope.normalized()
	unlock := s.lock(scope.SourceID)
	defer unlock()
	return s.configure(ctx, scope)
}

func (s *Store) configure(ctx context.Context, scope Scope) (Change, error) {
	row, ok, err := readState(ctx, s.db, scope.SourceID)
	if err != nil {
		return ChangeNone, err
	}
	switch {
	case !ok:
		return ChangeNew, s.reset(ctx, scope, false)
	case row.key != scope.Key:
		s.stopAndWait(scope.SourceID)
		return ChangeScope, s.reset(ctx, scope, true)
	case row.depth != scope.Depth:
		s.stopAndWait(scope.SourceID)
		return ChangeDepth, s.changeDepth(ctx, scope, row.depth)
	}
	return ChangeNone, nil
}

// reset drops a source's rows and starts an empty index with a pending root.
func (s *Store) reset(ctx context.Context, scope Scope, existing bool) error {
	if existing {
		for _, table := range []string{"openlist_index_work", "openlist_index_dir"} {
			if err := s.execInBatches(ctx, `DELETE FROM `+table+` WHERE rowid IN (
				SELECT rowid FROM `+table+` WHERE file_source_id = ? LIMIT ?)`, scope.SourceID); err != nil {
				return err
			}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO openlist_index_state (file_source_id, scope_key, scan_depth) VALUES (?, ?, ?)
		ON CONFLICT(file_source_id) DO UPDATE SET
			scope_key = excluded.scope_key, scan_depth = excluded.scan_depth,
			last_complete_at = NULL, last_attempt_at = NULL, last_status = 'never', stop_reason = NULL,
			refresh_accepted = NULL, pending_check_reason = NULL,
			run_kind = NULL, run_path = NULL, run_recursive = 0, run_started_at = NULL`,
		scope.SourceID, scope.Key, scope.Depth); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM openlist_index_dir WHERE file_source_id = ?`, scope.SourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO openlist_index_dir (file_source_id, path, parent_path, depth, status)
		VALUES (?, ?, NULL, 0, ?)`, scope.SourceID, scope.Root, DirPending); err != nil {
		return err
	}
	return tx.Commit()
}

// changeDepth keeps the rows still in scope at a new folder depth. A deeper
// index that is left incomplete also forgets when it was last complete, so
// the runs that list its new levels build the index, as a first listing
// does, instead of marking the works they find there added (see
// Store.OnAdded): those were on the server all along. One that stays complete
// keeps the time, since it has no folder whose listing could reach deeper.
func (s *Store) changeDepth(ctx context.Context, scope Scope, previous int) error {
	if scope.Depth > previous {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?
			WHERE file_source_id = ? AND depth = ? AND status = ?`, DirPending, scope.SourceID, previous-1, DirListed); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE openlist_index_state SET scan_depth = ?,
			last_complete_at = CASE WHEN EXISTS (
				SELECT 1 FROM openlist_index_dir WHERE file_source_id = ? AND status <> ?) THEN NULL ELSE last_complete_at END
			WHERE file_source_id = ?`, scope.Depth, scope.SourceID, DirListed, scope.SourceID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := s.execInBatches(ctx, `DELETE FROM openlist_index_dir WHERE rowid IN (
		SELECT rowid FROM openlist_index_dir WHERE file_source_id = ? AND depth >= ? LIMIT ?)`, scope.SourceID, scope.Depth); err != nil {
		return err
	}
	if err := s.execInBatches(ctx, `DELETE FROM openlist_index_work WHERE rowid IN (
		SELECT work.rowid FROM openlist_index_work AS work
		WHERE work.file_source_id = ? AND NOT EXISTS (
			SELECT 1 FROM openlist_index_dir AS dir WHERE dir.file_source_id = work.file_source_id AND dir.path = work.parent_path)
		LIMIT ?)`, scope.SourceID); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE openlist_index_dir SET dir_count = 0 WHERE file_source_id = ? AND depth = ?`,
		scope.SourceID, scope.Depth-1); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE openlist_index_state SET scan_depth = ? WHERE file_source_id = ?`, scope.Depth, scope.SourceID)
	return err
}

// execInBatches runs a delete or update whose last parameter is a row limit
// until it changes fewer rows than the limit, so no one transaction holds the
// writer for long. The statement must not select a row it already changed.
func (s *Store) execInBatches(ctx context.Context, query string, args ...any) error {
	for {
		result, err := s.db.ExecContext(ctx, query, append(args, writeBatchSize)...)
		if err != nil {
			return err
		}
		if affected, err := result.RowsAffected(); err != nil || affected < writeBatchSize {
			return err
		}
	}
}

// MarkRootPending marks the listed root of a source's index pending, for a
// root about to be listed again that a source change must wait for: a source
// switched back on is checked against a new listing of its root, not the one
// it kept while it was off. The index is not complete until a run lists the
// root. A failed root keeps its status, which leaves the index incomplete as
// well.
func (s *Store) MarkRootPending(ctx context.Context, scope Scope) error {
	scope = scope.normalized()
	_, err := s.db.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?
		WHERE file_source_id = ? AND path = ? AND status = ? AND EXISTS (
			SELECT 1 FROM openlist_index_state WHERE file_source_id = ? AND scope_key = ?)`,
		DirPending, scope.SourceID, scope.Root, DirListed, scope.SourceID, scope.Key)
	return err
}

// AwaitComplete records a source change whose work check waits for the index
// to be complete, then settles it.
func (s *Store) AwaitComplete(ctx context.Context, scope Scope, reason string) error {
	scope = scope.normalized()
	if _, err := s.db.ExecContext(ctx, `UPDATE openlist_index_state SET pending_check_reason = ? WHERE file_source_id = ? AND scope_key = ?`,
		reason, scope.SourceID, scope.Key); err != nil {
		return err
	}
	return s.Settle(ctx, scope)
}

// Settle calls OnComplete for a waiting source change once the index is
// complete. The change is cleared first, so it is reported once. A run
// settles as it ends, and a change recorded while one is active settles at
// once if the index is already complete.
func (s *Store) Settle(ctx context.Context, scope Scope) error {
	scope = scope.normalized()
	row, ok, err := s.current(ctx, scope)
	if err != nil || !ok || !row.pendingCheck.Valid {
		return err
	}
	status, _, err := s.status(ctx, scope)
	if err != nil || status != IndexComplete {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE openlist_index_state SET pending_check_reason = NULL
		WHERE file_source_id = ? AND pending_check_reason = ?`, scope.SourceID, row.pendingCheck.String)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 1 && s.OnComplete != nil {
		s.OnComplete(ctx, scope.SourceID, row.pendingCheck.String)
	}
	return nil
}

// Indexed reports whether a source has an index row at all, so a source
// saved before indexes existed can have its root listed once.
func (s *Store) Indexed(ctx context.Context, sourceID int64) (bool, error) {
	_, ok, err := readState(ctx, s.db, sourceID)
	return ok, err
}
