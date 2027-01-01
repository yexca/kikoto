package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Run from backend/:
//
//	go test ../scripts/check-httpapi-sql.go ../scripts/check-httpapi-sql_test.go

// A statement passed through a wrapper counts at each call of the wrapper,
// whether the wrapper is a method, a function that calls another wrapper, or
// a named closure, and the call inside the wrapper does not count again.
func TestStatementsPassedThroughHelpersCountAtEachCall(t *testing.T) {
	dir := t.TempDir()
	source := `package api

import (
	"context"
	"database/sql"
	"net/url"

	"example.test/sqlutil"
)

type Server struct{ db *sql.DB }

func (s *Server) execQuietly(ctx context.Context, operation string, query string, args ...any) {
	_, _ = s.db.ExecContext(ctx, query, args...)
}

func (s *Server) touch(ctx context.Context, where string) {
	s.execQuietly(ctx, "touch", "UPDATE item SET seen = 1 WHERE "+where)
}

func (s *Server) readItems(ctx context.Context, template string, ids []int64, scan func(*sql.Rows) error) error {
	return sqlutil.ReadBatches(ctx, s.db, template, nil, ids, scan)
}

func (s *Server) handler(ctx context.Context, tx *sql.Tx, link *url.URL) {
	s.execQuietly(ctx, "one", "DELETE FROM item")
	s.execQuietly(ctx, "two", "DELETE FROM other")
	s.touch(ctx, "id = 1")
	s.touch(ctx, "id = 2")
	exec := func(statement string) { _, _ = tx.ExecContext(ctx, statement) }
	exec("UPDATE item SET a = 1")
	exec("UPDATE item SET b = 1")
	_ = s.db.QueryRowContext(ctx, "SELECT 1")
	_, _ = sqlutil.InsertID(ctx, tx, "INSERT INTO item DEFAULT VALUES")
	_ = sqlutil.ReadBatches(ctx, s.db, "SELECT code FROM item WHERE code IN (%s)", nil, []string{"a"}, nil)
	_ = s.readItems(ctx, "SELECT id FROM item WHERE id IN (%s)", []int64{1}, nil)
	_ = s.readItems(ctx, "SELECT id FROM other WHERE id IN (%s)", []int64{1}, nil)
	_ = link.Query()
	_ = func(name string) string { return name }("not a statement")
}
`
	if err := os.WriteFile(filepath.Join(dir, "api.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api_test.go"), []byte("package api\n\nfunc init() { _, _ = (*Server)(nil).db.Exec(\"SELECT 1\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	counts, helpers, err := countStatements(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Two execQuietly calls, two touch calls, two exec calls, the row query,
	// the insert, the batch read and two readItems calls.
	if got := counts[filepath.ToSlash(filepath.Join(dir, "api.go"))]; got != 11 {
		t.Fatalf("statements = %d (%v), want 11", got, counts)
	}
	for name, position := range map[string]int{"execQuietly": 2, "touch": 1, "exec": 0, "readItems": 1} {
		if got, ok := helpers[name]; !ok || got != position {
			t.Fatalf("helper %s = %d, %t; want statement argument %d (helpers %v)", name, got, ok, position, helpers)
		}
	}
	if len(helpers) != 4 {
		t.Fatalf("helpers = %v, want execQuietly, touch, exec, and readItems", helpers)
	}
}

// A statement that names an owned table is found wherever its text is, while a
// longer name, an identifier, a comment, and a test file are not mentions.
func TestOwnedTablesAreFoundInStatementText(t *testing.T) {
	dir := t.TempDir()
	source := `package api

// The chart_list table is described here.
const chart_list = "chart_list_retention_days"

const where = "id IN (SELECT chart_id FROM Chart_Entry)"

var query = ` + "`" + `SELECT item.id
	FROM item
	JOIN chart_list AS list ON list.id = item.list_id
	JOIN chart_list AS other ON other.id = list.other_id` + "`" + `
`
	if err := os.WriteFile(filepath.Join(dir, "api.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api_test.go"), []byte("package api\n\nconst seed = \"DELETE FROM chart_list\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := ownedTableMentions(dir, map[string][]string{"chart": {"chart_list", "chart_entry"}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.ToSlash(filepath.Join(dir, "api.go"))
	want := []string{
		path + ":6 names the table chart_entry, which internal/chart owns.",
		path + ":10 names the table chart_list, which internal/chart owns.",
	}
	if !slices.Equal(found, want) {
		t.Fatalf("mentions = %q, want %q", found, want)
	}
}
