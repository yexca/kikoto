package library

import "context"

// StoredMediaLocationIDs returns the ids of every local and cached media file
// location, available or not, so cached files derived from a location, such as
// its image thumbnails, are kept while the location exists.
func (s *Store) StoredMediaLocationIDs(ctx context.Context) (map[int64]struct{}, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM media_file_location WHERE location_type IN ('local', 'cache')`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := map[int64]struct{}{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = struct{}{}
	}
	return ids, rows.Err()
}
