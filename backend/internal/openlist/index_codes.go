package openlist

import "context"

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
