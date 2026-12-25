package workflow

import "context"

// BellStamp is a cheap, server-wide read of what the header bell is decided
// from: which runs exist in which status and when they last finished, the
// undismissed notifications and how many are unread, the pending candidates,
// the run reviews, and the metadata issues. It changes when a run starts or
// finishes, a notification arrives, is read, or is dismissed, a candidate or
// review is added or settled, or a metadata issue opens or closes. A running job's heartbeat or progress
// leaves it unchanged, so the event stream reads a bell only when the stamp
// moves. It is a hint, not the bell: a change it cannot see, such as a
// remote source filling a work a provider reports as not found, reaches the
// bell through the event stream's fallback read.
func (s *Store) BellStamp(ctx context.Context) (string, error) {
	var stamp string
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE((SELECT MAX(id) FROM workflow_run), 0) || '|' ||
			COALESCE((SELECT group_concat(status || '=' || runs || '@' || finished, ',') FROM (
				SELECT status, COUNT(*) AS runs, COALESCE(MAX(finished_at), '') AS finished
				FROM workflow_run GROUP BY status ORDER BY status
			)), '') || '|' ||
			(SELECT COUNT(*) || '/' || COALESCE(MAX(id), 0) || '/' || COALESCE(SUM(read_at IS NULL), 0) || '/' || COALESCE(MAX(sequence), 0)
				FROM workflow_notification WHERE dismissed_at IS NULL) || '|' ||
			(SELECT COUNT(*) || '/' || COALESCE(MAX(id), 0) FROM workflow_candidate
				WHERE status NOT IN ('accepted', 'rejected', 'ignored', 'resolved')) || '|' ||
			(SELECT COUNT(*) || '/' || COALESCE(MAX(id), 0) FROM workflow_run_review WHERE status = 'reviewed') || '|' ||
			(SELECT COALESCE(SUM(status = 'failed'), 0) || '/' ||
				COALESCE(SUM(status = 'unavailable' AND dismissed_at IS NULL), 0)
				FROM work_metadata_sync_state)
	`).Scan(&stamp)
	return stamp, err
}
