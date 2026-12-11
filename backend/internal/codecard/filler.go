package codecard

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	// maxQueued bounds the codes waiting for a card. The newest page goes
	// first; codes past the bound wait for their page to be shown again.
	maxQueued = 200
	// retryAfter is how long a code whose fill failed waits before a page may
	// queue it again.
	retryAfter = 10 * time.Minute
)

// ErrProviderUnavailable is a fill failure that says the provider, not the
// code, is at fault, such as a rate limit. The queue is dropped and every code
// waits until the pause ends.
var ErrProviderUnavailable = errors.New("card provider unavailable")

// Filler fills cards one code at a time in the background. It holds only
// codes a viewer was shown, newest first, so its work is bounded by browsing
// rather than by the size of a source. Nothing is kept across restarts.
type Filler struct {
	// start runs the worker in the background; false means it could not
	// start, such as during shutdown.
	start func(func(context.Context)) bool
	// fill fetches and stores one code's card.
	fill func(context.Context, string) error
	// pause is how long every code waits after ErrProviderUnavailable.
	pause time.Duration
	now   func() time.Time

	mu          sync.Mutex
	queue       []string
	queued      map[string]bool
	active      string
	running     bool
	waitUntil   map[string]time.Time
	pausedUntil time.Time
}

// NewFiller returns a filler that runs its worker with start and fills a
// code with fill.
func NewFiller(start func(func(context.Context)) bool, fill func(context.Context, string) error, pause time.Duration) *Filler {
	return &Filler{start: start, fill: fill, pause: pause, now: time.Now, queued: map[string]bool{}, waitUntil: map[string]time.Time{}}
}

// Enqueue puts codes at the front of the queue, in order, ahead of codes an
// earlier page queued. A code being filled, or waiting after a failure, is
// not queued again.
func (f *Filler) Enqueue(codes []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	if now.Before(f.pausedUntil) {
		return
	}
	front := []string{}
	for _, code := range uniqueCodes(codes) {
		if code == f.active || now.Before(f.waitUntil[code]) {
			continue
		}
		delete(f.waitUntil, code)
		front = append(front, code)
	}
	if len(front) == 0 {
		return
	}
	isFront := map[string]bool{}
	for _, code := range front {
		isFront[code] = true
	}
	next := append([]string{}, front...)
	for _, code := range f.queue {
		if !isFront[code] {
			next = append(next, code)
		}
	}
	if len(next) > maxQueued {
		next = next[:maxQueued]
	}
	f.queue = next
	f.queued = make(map[string]bool, len(next))
	for _, code := range next {
		f.queued[code] = true
	}
	if f.running {
		return
	}
	if !f.start(f.run) {
		// Nothing will fill them, so they are not pending.
		f.queue = nil
		f.queued = map[string]bool{}
		return
	}
	f.running = true
}

// PageState is what the card fill says about the codes of a page that have
// no card.
type PageState struct {
	// Pending counts the codes queued or being filled.
	Pending int
	// Failed counts the other codes: their fill failed a short while ago, or
	// the provider pause holds them.
	Failed int
	// ResumeIn is how long the provider pause still holds, or zero while none
	// does. It is a duration, not a time, so a viewer whose clock differs
	// from the server's still waits the pause out.
	ResumeIn time.Duration
}

// Pending counts the codes that are queued or being filled.
func (f *Filler) Pending(codes []string) int {
	return f.State(codes).Pending
}

// State reports the card fill of codes that have no card.
func (f *Filler) State(codes []string) PageState {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	paused := now.Before(f.pausedUntil)
	state := PageState{}
	for _, code := range uniqueCodes(codes) {
		switch {
		case f.queued[code] || code == f.active:
			state.Pending++
		case paused || now.Before(f.waitUntil[code]):
			// A code neither pending nor held was just filled.
			state.Failed++
		}
	}
	if paused {
		state.ResumeIn = f.pausedUntil.Sub(now)
	}
	return state
}

// Retry forgets that the fill of codes failed, so Enqueue queues them again
// at once instead of after the wait. A provider pause still holds.
func (f *Filler) Retry(codes []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, code := range uniqueCodes(codes) {
		delete(f.waitUntil, code)
	}
}

func (f *Filler) run(ctx context.Context) {
	for {
		code, ok := f.next()
		if !ok {
			return
		}
		err := f.fill(ctx, code)
		f.done(code, err)
		if ctx.Err() != nil {
			f.stop()
			return
		}
	}
}

func (f *Filler) next() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.queue) == 0 {
		f.running = false
		return "", false
	}
	code := f.queue[0]
	f.queue = f.queue[1:]
	delete(f.queued, code)
	f.active = code
	return code, true
}

func (f *Filler) done(code string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = ""
	if err == nil {
		return
	}
	now := f.now()
	f.waitUntil[code] = now.Add(retryAfter)
	for waiting, until := range f.waitUntil {
		if !now.Before(until) {
			delete(f.waitUntil, waiting)
		}
	}
	if errors.Is(err, ErrProviderUnavailable) {
		f.pausedUntil = now.Add(f.pause)
		f.queue = nil
		f.queued = map[string]bool{}
	}
}

// stop drops the queue when the worker's context ends.
func (f *Filler) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = nil
	f.queued = map[string]bool{}
	f.active = ""
	f.running = false
}
