package sqlutil

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type gateClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *gateClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *gateClock) Advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(by)
}

func newTestGate() (*WriteGate, *gateClock) {
	clock := &gateClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	gate := NewWriteGate()
	gate.now = clock.Now
	return gate, clock
}

type gateEntry struct {
	name string
	pass uint64
	err  error
}

// queue starts a write of priority that waits at gate, and returns once it waits.
func queue(t *testing.T, ctx context.Context, gate *WriteGate, name string, priority WritePriority, passed chan<- gateEntry) {
	t.Helper()
	gate.mu.Lock()
	before := len(gate.waiters)
	gate.mu.Unlock()
	go func() {
		pass, err := gate.acquire(WithWritePriority(ctx, priority))
		passed <- gateEntry{name: name, pass: pass, err: err}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		gate.mu.Lock()
		waiting := len(gate.waiters)
		gate.mu.Unlock()
		if waiting > before {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s write never waited at the gate", name)
		}
		time.Sleep(time.Millisecond)
	}
}

func nextPass(t *testing.T, passed <-chan gateEntry) gateEntry {
	t.Helper()
	select {
	case entry := <-passed:
		return entry
	case <-time.After(2 * time.Second):
		t.Fatal("no write passed the gate")
		return gateEntry{}
	}
}

func TestWriteGatePassesWritesByPriorityUntilOneHasWaitedTooLong(t *testing.T) {
	gate, clock := newTestGate()
	ctx := context.Background()
	holder, err := gate.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	passed := make(chan gateEntry, 4)
	queue(t, ctx, gate, "job", WritePriorityBackground, passed)
	queue(t, ctx, gate, "maintenance", WritePriorityDefault, passed)
	queue(t, ctx, gate, "request", WritePriorityInteractive, passed)

	gate.release(holder)
	first := nextPass(t, passed)
	if first.name != "request" {
		t.Fatalf("first pass went to %s, want the request", first.name)
	}
	// A later request does not keep the job waiting past the aging bound.
	clock.Advance(writeGateAging)
	queue(t, ctx, gate, "later request", WritePriorityInteractive, passed)
	gate.release(first.pass)
	second := nextPass(t, passed)
	if second.name != "job" {
		t.Fatalf("second pass went to %s, want the job that waited %s", second.name, writeGateAging)
	}
	gate.release(second.pass)
	if third := nextPass(t, passed); third.name != "maintenance" {
		t.Fatalf("third pass went to %s, want the longest waiting aged write", third.name)
	}
}

func TestWriteGateSkipsCanceledWritesAndIgnoresEndedPasses(t *testing.T) {
	gate, _ := newTestGate()
	ctx := context.Background()
	holder, err := gate.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	passed := make(chan gateEntry, 2)
	canceledCtx, cancel := context.WithCancel(ctx)
	queue(t, canceledCtx, gate, "canceled request", WritePriorityInteractive, passed)
	queue(t, ctx, gate, "job", WritePriorityBackground, passed)
	cancel()
	if canceled := nextPass(t, passed); canceled.name != "canceled request" || !errors.Is(canceled.err, context.Canceled) {
		t.Fatalf("canceled write = %+v, want context.Canceled", canceled)
	}

	gate.release(holder)
	job := nextPass(t, passed)
	if job.name != "job" || job.err != nil {
		t.Fatalf("pass after the cancellation = %+v, want the job", job)
	}
	// The first holder's late release must not end the job's pass.
	gate.release(holder)
	if gate.current() != job.pass {
		t.Fatalf("an ended pass released the job's pass")
	}
	gate.release(job.pass)
	if gate.current() != 0 {
		t.Fatal("gate stayed held after the last pass ended")
	}
}
