package httpapi

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage"
)

func withDatabaseBusyRetry(ctx context.Context, operation func() error) error {
	return storage.WithBusyRetry(ctx, operation)
}

func beginTxWithDatabaseBusyRetry(ctx context.Context, db *sqlutil.DB) (*sql.Tx, error) {
	return storage.BeginTxWithBusyRetry(ctx, db)
}
