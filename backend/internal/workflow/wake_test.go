package workflow

import (
	"context"
	"testing"
)

func TestCommitQueuedJobWakesAWorkerOnlyOnceTheJobIsCommitted(t *testing.T) {
	db := openWorkflowTestDB(t)
	store := NewStore(db)
	woken := func() bool {
		select {
		case <-store.JobWake():
			return true
		default:
			return false
		}
	}

	abandoned, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := abandoned.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := store.CommitQueuedJob(abandoned); err == nil || woken() {
		t.Fatalf("a failed commit returned %v; want an error and no wake", err)
	}

	for range 2 {
		tx, err := db.BeginTx(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.CommitQueuedJob(tx); err != nil {
			t.Fatal(err)
		}
	}
	if !woken() || woken() {
		t.Fatal("two commits no worker has seen yet must leave exactly one wake")
	}
}
