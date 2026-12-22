package workflow

import "database/sql"

// The database owns the queue; the wake channel only tells an idle job worker
// to read it before its next poll. One pending wake is enough for any number
// of queued jobs: a worker that claims a job wakes the next one, so the free
// workers fill up one after another and stop when none finds a job.

// CommitQueuedJob commits tx, which queued at least one job, and then wakes a
// job worker. A caller that tries to run the job itself right after the
// commit commits tx directly, so no worker claims the job first.
func (s *Store) CommitQueuedJob(tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		return err
	}
	s.WakeJobWorker()
	return nil
}

// WakeJobWorker asks one idle job worker to look for a due job now. It never
// blocks, and wakes that no worker has taken yet count as one.
func (s *Store) WakeJobWorker() {
	select {
	case s.jobWake <- struct{}{}:
	default:
	}
}

// JobWake delivers the wakes to the job workers.
func (s *Store) JobWake() <-chan struct{} { return s.jobWake }
