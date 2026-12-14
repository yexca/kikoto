package codecard

import (
	"context"
	"errors"
	"fmt"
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
	// maxPauseSteps bounds how often a provider pause doubles: each refusal
	// in a row waits twice as long as the one before, up to the first pause
	// times 2^maxPauseSteps.
	maxPauseSteps = 3
	// giveUpAfter is how long the provider may refuse in a row before every
	// job stops with StopProviderUnavailable, so a fill does not keep asking
	// for hours a provider that is limiting or refusing Kikoto, or that it
	// cannot reach. A fill the provider answers ends the streak.
	giveUpAfter = time.Hour
)

var (
	// ErrProviderUnavailable is a fill failure that says the provider, not
	// the code, is at fault, such as a rate limit, a refusal of this server's
	// network, or a provider that cannot be reached. The page lane is
	// dropped, a job waits, and nothing is asked until the pause ends.
	ErrProviderUnavailable = errors.New("card provider unavailable")
	// ErrProviderRefused is an ErrProviderUnavailable that refuses the
	// request outright, such as 403. It pauses every lane like any other,
	// but it may be the code's own: a job asks a different code after the
	// pause, and once the provider has answered another request since, a
	// code refused again fails alone, without a pause (see Filler.done).
	ErrProviderRefused = fmt.Errorf("%w: request refused", ErrProviderUnavailable)
	// ErrJobActive reports a job of the source that is already active.
	ErrJobActive = errors.New("a card fill of the source is already active")
	// ErrSetChanged is what a job's Next returns once the codes it reads are
	// gone, such as an index whose settings changed. The job stops with
	// StopSetChanged.
	ErrSetChanged = errors.New("the codes the card fill reads changed")
	// errNotStarted reports a worker that could not start, such as during
	// shutdown.
	errNotStarted = errors.New("the card fill could not start")
	// errOwnRefusal marks an ErrProviderRefused that is the code's own: the
	// provider answered another request since it first refused the code.
	errOwnRefusal = errors.New("the provider refused only this code")
)

// Reasons a job stopped before it read all its codes. Only the reason is
// kept; a failure's own message stays in the log.
const (
	// StopCanceled is a job an administrator stopped.
	StopCanceled = "canceled"
	// StopSetChanged is a job whose codes are gone (see ErrSetChanged).
	StopSetChanged = "set_changed"
	// StopReadFailed is a job that could not read its next codes.
	StopReadFailed = "read_failed"
	// StopAutoOff is an automatic job whose source turned its automatic
	// fill off.
	StopAutoOff = "auto_off"
	// StopProviderUnavailable is a job the provider kept refusing for
	// giveUpAfter; every job stops with it.
	StopProviderUnavailable = "provider_unavailable"
)

// Job kinds, only reported back.
const (
	// KindFill asks for the codes that have no card.
	KindFill = "fill"
	// KindRefresh asks again for found cards fetched before a time.
	KindRefresh = "refresh"
	// KindRecheck asks again for the codes DLsite did not list.
	KindRecheck = "recheck"
	// KindRetry asks again for the codes whose job fill failed.
	KindRetry = "retry"
)

// FillOptions say how the worker fills one code.
type FillOptions struct {
	// CacheCover saves the product cover into the cover cache.
	CacheCover bool
	// Refresh asks the provider even when the code has a card, which stays
	// until the answer replaces it.
	Refresh bool
}

