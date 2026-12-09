package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCommitWatcherSignalsCommitsAndHoldsNoPoolConnection(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "kikoto.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE note (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	watcher := NewCommitWatcher(db, 20*time.Millisecond)
	changes, unsubscribe := watcher.Subscribe()
	defer unsubscribe()

	// An idle database signals nothing once the watch has started.
	time.Sleep(100 * time.Millisecond)
	drain(changes)
	select {
	case <-changes:
		t.Fatal("an idle database signalled a change")
	case <-time.After(150 * time.Millisecond):
	}
	if inUse := db.Readers().Stats().InUse; inUse != 0 {
		t.Fatalf("the watch holds %d reader pool connections", inUse)
	}

	if _, err := db.Exec(`INSERT INTO note (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("a commit was not signalled")
	}
}

func TestCommitWatcherSignalsInMemoryDatabasesOnATimer(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	changes, unsubscribe := NewCommitWatcher(db, 20*time.Millisecond).Subscribe()
	defer unsubscribe()
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("an in-memory database was never signalled")
	}
}

// Commits that leave the stamp unchanged, such as a running job's heartbeats,
// signal nothing until the fallback period passes; a commit that changes it
// signals at once.
func TestStampWatcherSignalsOnlyStampChangesAndTheFallback(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "kikoto.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, statement := range []string{
		`CREATE TABLE note (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE heartbeat (id INTEGER PRIMARY KEY, beat INTEGER)`,
		`INSERT INTO heartbeat (id, beat) VALUES (1, 0)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	read := func(ctx context.Context) (string, error) {
		var stamp string
		err := db.QueryRowContext(ctx, `SELECT CAST(COUNT(*) AS TEXT) FROM note`).Scan(&stamp)
		return stamp, err
	}
	beat := func() {
		t.Helper()
		if _, err := db.Exec(`UPDATE heartbeat SET beat = beat + 1 WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
	}
	run := func(fallback time.Duration) <-chan struct{} {
		t.Helper()
		changes, unsubscribe := NewStampWatcher(NewCommitWatcher(db, 10*time.Millisecond), read, 10*time.Millisecond, fallback).Subscribe()
		t.Cleanup(unsubscribe)
		select {
		case <-changes:
		case <-time.After(2 * time.Second):
			t.Fatal("the watch did not signal its start")
		}
		return changes
	}

	changes := run(time.Hour)
	for range 5 {
		beat()
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case <-changes:
		t.Fatal("commits that left the stamp unchanged signalled a change")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := db.Exec(`INSERT INTO note (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("a commit that changed the stamp was not signalled")
	}

	fallback := run(50 * time.Millisecond)
	deadline := time.After(2 * time.Second)
	for signalled := false; !signalled; {
		beat()
		select {
		case <-fallback:
			signalled = true
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatal("commits never reached the fallback signal")
		}
	}
}

func drain(changes <-chan struct{}) {
	for {
		select {
		case <-changes:
		default:
			return
		}
	}
}
