package workflow

import (
	"context"
	"testing"
)

// A long queue of one kind of job, such as a bulk Fetch that runs one at a
// time, does not hide the jobs queued after it from scheduling.
func TestQueuedJobSlotsListsOneJobOfEachKind(t *testing.T) {
	db := openWorkflowTestDB(t)
	ctx := context.Background()
	queue := func(code, workerType, resourceKey string) int64 {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		definitionID, err := EnsureDefinition(ctx, tx, code, "Example", "", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		runID, err := InsertRun(ctx, tx, definitionID, code, "Example", "queued", "manual", "synthetic", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		nodeID, err := InsertNodeRun(ctx, tx, runID, NodeRunSpec{NodeID: "run", NodeType: "example_type", DisplayName: "Run", Position: 1, Status: "queued"})
		if err != nil {
			t.Fatal(err)
		}
		jobID, err := InsertJob(ctx, tx, runID, JobSpec{NodeRunID: nodeID, WorkerType: workerType, Status: "queued", ResourceKey: resourceKey})
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return jobID
	}
	firstFetch := queue("example_fetch", "example_fetch_worker", "remote:source-a")
	for range 9 {
		queue("example_fetch", "example_fetch_worker", "remote:source-a")
	}
	otherSource := queue("example_fetch", "example_fetch_worker", "remote:source-b")
	scan := queue("example_scan", "example_scan_worker", "local:scan")

	slots, err := NewStore(db).QueuedJobSlots(ctx, QueuedJobFilter{Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	got := []int64{}
	for _, slot := range slots {
		got = append(got, slot.JobID)
	}
	want := []int64{firstFetch, otherSource, scan}
	if len(got) != len(want) {
		t.Fatalf("queued slots = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("queued slots = %v, want %v", got, want)
		}
	}
}

// The executor claims the first queued job, in queue order, that the running
// jobs admit: a job sharing a key with a running one is passed over, a full
// executor claims nothing, and a waiting exclusive job holds back the jobs
// queued after it until it can run alone.
func TestSchedulePolicyPicksTheFirstAdmittedJobInQueueOrder(t *testing.T) {
	policy := SchedulePolicy{
		Capacity:  2,
		Keys:      func(job JobSlot) []string { return []string{"workflow:" + job.WorkflowCode, job.ResourceKey} },
		Exclusive: func(job JobSlot) bool { return job.WorkerType == "maintenance" },
	}
	scan := JobSlot{JobID: 1, WorkflowCode: "example_scan", ResourceKey: "library"}
	secondScan := JobSlot{JobID: 2, WorkflowCode: "example_scan", ResourceKey: "other"}
	cleanup := JobSlot{JobID: 3, WorkflowCode: "example_cleanup", ResourceKey: "library"}
	sync := JobSlot{JobID: 4, WorkflowCode: "example_sync", ResourceKey: "provider"}
	fetch := JobSlot{JobID: 5, WorkflowCode: "example_fetch", ResourceKey: "source"}
	maintenance := JobSlot{JobID: 6, WorkflowCode: "example_maintenance", WorkerType: "maintenance"}

	for _, test := range []struct {
		name    string
		running []JobSlot
		queued  []JobSlot
		want    int64
	}{
		{name: "head of an idle queue", queued: []JobSlot{cleanup, sync}, want: cleanup.JobID},
		{name: "same workflow and same resource are passed over", running: []JobSlot{scan}, queued: []JobSlot{secondScan, cleanup, sync}, want: sync.JobID},
		{name: "full executor", running: []JobSlot{scan, sync}, queued: []JobSlot{fetch}},
		{name: "exclusive job waits and holds back later jobs", running: []JobSlot{scan}, queued: []JobSlot{maintenance, sync}},
		{name: "jobs queued before a waiting exclusive job still start", running: []JobSlot{scan}, queued: []JobSlot{sync, maintenance}, want: sync.JobID},
		{name: "exclusive job runs alone", queued: []JobSlot{maintenance, sync}, want: maintenance.JobID},
		{name: "running exclusive job admits nothing", running: []JobSlot{maintenance}, queued: []JobSlot{sync}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, ok := policy.Pick(test.running, test.queued)
			if filled := policy.Fill(test.running, test.queued); ok != (len(filled) > 0) || ok && filled[0].JobID != got.JobID {
				t.Fatalf("fill starts %+v, pick %d (ok %v)", filled, got.JobID, ok)
			}
			if test.want == 0 {
				if ok {
					t.Fatalf("picked job %d, want none", got.JobID)
				}
				return
			}
			if !ok || got.JobID != test.want {
				t.Fatalf("picked job %d (ok %v), want %d", got.JobID, ok, test.want)
			}
		})
	}
}

// A job that works in steps gives up its slot only for a queued job that waits
// for that slot or for one of its keys, never for one that may start anyway.
func TestSchedulePolicyYieldsOnlyToAJobItHoldsBack(t *testing.T) {
	policy := SchedulePolicy{
		Capacity: 2,
		Keys:     func(job JobSlot) []string { return []string{job.ResourceKey} },
	}
	transcription := JobSlot{JobID: 1, ResourceKey: "transcription"}
	sync := JobSlot{JobID: 2, ResourceKey: "provider"}
	for _, test := range []struct {
		name    string
		running []JobSlot
		queued  []JobSlot
		want    bool
	}{
		{name: "nothing waits", running: []JobSlot{transcription}},
		{name: "a waiting job starts beside it", running: []JobSlot{transcription}, queued: []JobSlot{sync}},
		{name: "a waiting job needs its key", running: []JobSlot{transcription}, queued: []JobSlot{{JobID: 3, ResourceKey: "transcription"}}, want: true},
		{name: "a waiting job needs its slot", running: []JobSlot{transcription, sync}, queued: []JobSlot{{JobID: 4, ResourceKey: "source"}}, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := policy.Yields(test.running, transcription.JobID, test.queued); got != test.want {
				t.Fatalf("yields = %v, want %v", got, test.want)
			}
		})
	}
}
