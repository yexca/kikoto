package codecard

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"
)

const (
	// maxQueued bounds the codes waiting for a card in the page lane. The
	// newest page goes first; codes past the bound wait for their page to be
	// shown again.
	maxQueued = 200
	// retryAfter is how long a code whose page fill failed waits before a
	// page may queue it again.
	retryAfter = 10 * time.Minute
	// jobBatch is how many codes a job reads from its source at a time.
	jobBatch = 100
	// recentFills is how many recent fills the average fill time covers.
	recentFills = 20
)

var (
	// ErrProviderUnavailable is a fill failure that says the provider, not
	// the code, is at fault, such as a rate limit. The page lane is dropped,
	// a job waits, and nothing is asked until the pause ends.
	ErrProviderUnavailable = errors.New("card provider unavailable")
	// ErrJobActive reports a job of the source that is already active.
	ErrJobActive = errors.New("a card fill of the source is already active")
	// errNotStarted reports a worker that could not start, such as during
	// shutdown.
	errNotStarted = errors.New("the card fill could not start")
)

// Filler fills cards one code at a time with one worker, so the provider
// sees one request at a time. It has two lanes. The page lane holds only codes
// a viewer was shown, newest first, so its work is bounded by browsing. The job
// lane holds the fills an administrator started for a source, which read the
// source's codes in batches as they go. Before each code the worker takes the
// page lane first. Nothing is kept across restarts: a job started again reads
// what is still left.
type Filler struct {
	// start runs the worker in the background; false means it could not
	// start, such as during shutdown.
	start func(func(context.Context)) bool
	// fill fetches and stores one code's card, saving its cover into the
	// cover cache when cacheCover is set.
	fill func(ctx context.Context, code string, cacheCover bool) error
	// pause is how long every code waits after ErrProviderUnavailable.
	pause time.Duration
	now   func() time.Time
	// wait sleeps for d, or until ctx ends or wake receives.
	wait func(ctx context.Context, d time.Duration, wake <-chan struct{})

	mu          sync.Mutex
	queue       []string
	queued      map[string]bool
	active      string
	running     bool
	waitUntil   map[string]time.Time
	pausedUntil time.Time
	// jobs are served one at a time, in the order they started.
	jobs []*job
	// failed holds, by source, the codes whose job fill failed, until a
	// retry, a later fill of the code, or a restart.
	failed map[int64]map[string]bool
	// durations are the most recent fill times, oldest first.
	durations []time.Duration
	wake      chan struct{}
}

// Job is a fill an administrator started for a source.
type Job struct {
	SourceID int64
	// Path is the folder the job covers, as the caller names it; it is only
	// reported back.
	Path string
	// CacheCovers saves each product cover into the cover cache.
	CacheCovers bool
	// Next reads, in order, up to limit codes that follow after and still
	// need a card. A job ends when it reads none.
	Next func(ctx context.Context, after string, limit int) ([]string, error)
	// codes, when set, is the whole job: a retry of the codes that failed.
	codes []string
}

type job struct {
	spec      Job
	buffer    []string
	cursor    string
	exhausted bool
	current   string
	failed    int
}

// JobState is a source's job, or what is left of the last one.
type JobState struct {
	Running bool
	// Waiting says another source's job holds the worker.
	Waiting     bool
	Path        string
	Retry       bool
	CacheCovers bool
	// Current is the code being filled, or "".
	Current string
	// Failed counts the source's codes whose job fill failed, until a
	// retry, a later fill of the code, or a restart.
	Failed int
	// JobFailed counts the failures of the running job.
	JobFailed int
	// Left counts what a retry job still has to fill; -1 for a job that
	// reads its codes as it goes.
	Left int
	// ResumeIn is how long the provider pause still holds, or zero.
	ResumeIn time.Duration
	// Average is the recent average time of one fill, or zero while unknown.
	Average time.Duration
}

// NewFiller returns a filler that runs its worker with start and fills a
// code with fill.
func NewFiller(start func(func(context.Context)) bool, fill func(context.Context, string, bool) error, pause time.Duration) *Filler {
	return &Filler{
		start: start, fill: fill, pause: pause, now: time.Now, wait: waitTimer,
		queued: map[string]bool{}, waitUntil: map[string]time.Time{}, failed: map[int64]map[string]bool{},
		wake: make(chan struct{}, 1),
	}
}

func waitTimer(ctx context.Context, d time.Duration, wake <-chan struct{}) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-wake:
	case <-timer.C:
	}
}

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

// ensureRunning starts the worker unless it runs. f.mu is held.
func (f *Filler) ensureRunning() bool {
	if f.running {
		return true
	}
	if !f.start(f.run) {
		return false
	}
	f.running = true
	return true
}

// Start starts a job for a source. A source has one job at a time.
func (f *Filler) Start(spec Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.startLocked(&job{spec: spec})
}

// RetryFailed starts a job over the source's codes whose job fill failed. It
// starts nothing when none did.
func (f *Filler) RetryFailed(sourceID int64, path string, cacheCovers bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	codes := make([]string, 0, len(f.failed[sourceID]))
	for code := range f.failed[sourceID] {
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return nil
	}
	slices.Sort(codes)
	next := &job{spec: Job{SourceID: sourceID, Path: path, CacheCovers: cacheCovers, codes: codes}, buffer: codes, exhausted: true}
	if err := f.startLocked(next); err != nil {
		return err
	}
	delete(f.failed, sourceID)
	return nil
}

func (f *Filler) startLocked(next *job) error {
	if f.jobOf(next.spec.SourceID) != nil {
		return ErrJobActive
	}
	f.jobs = append(f.jobs, next)
	if !f.ensureRunning() {
		f.jobs = f.jobs[:len(f.jobs)-1]
		return errNotStarted
	}
	return nil
}

