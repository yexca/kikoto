package sqlutil

import (
	"context"
	"sync"
	"time"
)

// WritePriority orders the writes that wait for the writer connection.
type WritePriority int

const (
	// WritePriorityBackground is work nobody waits on, such as a workflow job.
	WritePriorityBackground WritePriority = iota
	// WritePriorityDefault is any write whose context names no priority.
	WritePriorityDefault
	// WritePriorityInteractive is a write a person is waiting on, such as an
	// API request.
	WritePriorityInteractive
)

type writePriorityKey struct{}

// WithWritePriority returns ctx carrying the priority of its writes.
func WithWritePriority(ctx context.Context, priority WritePriority) context.Context {
	return context.WithValue(ctx, writePriorityKey{}, priority)
}

func writePriorityOf(ctx context.Context) WritePriority {
	if priority, ok := ctx.Value(writePriorityKey{}).(WritePriority); ok {
		return priority
	}
	return WritePriorityDefault
}

// writeGateAging is how long a write waits before it goes ahead of every
// higher priority, so a steady stream of requests never starves a job.
const writeGateAging = 2 * time.Second

// WriteGate decides which waiting write takes the writer connection next:
// the highest priority first, then the longest waiting, and any write that
// has waited writeGateAging before all others. One write passes at a time.
// The writer pool still enforces the single connection; the gate only orders
// who asks for it, so a release that arrives early or late changes the order
// and never lets two writes in at once.
type WriteGate struct {
	mu      sync.Mutex
	held    bool
	holder  uint64
	next    uint64
	waiters []*gateWaiter
	now     func() time.Time
	// waits counts the writes that had to wait, and waited the time those
	// waits took once they ended, like sql.DBStats.
	waits  int64
	waited time.Duration
}

type gateWaiter struct {
	id       uint64
	priority WritePriority
	since    time.Time
	ready    chan struct{}
}

// NewWriteGate returns an open gate.
func NewWriteGate() *WriteGate {
	return &WriteGate{now: time.Now}
}

// acquire waits until the caller may ask for the writer connection, or until
// ctx ends. It returns the pass the caller later gives to release.
func (g *WriteGate) acquire(ctx context.Context) (uint64, error) {
	if g == nil {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	g.mu.Lock()
	g.next++
	id := g.next
	if !g.held && len(g.waiters) == 0 {
		g.held, g.holder = true, id
		g.mu.Unlock()
		return id, nil
	}
	waiter := &gateWaiter{id: id, priority: writePriorityOf(ctx), since: g.now(), ready: make(chan struct{})}
	g.waiters = append(g.waiters, waiter)
	g.waits++
	g.mu.Unlock()
	select {
	case <-waiter.ready:
		g.mu.Lock()
		g.waited += g.now().Sub(waiter.since)
		g.mu.Unlock()
		return id, nil
	case <-ctx.Done():
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waited += g.now().Sub(waiter.since)
	select {
	case <-waiter.ready:
		// The pass arrived with the cancellation; hand it on.
		g.handOffLocked()
	default:
		g.removeLocked(id)
	}
	return 0, ctx.Err()
}

// tryAcquire takes a pass only when no write holds or waits for one, so it
// never goes ahead of a waiting write. A nil gate always admits.
func (g *WriteGate) tryAcquire() (uint64, bool) {
	if g == nil {
		return 0, true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held || len(g.waiters) != 0 {
		return 0, false
	}
	g.next++
	g.held, g.holder = true, g.next
	return g.holder, true
}

// release ends the pass id. A pass that already ended is ignored.
func (g *WriteGate) release(id uint64) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held && g.holder == id {
		g.handOffLocked()
	}
}

// stats returns how many writes have waited and how long the ended waits took.
func (g *WriteGate) stats() (int64, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.waits, g.waited
}

// current returns the pass in use, or zero.
func (g *WriteGate) current() uint64 {
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.held {
		return 0
	}
	return g.holder
}

func (g *WriteGate) handOffLocked() {
	if len(g.waiters) == 0 {
		g.held, g.holder = false, 0
		return
	}
	now := g.now()
	best := 0
	for index, waiter := range g.waiters[1:] {
		if g.before(waiter, g.waiters[best], now) {
			best = index + 1
		}
	}
	waiter := g.waiters[best]
	g.waiters = append(g.waiters[:best], g.waiters[best+1:]...)
	g.held, g.holder = true, waiter.id
	close(waiter.ready)
}

func (g *WriteGate) before(a, b *gateWaiter, now time.Time) bool {
	aAged, bAged := now.Sub(a.since) >= writeGateAging, now.Sub(b.since) >= writeGateAging
	if aAged != bAged {
		return aAged
	}
	if !aAged && a.priority != b.priority {
		return a.priority > b.priority
	}
	return a.since.Before(b.since) || a.since.Equal(b.since) && a.id < b.id
}

func (g *WriteGate) removeLocked(id uint64) {
	for index, waiter := range g.waiters {
		if waiter.id == id {
			g.waiters = append(g.waiters[:index], g.waiters[index+1:]...)
			return
		}
	}
}