// Filler fills cards one code at a time with one worker, so the provider
// sees one request at a time. It has two lanes. The page lane holds only codes
// a viewer was shown, newest first, so its work is bounded by browsing. The job
// lane holds the fills an administrator started for a source, which read the
// source's codes in batches as they go, and the automatic fills of the codes a
// source found new (see Add). Before each code the worker takes the page lane
// first. Nothing is kept across restarts: a job started again reads what is
// still left.
type Filler struct {
	// start runs the worker in the background; false means it could not
	// start, such as during shutdown.
	start func(func(context.Context)) bool
	// fill fetches and stores one code's card as options say.
	fill func(ctx context.Context, code string, options FillOptions) error
	// pause is how long every code waits after the first
	// ErrProviderUnavailable of a streak; each one after it doubles the wait
	// (see maxPauseSteps).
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
	// refusals counts the provider refusals in a row, and refusedSince is
	// when the first of them came; a fill that succeeds resets both.
	refusals     int
	refusedSince time.Time
	// answers counts the requests the provider answered, so a job can tell
	// whether it answered any since it refused a code (see job.refused).
	answers int
	// jobs are served one at a time, in the order they started.
	jobs []*job
	// followUps holds, by source, the automatic job that starts once the
	// source's running job ends.
	followUps map[int64]*job
	// failed holds, by source, the codes whose job fill failed, each with
	// whether it was a refresh, until a retry, a later fill of the code, or a
	// restart.
	failed map[int64]map[string]bool
	// stopped holds, by source, why its last job stopped early, until the
	// source's next job starts.
	stopped map[int64]string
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
	// Kind names what the job asks for; it is only reported back.
	Kind string
	// CacheCovers saves each product cover into the cover cache.
	CacheCovers bool
	// Refresh asks again for codes that have a card (see FillOptions).
	Refresh bool
	// Selection is what Next picks; it is only reported back.
	Selection Selection
	// Next reads, in order, up to limit codes that follow after and still
	// need a card. A job ends when it reads none.
	Next func(ctx context.Context, after string, limit int) ([]string, error)
	// Auto marks an automatic job (see Add), which reads the codes handed to
	// it through Keep instead of Next.
	Auto bool
	// Keep returns, of the codes handed to an automatic job, those that still
	// need a card, or ErrSetChanged once they are gone.
	Keep func(ctx context.Context, codes []string) ([]string, error)
	// codes, when set, is the whole job: a retry of the codes that failed,
	// each with whether its failed fill was a refresh.
	codes map[string]bool
}

type job struct {
	spec      Job
	buffer    []string
	cursor    string
	exhausted bool
	current   string
	failed    int
	// done counts the codes the job filled or failed.
	done int
	// added holds, in order, the codes handed to an automatic job that it has
	// not read yet.
	added []string
	// refused is a code the provider refused (see ErrProviderRefused),
	// held aside so the job asks a different code after the pause. It is
	// asked again once the provider has answered since refusedAt, a count
	// of its answers, or when the job has nothing else left.
	refused   string
	refusedAt int
}

// add hands codes to an automatic job, after those it holds; a code it holds
// already is not added again.
func (j *job) add(codes []string) {
	held := make(map[string]bool, len(j.buffer)+len(j.added)+1)
	held[j.current] = true
	held[j.refused] = true
	for _, code := range j.buffer {
		held[code] = true
	}
	for _, code := range j.added {
		held[code] = true
	}
	for _, code := range codes {
		if !held[code] {
			held[code] = true
			j.added = append(j.added, code)
		}
	}
}

// JobState is a source's job, or what is left of the last one.
type JobState struct {
	Running bool
	// Waiting says another source's job holds the worker.
	Waiting bool
	Path    string
	Kind    string
	Retry   bool
	// Auto says the running job is the source's automatic fill.
	Auto        bool
	CacheCovers bool
	// Current is the code being filled, or "".
	Current string
	// Failed counts the source's codes whose job fill failed, until a
	// retry, a later fill of the code, or a restart.
	Failed int
	// JobFailed counts the failures of the running job.
	JobFailed int
	// Done counts the codes the running job filled or failed.
	Done int
	// Left counts what a retry or automatic job still has to fill, at most;
	// -1 for a job that reads its codes as it goes, which still holds Held
	// codes and reads on after Cursor.
	Left   int
	Held   int
	Cursor string
	// Selection is what the running job's Next picks.
	Selection Selection
	// StopReason says why the source's last job stopped early, or "" when it
	// read all its codes or none ran since the server started.
	StopReason string
	// ResumeIn is how long the provider pause still holds, or zero.
	ResumeIn time.Duration
	// Average is the recent average time of one fill, or zero while unknown.
	Average time.Duration
}

