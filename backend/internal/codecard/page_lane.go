package codecard

import "time"

// The page lane: the codes of pages someone browses, filled ahead of every job.

// Enqueue puts codes at the front of the page lane, in order, ahead of codes
// an earlier page queued. A code being filled, or waiting after a failure, is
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
	if !f.ensureRunning() {
		// Nothing will fill them, so they are not pending.
		f.queue = nil
		f.queued = map[string]bool{}
	}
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

// State reports the page fill of codes that have no card.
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

// Retry forgets that the page fill of codes failed, so Enqueue queues them
// again at once instead of after the wait. A provider pause still holds.
func (f *Filler) Retry(codes []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, code := range uniqueCodes(codes) {
		delete(f.waitUntil, code)
	}
}
