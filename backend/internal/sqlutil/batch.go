package sqlutil

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// readBatchSize bounds one IN list well below SQLite's 32766 parameters.
const readBatchSize = 5000

// Querier is satisfied by *DB, *sql.DB, *sql.Tx, and *sql.Conn.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// ReadBatches runs query, whose one %s takes the placeholders of an IN list,
// for up to 5000 values at a time and calls scan for each row. fixed binds
// before the list. No values run no statement.
func ReadBatches[T any](ctx context.Context, db Querier, query string, fixed []any, values []T, scan func(*sql.Rows) error) error {
	for batch := range slices.Chunk(values, readBatchSize) {
		args := append(make([]any, 0, len(fixed)+len(batch)), fixed...)
		for _, value := range batch {
			args = append(args, value)
		}
		rows, err := db.QueryContext(ctx, fmt.Sprintf(query, Placeholders(len(batch))), args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			if err := scan(rows); err != nil {
				_ = rows.Close()
				return err
			}
		}
		if err := CloseRows(rows); err != nil {
			return err
		}
	}
	return nil
}
