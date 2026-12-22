package httpapi

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// runNextQueuedWorkflowJob runs one pass of a job worker: the next job the
// running jobs admit, or none.
func (s *Server) runNextQueuedWorkflowJob(ctx context.Context) error {
	_, err := s.runQueuedWorkflowJob(ctx)
	return err
}

// startTestJobWorkers runs the job workers with poll as their only clock.
func startTestJobWorkers(t *testing.T, server *Server, count int, poll <-chan time.Time) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	for range count {
		workers.Go(func() { server.runQueuedWorkflowJobs(ctx, poll) })
	}
	t.Cleanup(func() {
		stop()
		workers.Wait()
	})
}

// queueShortJobs queues count jobs of one workflow in one transaction, as a
// production caller does. No executor knows their type, so each ends at once.
func queueShortJobs(t *testing.T, server *Server, count int) []int64 {
	t.Helper()
	ctx := context.Background()
	tx, err := server.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	definitionID, err := workflow.EnsureDefinition(ctx, tx, "example_short", "Example short", "", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for range count {
		runID, err := workflow.InsertRun(ctx, tx, definitionID, "example_short", "Example short", "queued", "manual", "test", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		nodeID, err := workflow.InsertNodeRun(ctx, tx, runID, workflow.NodeRunSpec{NodeID: "step", NodeType: "example_short", DisplayName: "Step", Position: 1, Status: "queued"})
		if err != nil {
			t.Fatal(err)
		}
		id, err := workflow.InsertJob(ctx, tx, runID, workflow.JobSpec{NodeRunID: nodeID, WorkerType: "example_short", Status: "queued"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := server.workflowStore.CommitQueuedJob(tx); err != nil {
		t.Fatal(err)
	}
	return ids
}

func waitJobsEnded(t *testing.T, db *sqlutil.DB, ids []int64) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for _, id := range ids {
		for {
			status, _, _, _, _ := loadJobState(t, db, id)
			if status == "failed" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("job %d is still %s without a poll", id, status)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
}

// The workers never poll here, so every job starts because its commit woke a
// worker or because the job that held it back ended.
func TestQueuedJobsStartWithoutWaitingForThePoll(t *testing.T) {
	t.Parallel()
	server := NewServer(openMigratedTestDB(t), config.Config{})
	startTestJobWorkers(t, server, workflowJobCapacity, nil)
	for range 3 {
		waitJobsEnded(t, server.db, queueShortJobs(t, server, 3))
	}
}

// A request that runs its own job holds the next one of its workflow back; the
// end of the request wakes a worker for it.
func TestJobHeldBackByARequestStartsWhenTheRequestEnds(t *testing.T) {
	t.Parallel()
	server := NewServer(openMigratedTestDB(t), config.Config{})
	jobs := queueShortJobs(t, server, 2)
	_, end, err := server.leaseInlineWorkflowJob(context.Background(), workflowJobRecord{ID: jobs[0]})
	if err != nil {
		t.Fatal(err)
	}
	poll := make(chan time.Time)
	startTestJobWorkers(t, server, 1, poll)
	// The worker has looked at the queue once it takes a poll.
	poll <- time.Now()
	poll <- time.Now()
	if status, _, _, _, _ := loadJobState(t, server.db, jobs[1]); status != "queued" {
		t.Fatalf("second job is %s beside the first", status)
	}
	end()
	waitJobsEnded(t, server.db, jobs)
}

// A worker takes a poll only while it waits, so taking several shows that it
// waits between attempts instead of trying again at once.
func TestJobWorkerWaitsWhenItClaimsNothing(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		setup func(*testing.T, *Server)
	}{
		{"running job holds the queue back", func(t *testing.T, server *Server) {
			seedQueuedCacheJobs(t, server.db, 1, 2)
			if _, ok, err := server.claimNextQueuedWorkflowJob(context.Background(), "other-lease"); err != nil || !ok {
				t.Fatalf("claim = %v, %v", ok, err)
			}
		}},
		{"claim fails", func(t *testing.T, server *Server) {
			if err := server.db.Close(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := NewServer(openMigratedTestDB(t), config.Config{})
			test.setup(t, server)
			poll := make(chan time.Time)
			startTestJobWorkers(t, server, 1, poll)
			for range 3 {
				select {
				case poll <- time.Now():
				case <-time.After(20 * time.Second):
					t.Fatal("the worker never waited")
				}
			}
		})
	}
}

// The worker that panicked starts again, so what its claim held must be free.
func TestJobClaimThatPanicsReleasesItsLocksAndLease(t *testing.T) {
	t.Parallel()
	server := NewServer(openMigratedTestDB(t), config.Config{})
	server.workflowStore = nil
	err := func() (err error) {
		defer panicguard.Recover("job claim", &err)
		_, err = server.runQueuedWorkflowJob(context.Background())
		return err
	}()
	if !errors.Is(err, panicguard.ErrPanicked) {
		t.Fatalf("claim without a store = %v, want a panic", err)
	}
	if !server.layoutMigrationMu.TryLock() || !server.workflowClaimMu.TryLock() {
		t.Fatal("the claim still holds a mutex")
	}
	if live := server.workflowLeases.live(); len(live) != 0 {
		t.Fatalf("leases still held = %v", live)
	}
}

// A coordinator pass that finds nothing to do leaves the writer to others,
// also while a job is running.
func TestIdleCoordinatorPassDoesNotWrite(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	seedQueuedCacheJobs(t, db, 1)
	if _, ok, err := server.claimNextQueuedWorkflowJob(context.Background(), server.workflowLeases.reserve()); err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	// With the writer taken, any write has to wait for it and is counted.
	writer, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	before := db.WriterStats().WaitCount
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if !server.coordinateWorkflows(ctx, false) {
		t.Fatal("the check for outdated card summaries did not succeed")
	}
	if waits := db.WriterStats().WaitCount - before; waits != 0 {
		t.Fatalf("an idle pass asked for the writer %d times", waits)
	}
}
