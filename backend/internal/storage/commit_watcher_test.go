package storage

import (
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

func drain(changes <-chan struct{}) {
	for {
		select {
		case <-changes:
		default:
			return
		}
	}
}