// NewFiller returns a filler that runs its worker with start and fills a
// code with fill.
func NewFiller(start func(func(context.Context)) bool, fill func(context.Context, string, FillOptions) error, pause time.Duration) *Filler {
	return &Filler{
		start: start, fill: fill, pause: pause, now: time.Now, wait: waitTimer,
		queued: map[string]bool{}, waitUntil: map[string]time.Time{}, failed: map[int64]map[string]bool{}, stopped: map[int64]string{},
		followUps: map[int64]*job{}, wake: make(chan struct{}, 1),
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
	if spec.Kind == "" {
		spec.Kind = KindFill
	}
	return f.startLocked(&job{spec: spec})
}

// RetryFailed starts a job over the source's codes whose job fill failed. It
// starts nothing when none did.
func (f *Filler) RetryFailed(sourceID int64, path string, cacheCovers bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	codes := make([]string, 0, len(f.failed[sourceID]))
	refresh := map[string]bool{}
	for code, refreshed := range f.failed[sourceID] {
		codes = append(codes, code)
		refresh[code] = refreshed
	}
	if len(codes) == 0 {
		return nil
	}
	slices.Sort(codes)
	next := &job{spec: Job{SourceID: sourceID, Path: path, Kind: KindRetry, CacheCovers: cacheCovers, codes: refresh}, buffer: codes, exhausted: true}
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
	delete(f.stopped, next.spec.SourceID)
	return nil
}

// Add hands codes to a source's automatic job, spec, which has Auto and
// Keep set. A running automatic job of the source takes them after the codes
// it holds, and so does one waiting for the source's other job to end;
// otherwise an automatic job starts with them behind the jobs already
// running. CacheCovers follows the latest spec. Codes are never refused while
// another job of the source runs, only dropped when the worker cannot start.
func (f *Filler) Add(spec Job, codes []string) error {
	codes = uniqueCodes(codes)
	if len(codes) == 0 {
		return nil
	}
	spec.Kind, spec.Auto = KindFill, true
	f.mu.Lock()
	defer f.mu.Unlock()
	current := f.jobOf(spec.SourceID)
	if current != nil && current.spec.Auto {
		current.spec.CacheCovers, current.spec.Keep = spec.CacheCovers, spec.Keep
		current.add(codes)
		return nil
	}
	if current != nil {
		followUp := f.followUps[spec.SourceID]
		if followUp == nil {
			followUp = &job{spec: spec}
			f.followUps[spec.SourceID] = followUp
		}
		followUp.spec.CacheCovers, followUp.spec.Keep = spec.CacheCovers, spec.Keep
		followUp.add(codes)
		return nil
	}
	next := &job{spec: spec}
	next.add(codes)
	return f.startLocked(next)
}

// Stop ends a source's job, and the automatic job waiting for it. A code
// being filled finishes; what was filled stays.
func (f *Filler) Stop(sourceID int64) {
	f.StopFor(sourceID, StopCanceled)
}

// StopFor is Stop that records reason as why the job stopped, such as
// StopSetChanged for a source whose codes are gone.
func (f *Filler) StopFor(sourceID int64, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopLocked(sourceID, reason, false)
}

// StopAuto ends a source's automatic job, with reason, and drops the one
// waiting for the source's other job, which goes on.
func (f *Filler) StopAuto(sourceID int64, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopLocked(sourceID, reason, true)
}

// Forget ends a source's jobs and forgets its failures and stop reason, for a
// source that is gone.
func (f *Filler) Forget(sourceID int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopLocked(sourceID, "", false)
	delete(f.failed, sourceID)
	delete(f.stopped, sourceID)
}

func (f *Filler) stopLocked(sourceID int64, reason string, autoOnly bool) {
	delete(f.followUps, sourceID)
	if current := f.jobOf(sourceID); current != nil && (!autoOnly || current.spec.Auto) {
		f.removeJob(current)
		if reason != "" {
			f.stopped[sourceID] = reason
		}
	}
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// endJob removes a job that ended on its own, and starts the automatic job
// waiting for it, if any, behind the jobs already running. f.mu is held.
func (f *Filler) endJob(target *job) {
	f.removeJob(target)
	sourceID := target.spec.SourceID
	if followUp := f.followUps[sourceID]; followUp != nil {
		delete(f.followUps, sourceID)
		f.jobs = append(f.jobs, followUp)
		delete(f.stopped, sourceID)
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
	state := JobState{Failed: len(f.failed[sourceID]), Left: -1, StopReason: f.stopped[sourceID]}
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
	state.Path, state.Kind, state.CacheCovers, state.Retry = current.spec.Path, current.spec.Kind, current.spec.CacheCovers, current.spec.codes != nil
	state.Auto = current.spec.Auto
	state.Current, state.JobFailed, state.Done = current.current, current.failed, current.done
	state.Held, state.Cursor, state.Selection = len(current.buffer), current.cursor, current.spec.Selection
	if current.current != "" {
		state.Held++
	}
	if current.refused != "" && current.refused != current.current {
		state.Held++
	}
	switch {
	case current.spec.codes != nil:
		state.Left = state.Held
	case current.spec.Auto:
		state.Left = state.Held + len(current.added)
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
		options := FillOptions{CacheCover: true}
		if item.job != nil {
			options = FillOptions{CacheCover: item.job.spec.CacheCovers, Refresh: item.job.spec.Refresh || item.job.spec.codes[item.code]}
		}
		started := f.now()
		err := f.fill(ctx, item.code, options)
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
		nothingElse := len(current.buffer) == 0 && (current.exhausted || (current.spec.Auto && len(current.added) == 0))
		if current.refused != "" && current.refused != current.current && (f.answers > current.refusedAt || nothingElse) {
			code := current.refused
			current.current, f.active = code, code
			f.mu.Unlock()
			return work{code: code, job: current}, true
		}
		if len(current.buffer) > 0 {
			code := current.buffer[0]
			current.buffer = current.buffer[1:]
			current.current, f.active = code, code
			f.mu.Unlock()
			return work{code: code, job: current}, true
		}
		if current.exhausted || (current.spec.Auto && len(current.added) == 0) {
			f.endJob(current)
			f.mu.Unlock()
			continue
		}
		f.read(ctx, current)
		f.mu.Unlock()
	}
}

// read fills a job's empty buffer with its next batch: the codes Next reads
// after its cursor, or for an automatic job the codes Keep keeps of the next
// ones handed to it. A job whose batch cannot be read stops; one that reads
// nothing ends, except an automatic job, which goes on to its next batch.
// f.mu is held on entry and on return, and released while the batch is read.
func (f *Filler) read(ctx context.Context, current *job) {
	spec, cursor := current.spec, current.cursor
	var batch []string
	if spec.Auto {
		size := min(jobBatch, len(current.added))
		batch = current.added[:size:size]
		current.added = current.added[size:]
	}
	f.mu.Unlock()
	var codes []string
	var err error
	if spec.Auto {
		codes, err = spec.Keep(ctx, batch)
	} else {
		codes, err = spec.Next(ctx, cursor, jobBatch)
	}
	f.mu.Lock()
	switch {
	case f.jobOf(spec.SourceID) != current:
		// Stopped while the batch was read.
	case err != nil:
		if ctx.Err() != nil {
			f.removeJob(current)
			return
		}
		reason := StopReadFailed
		if errors.Is(err, ErrSetChanged) {
			reason = StopSetChanged
		} else {
			slog.Warn("card fill could not read its codes", "source_id", spec.SourceID, "error", err)
		}
		// An automatic job waiting for this one reads the same codes, so it
		// stops too.
		f.removeJob(current)
		delete(f.followUps, spec.SourceID)
		f.stopped[spec.SourceID] = reason
	case len(codes) == 0:
		if !spec.Auto {
			f.endJob(current)
		}
	default:
		current.buffer = uniqueCodes(codes)
		if !spec.Auto {
			current.cursor = codes[len(codes)-1]
		}
	}
}

func (f *Filler) done(item work, err error, took time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = ""
	if item.job != nil {
		item.job.current = ""
	}
	if !errors.Is(err, ErrProviderUnavailable) && !errors.Is(err, context.Canceled) {
		// The provider answered, so its refusals in a row end.
		f.refusals = 0
		f.answers++
	}
	heldAside := item.job != nil && item.code == item.job.refused
	// A refusal with no answer since the code was held aside proves nothing
	// about the code.
	unproven := errors.Is(err, ErrProviderRefused) && f.answers <= item.job.refusedAt
	if heldAside && !errors.Is(err, context.Canceled) && !unproven {
		// The code held aside is settled by this answer; refused again after
		// the provider answered another request, it fails below on its own.
		item.job.refused = ""
		if errors.Is(err, ErrProviderRefused) {
			err = errors.Join(errOwnRefusal, err)
		}
	}
	if err == nil {
		if item.job != nil {
			item.job.done++
		}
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
	if errors.Is(err, ErrProviderUnavailable) && !errors.Is(err, errOwnRefusal) {
		f.refused(now)
		f.queue = nil
		f.queued = map[string]bool{}
		if item.job != nil {
			// The code is asked again once the pause ends, unless the job
			// stopped because the provider kept refusing. A refused code is
			// held aside instead, so a different code proves whether the
			// provider refuses everything or only this one.
			switch {
			case heldAside:
			case errors.Is(err, ErrProviderRefused) && item.job.refused == "":
				item.job.refused, item.job.refusedAt = item.code, f.answers
			default:
				item.job.buffer = append([]string{item.code}, item.job.buffer...)
			}
			return
		}
	}
	if item.job != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		item.job.failed++
		item.job.done++
		sourceID := item.job.spec.SourceID
		if f.failed[sourceID] == nil {
			f.failed[sourceID] = map[string]bool{}
		}
		f.failed[sourceID][item.code] = item.job.spec.Refresh || item.job.spec.codes[item.code]
		return
	}
	f.waitUntil[item.code] = now.Add(retryAfter)
	for waiting, until := range f.waitUntil {
		if !now.Before(until) {
			delete(f.waitUntil, waiting)
		}
	}
}

// refused pauses every lane after a provider refusal at now: the first of a
// streak for pause, each later one twice as long as the one before, up to
// maxPauseSteps doublings. Once the provider has refused for giveUpAfter,
// every job and every automatic job waiting stops with
// StopProviderUnavailable, and the next refusal starts a new streak; the
// pause still holds, so a job started again waits it out first. f.mu is held.
func (f *Filler) refused(now time.Time) {
	if f.refusals == 0 {
		f.refusedSince = now
	}
	f.refusals++
	f.pausedUntil = now.Add(f.pause << min(f.refusals-1, maxPauseSteps))
	if now.Sub(f.refusedSince) < giveUpAfter {
		return
	}
	f.refusals = 0
	for _, stopped := range f.jobs {
		f.stopped[stopped.spec.SourceID] = StopProviderUnavailable
	}
	f.jobs = nil
	f.followUps = map[int64]*job{}
}

// stop drops both lanes when the worker's context ends.
func (f *Filler) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = nil
	f.queued = map[string]bool{}
	f.jobs = nil
	f.followUps = map[int64]*job{}
	f.active = ""
	f.running = false
}
