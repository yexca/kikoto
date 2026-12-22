package storage

import (
	"context"
	"database/sql"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const busyRetryAttempts = 4

// WithBusyRetry runs operation again, after a short growing delay, while
// SQLite refuses it because of a lock held elsewhere.
func WithBusyRetry(ctx context.Context, operation func() error) error {
	var err error
	for attempt := 0; attempt < busyRetryAttempts; attempt++ {
		err = operation()
		if err == nil || !IsBusyError(err) || attempt == busyRetryAttempts-1 {
			return err
		}
		delay := time.Duration(25*(1<<attempt)) * time.Millisecond
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

// BeginTxWithBusyRetry begins a transaction under WithBusyRetry.
func BeginTxWithBusyRetry(ctx context.Context, db *sqlutil.DB) (*sql.Tx, error) {
	var tx *sql.Tx
	err := WithBusyRetry(ctx, func() error {
		var err error
		tx, err = db.BeginTx(ctx, nil)
		return err
	})
	return tx, err
}