// Stop ends a source's job. A code being filled finishes; what was filled
// stays.
func (f *Filler) Stop(sourceID int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeJob(f.jobOf(sourceID))
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (f *Filler) jobOf(sourceID int64) *job {
	for _, candidate := range f.jobs {
		if candidate.spec.SourceID == sourceID {
			return candidate
		}
	}
	return nil
}

func (f *Filler) removeJob(target *job) {
	for index, candidate := range f.jobs {
		if candidate == target {
			f.jobs = append(f.jobs[:index], f.jobs[index+1:]...)
			return
		}
	}
}

// JobState reports a source's job.
func (f *Filler) JobState(sourceID int64) JobState {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := JobState{Failed: len(f.failed[sourceID]), Left: -1}
	if now := f.now(); now.Before(f.pausedUntil) {
		state.ResumeIn = f.pausedUntil.Sub(now)
	}
	if len(f.durations) > 0 {
		var total time.Duration
		for _, duration := range f.durations {
			total += duration
		}
		state.Average = total / time.Duration(len(f.durations))
	}
	current := f.jobOf(sourceID)
	if current == nil {
		return state
	}
	state.Running, state.Waiting = true, f.jobs[0] != current
	state.Path, state.CacheCovers, state.Retry = current.spec.Path, current.spec.CacheCovers, current.spec.codes != nil
	state.Current, state.JobFailed = current.current, current.failed
	if current.spec.codes != nil {
		state.Left = len(current.buffer)
		if current.current != "" {
			state.Left++
		}
	}
	return state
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

// work is one code the worker fills, from the page lane or from a job.
type work struct {
	code string
	job  *job
}

func (f *Filler) run(ctx context.Context) {
	for {
		item, ok := f.next(ctx)
		if !ok {
			return
		}
		cacheCover := item.job == nil || item.job.spec.CacheCovers
		started := f.now()
		err := f.fill(ctx, item.code, cacheCover)
		f.done(item, err, f.now().Sub(started))
		if ctx.Err() != nil {
			f.stop()
			return
		}
	}
}

// next takes the page lane's first code, else the first job's next code,
// reading the job's next batch or waiting out a provider pause as needed.
// false ends the worker.
func (f *Filler) next(ctx context.Context) (work, bool) {
	for {
		if ctx.Err() != nil {
			f.stop()
			return work{}, false
		}
		f.mu.Lock()
		if len(f.queue) > 0 {
			code := f.queue[0]
			f.queue = f.queue[1:]
			delete(f.queued, code)
			f.active = code
			f.mu.Unlock()
			return work{code: code}, true
		}
		if len(f.jobs) == 0 {
			f.running = false
			f.mu.Unlock()
			return work{}, false
		}
		if now := f.now(); now.Before(f.pausedUntil) {
			wait := f.pausedUntil.Sub(now)
			f.mu.Unlock()
			f.wait(ctx, wait, f.wake)
			continue
		}
		current := f.jobs[0]
		if len(current.buffer) > 0 {
			code := current.buffer[0]
			current.buffer = current.buffer[1:]
			current.current, f.active = code, code
			f.mu.Unlock()
			return work{code: code, job: current}, true
		}
		if current.exhausted {
			f.removeJob(current)
			f.mu.Unlock()
			continue
		}
		spec, cursor := current.spec, current.cursor
		f.mu.Unlock()
		codes, err := spec.Next(ctx, cursor, jobBatch)
		f.mu.Lock()
		switch {
		case f.jobOf(spec.SourceID) != current:
			// Stopped while the batch was read.
		case err != nil:
			if ctx.Err() == nil {
				slog.Warn("card fill could not read its codes", "source_id", spec.SourceID, "error", err)
			}
			f.removeJob(current)
		case len(codes) == 0:
			f.removeJob(current)
		default:
			current.buffer = uniqueCodes(codes)
			current.cursor = codes[len(codes)-1]
		}
		f.mu.Unlock()
	}
}

func (f *Filler) done(item work, err error, took time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = ""
	if item.job != nil {
		item.job.current = ""
	}
	if err == nil {
		// A code that failed before and now has its card, from any lane or
		// source's fill, is no longer one to retry.
		for sourceID, codes := range f.failed {
			delete(codes, item.code)
			if len(codes) == 0 {
				delete(f.failed, sourceID)
			}
		}
		f.durations = append(f.durations, took)
		if len(f.durations) > recentFills {
			f.durations = f.durations[len(f.durations)-recentFills:]
		}
		return
	}
	now := f.now()
	if errors.Is(err, ErrProviderUnavailable) {
		f.pausedUntil = now.Add(f.pause)
		f.queue = nil
		f.queued = map[string]bool{}
		if item.job != nil {
			// The code is asked again once the pause ends.
			item.job.buffer = append([]string{item.code}, item.job.buffer...)
			return
		}
	}
	if item.job != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		item.job.failed++
		sourceID := item.job.spec.SourceID
		if f.failed[sourceID] == nil {
			f.failed[sourceID] = map[string]bool{}
		}
		f.failed[sourceID][item.code] = true
		return
	}
	f.waitUntil[item.code] = now.Add(retryAfter)
	for waiting, until := range f.waitUntil {
		if !now.Before(until) {
			delete(f.waitUntil, waiting)
		}
	}
}

// stop drops both lanes when the worker's context ends.
func (f *Filler) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = nil
	f.queued = map[string]bool{}
	f.jobs = nil
	f.active = ""
	f.running = false
}
