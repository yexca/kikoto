package library

import "context"

const outdatedSnapshotCardSummariesSQL = `
	SELECT summary.snapshot_id
	FROM metadata_snapshot_card_summary AS summary
	WHERE (summary.version < ? OR summary.version > ?)
		AND NOT EXISTS (
			SELECT 1 FROM metadata_snapshot_card_summary_dirty AS dirty
			WHERE dirty.snapshot_id = summary.snapshot_id
		)`

// QueueOutdatedSnapshotCardSummaries queues every snapshot whose card summary
// has another version than SnapshotCardSummaryVersion for a rebuild. It takes
// the writer only when there is one.
func (s *Store) QueueOutdatedSnapshotCardSummaries(ctx context.Context) error {
	version := SnapshotCardSummaryVersion
	var outdated bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS ("+outdatedSnapshotCardSummariesSQL+")", version, version).Scan(&outdated); err != nil || !outdated {
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO metadata_snapshot_card_summary_dirty (snapshot_id)"+outdatedSnapshotCardSummariesSQL, version, version)
	return err
}
