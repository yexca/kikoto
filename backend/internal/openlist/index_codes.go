package openlist

import (
	"context"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Codes is a query whose one column, code, holds the codes of the work
// folders an index holds in a folder's subtree, the folder included; the
// root's when dir is empty. A code two folders carry repeats. It lets another
// package's statement read from the index without naming its tables. found is
// false while the index was read under other settings or does not hold the
// folder.
func (s *Store) Codes(ctx context.Context, scope Scope, dir string) (query string, args []any, found bool, err error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return "", nil, false, err
	}
	if dir == "" {
		dir = scope.Root
	}
	dir = CleanPath(dir)
	if dir != scope.Root {
		if ok, err := s.hasDir(ctx, scope.SourceID, dir); err != nil || !ok {
			return "", nil, false, err
		}
	}
	condition, rangeArgs := subtreeRange("path", dir)
	return `SELECT code FROM openlist_index_work WHERE file_source_id = ? AND ` + condition,
		append([]any{scope.SourceID}, rangeArgs...), true, nil
}

// AddedCodes is Codes over the work folders an index run marked added: those
// whose code the index held nowhere before, added after the index was first
// complete and since the source last turned its automatic card fill on (see
// ClearAdded).
func (s *Store) AddedCodes(ctx context.Context, scope Scope) (query string, args []any, found bool, err error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return "", nil, false, err
	}
	return `SELECT code FROM openlist_index_work WHERE file_source_id = ? AND added_at IS NOT NULL`, []any{scope.SourceID}, true, nil
}

// ClearAdded forgets which of a source's work folders were marked added, for
// a source that turns its automatic card fill on: that fill reads only the
// codes added after. Run it in the transaction that saves the setting.
func ClearAdded(ctx context.Context, db sqlutil.Execer, sourceID int64) error {
	_, err := db.ExecContext(ctx, `UPDATE openlist_index_work SET added_at = NULL WHERE file_source_id = ? AND added_at IS NOT NULL`, sourceID)
	return err
}

// HeldAmong returns which of the codes a work folder of the index carries,
// whether or not the index is complete. An index that follows other settings
// than scope holds none.
func (s *Store) HeldAmong(ctx context.Context, scope Scope, codes []string) (map[string]bool, error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return map[string]bool{}, err
	}
	return s.heldCodes(ctx, scope.SourceID, codes)
}

// CodesAmong is Codes over the whole index, kept to the given codes: those of
// them a work folder of the index still carries.
func (s *Store) CodesAmong(ctx context.Context, scope Scope, codes []string) (query string, args []any, found bool, err error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return "", nil, false, err
	}
	query, args = sqlutil.StringInQuery(`SELECT code FROM openlist_index_work WHERE file_source_id = ? AND code IN (%s)`, codes)
	return query, append([]any{scope.SourceID}, args...), true, nil
}
