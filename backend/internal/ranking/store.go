// Package ranking keeps dated snapshots of the DLsite voice rankings and of
// remote sources' popular lists. It owns the tracked lists with their pull
// schedules, the runs that pull them, the recorded history with its retention,
// and what each account last displayed. Which rankings are tracked, how often
// each is pulled, and how long history is kept are shared configuration; what
// an account has seen is personal. Entries are catalog codes: a pull never
// creates a work, syncs metadata, tracks, fetches, or tags.
//
// The package answers no request and contacts no provider. Its callers check
// permissions, pull through a Puller, and show the codes with their works.
package ranking

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// Store reads and writes the ranking tables.
type Store struct {
	db        *sqlutil.DB
	workflows *workflow.Store
	// remoteResourceKey names the queue resource of a remote source, so a pull
	// of its list waits for the source's other jobs.
	remoteResourceKey func(ctx context.Context, sourceID int64) (string, error)
}

// NewStore returns the store. remoteResourceKey names the queue resource a job
// that reads a remote source holds.
func NewStore(db *sqlutil.DB, workflows *workflow.Store, remoteResourceKey func(ctx context.Context, sourceID int64) (string, error)) *Store {
	return &Store{db: db, workflows: workflows, remoteResourceKey: remoteResourceKey}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
