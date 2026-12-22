package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

type codedError int

func (err codedError) Error() string { return "coded" }

func (err codedError) Code() int { return int(err) }

// Busy is read from SQLite's result code, never from an error's words.
func TestIsBusyErrorReadsTheResultCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "busy.db")
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	holder, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close() }()
	for _, statement := range []string{"CREATE TABLE busy_values(value TEXT)", "BEGIN IMMEDIATE"} {
		if _, err := holder.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	_, locked := db.ExecContext(ctx, "INSERT INTO busy_values VALUES ('synthetic')")
	if _, err := holder.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	// A trigger can raise the same words under a constraint code.
	if _, err := db.Exec("CREATE TRIGGER refuse BEFORE INSERT ON busy_values BEGIN SELECT RAISE(ABORT, 'database is locked'); END"); err != nil {
		t.Fatal(err)
	}
	_, refused := db.Exec("INSERT INTO busy_values VALUES ('synthetic')")

	for name, test := range map[string]struct {
		err  error
		busy bool
	}{
		"held write lock":      {err: locked, busy: true},
		"wrapped":              {err: fmt.Errorf("save: %w", locked), busy: true},
		"joined":               {err: errors.Join(errors.New("other"), locked), busy: true},
		"extended busy code":   {err: codedError(517), busy: true},
		"locked table":         {err: codedError(6), busy: true},
		"other code":           {err: refused},
		"words without a code": {err: errors.New("database is locked")},
		"no error":             {},
	} {
		if name != "no error" && test.err == nil {
			t.Fatalf("%s: expected an error", name)
		}
		if got := IsBusyError(test.err); got != test.busy {
			t.Errorf("%s: IsBusyError(%v) = %v, want %v", name, test.err, got, test.busy)
		}
	}
}

func TestBoundedTransactionRestoresConnectionPolicyAfterCommitAndCancellation(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "bounded.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE bounded_values(value TEXT)"); err != nil {
		t.Fatal(err)
	}
	for _, commit := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		tx, release, err := BeginBoundedTx(ctx, db)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO bounded_values VALUES ('synthetic')"); err != nil {
			t.Fatal(err)
		}
		if commit {
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
		} else {
			cancel()
		}
		release()
		release()
		cancel()
		var timeout int
		if err := db.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil {
			t.Fatal(err)
		}
		if timeout != sqliteBusyTimeoutMillis {
			t.Fatalf("leased wait policy leaked: %d", timeout)
		}
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM bounded_values").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("canceled transaction kept writes: %d", count)
	}
}
