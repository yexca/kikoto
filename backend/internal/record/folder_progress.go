package record

import (
	"context"
	"sync"
	"unicode/utf8"
)

// FolderProgress is how far a viewer got through the available videos and
// audio files a folder holds at any depth, each file counted once. A file
// that is neither finished nor started is not played yet.
type FolderProgress struct {
	Media    int `json:"media"`
	Finished int `json:"finished"`
	Started  int `json:"started"`
}

// progressStarted selects, on record_asset_progress p, a file that stopped
// part way: past the first five seconds and not within five seconds of the
// end. progressFinished selects one played to its end or within five seconds
// of it. A file matches at most one of them.
const (
	progressStarted  = `(p.completed=0 AND p.position_seconds>=5 AND (p.duration_seconds IS NULL OR p.position_seconds < p.duration_seconds-5))`
	progressFinished = `(p.completed=1 OR (p.position_seconds>=5 AND p.duration_seconds IS NOT NULL AND p.position_seconds >= p.duration_seconds-5))`
)

// folderMediaTotals keeps every folder's count of available videos and audio
// files at any depth, as of one catalog version. Only a holder of the catalog
// token changes those files, and releasing it starts a new version, so the
// counts are read again once per change instead of on every listing.
type folderMediaTotals struct {
	mu      sync.Mutex
	version uint64
	byID    map[int64]int
}

// mediaTotals returns the media count of every folder by id. Counts read while
// the catalog token is held are used once and not kept: the catalog may be
// part way through a change.
func (s *Store) mediaTotals(ctx context.Context) (map[int64]int, error) {
	s.totals.mu.Lock()
	defer s.totals.mu.Unlock()
	version := s.catalogVersion.Load()
	if s.totals.byID != nil && s.totals.version == version {
		return s.totals.byID, nil
	}
	busy := len(s.catalog) > 0
	totals, err := s.readMediaTotals(ctx)
	if err != nil {
		return nil, err
	}
	if !busy && len(s.catalog) == 0 && s.catalogVersion.Load() == version {
		s.totals.byID, s.totals.version = totals, version
	}
	return totals, nil
}

func (s *Store) readMediaTotals(ctx context.Context) (map[int64]int, error) {
	parents := map[int64]int64{}
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(parent_id, 0) FROM record_folder`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, parent int64
		if err := rows.Scan(&id, &parent); err != nil {
			_ = rows.Close()
			return nil, err
		}
		parents[id] = parent
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	totals := map[int64]int{}
	rows, err = s.db.QueryContext(ctx, `SELECT folder_id, COUNT(*) FROM record_asset
		WHERE availability='available' AND kind IN ('video','audio') GROUP BY folder_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var folderID int64
		var count int
		if err := rows.Scan(&folderID, &count); err != nil {
			return nil, err
		}
		// Each folder above the file's folder holds it too. The bound stops a
		// parent chain that loops.
		for id, steps := folderID, 0; id != 0 && steps <= len(parents); id, steps = parents[id], steps+1 {
			totals[id] += count
		}
	}
	return totals, rows.Err()
}

// addFolderProgress sets the viewer's progress on each listed child of the
// folder whose path key is parentKey; keys are the children's path keys. A
// folder without videos or audio files has none. The viewer's own progress
// rows drive the count, so its cost follows how much the viewer played rather
// than the size of the library.
func (s *Store) addFolderProgress(ctx context.Context, userID int64, parentKey string, folders []Folder, keys []string) error {
	totals, err := s.mediaTotals(ctx)
	if err != nil {
		return err
	}
	byKey := map[string]*FolderProgress{}
	for i := range folders {
		if media := totals[folders[i].ID]; media > 0 {
			folders[i].Progress = &FolderProgress{Media: media}
			byKey[keys[i]] = folders[i].Progress
		}
	}
	if len(byKey) == 0 || userID <= 0 {
		return nil
	}
	prefix, where := "", ""
	args := []any{}
	if parentKey != "." {
		prefix = parentKey + "/"
		low, high := subtreeBounds(parentKey)
		where = ` AND a.path_key>=? AND a.path_key<?`
		args = append(args, low, high)
	}
	// SQLite counts characters in substr, so the offset counts the prefix's
	// characters, not its bytes. CROSS JOIN keeps the viewer's progress rows
	// as the outer loop.
	rows, err := s.db.QueryContext(ctx, `SELECT substr(rest, 1, instr(rest, '/')-1), SUM(`+progressFinished+`), SUM(`+progressStarted+`)
		FROM (SELECT substr(a.path_key, ?) AS rest, p.completed, p.position_seconds, p.duration_seconds
			FROM record_asset_progress p CROSS JOIN record_asset a ON a.id=p.asset_id
			WHERE p.user_id=? AND a.root_id=1 AND a.availability='available' AND a.kind IN ('video','audio')`+where+`) p
		WHERE instr(rest, '/')>0
		GROUP BY 1`, append([]any{utf8.RuneCountInString(prefix) + 1, userID}, args...)...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var child string
		var finished, started int
		if err := rows.Scan(&child, &finished, &started); err != nil {
			return err
		}
		progress := byKey[prefix+child]
		if progress == nil {
			continue
		}
		// A count read after a change the totals have not caught up with
		// never runs past them.
		progress.Finished = min(finished, progress.Media)
		progress.Started = min(started, progress.Media-progress.Finished)
	}
	return rows.Err()
}
