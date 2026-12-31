package httpapi

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// queryInt64Batches is sqlutil.ReadBatches on the server's database: template,
// whose %s takes an IN list, runs once per batch of values, with fixedArgs
// bound before the list. Each result row must belong to one listed value, so a
// batch never splits a row's aggregate.
func (s *Server) queryInt64Batches(ctx context.Context, template string, values []int64, fixedArgs []any, scan func(*sql.Rows) error) error {
	return sqlutil.ReadBatches(ctx, s.db, template, fixedArgs, values, scan)
}

func (s *Server) scanQueryRows(ctx context.Context, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
