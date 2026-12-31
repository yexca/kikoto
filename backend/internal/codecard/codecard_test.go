package codecard

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
)

// manualFiller is a filler whose worker runs only when the test runs it.
type manualFiller struct {
	*Filler
	worker func(context.Context)
	filled []string
	// covers holds the codes filled with their cover cached, and refreshed
	// those filled as a refresh.
	covers    []string
	refreshed []string
	fail      map[string]error
	now       time.Time
	// beforeFill runs before each fill, as a viewer acting meanwhile.
	beforeFill func(code string)
}

func newManualFiller() *manualFiller {
	manual := &manualFiller{fail: map[string]error{}, now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	manual.Filler = NewFiller(func(worker func(context.Context)) bool {
		manual.worker = worker
		return true
	}, func(_ context.Context, code string, options FillOptions) error {
		if manual.beforeFill != nil {
			manual.beforeFill(code)
		}
		manual.filled = append(manual.filled, code)
		if options.CacheCover {
			manual.covers = append(manual.covers, code)
		}
		if options.Refresh {
			manual.refreshed = append(manual.refreshed, code)
		}
		manual.now = manual.now.Add(2 * time.Second)
		return manual.fail[code]
	}, 5*time.Minute)
	manual.Filler.now = func() time.Time { return manual.now }
	// A pause is waited out at once by moving the clock past it.
	manual.wait = func(_ context.Context, d time.Duration, _ <-chan struct{}) { manual.now = manual.now.Add(d) }
	return manual
}

func (manual *manualFiller) runWorker() {
	worker := manual.worker
	manual.worker = nil
	if worker != nil {
		worker(context.Background())
	}
}

func TestFillerFillsTheNewestPageFirstAndOnlyCountsWhatItHolds(t *testing.T) {
	filler := newManualFiller()
	filler.Enqueue([]string{"rj00000001", "RJ00000002"})
	filler.Enqueue([]string{"RJ00000003", "RJ00000001"})
	if got := filler.Pending([]string{"RJ00000001", "RJ00000002", "RJ00000003", "RJ00000004"}); got != 3 {
		t.Fatalf("pending = %d, want 3", got)
	}
	filler.runWorker()
	if got := strings.Join(filler.filled, ","); got != "RJ00000003,RJ00000001,RJ00000002" {
		t.Fatalf("filled = %s, want the newest page first", got)
	}
	if got := filler.Pending([]string{"RJ00000001", "RJ00000002", "RJ00000003"}); got != 0 {
		t.Fatalf("pending after the run = %d, want 0", got)
	}
}

func TestFillerWaitsBeforeAskingAgainAfterAFailure(t *testing.T) {
	filler := newManualFiller()
	filler.fail["RJ00000001"] = errors.New("synthetic failure")
	filler.Enqueue([]string{"RJ00000001", "RJ00000002"})
	filler.runWorker()

	// A failed code is not pending but failed, so a page showing it stops
	// waiting for it and can offer a retry.
	filler.Enqueue([]string{"RJ00000001"})
	if got := filler.State([]string{"RJ00000001"}); got != (PageState{Failed: 1}) {
		t.Fatalf("state right after a failure = %+v", got)
	}
	filler.now = filler.now.Add(retryAfter)
	filler.Enqueue([]string{"RJ00000001"})
	filler.runWorker()
	if got := strings.Join(filler.filled, ","); got != "RJ00000001,RJ00000002,RJ00000001" {
		t.Fatalf("filled = %s", got)
	}

	// A retry asks again at once.
	filler.Enqueue([]string{"RJ00000001"})
	filler.Retry([]string{"RJ00000001"})
	filler.Enqueue([]string{"RJ00000001"})
	if got := filler.State([]string{"RJ00000001"}); got != (PageState{Pending: 1}) {
		t.Fatalf("state after a retry = %+v", got)
	}
}

func TestFillerStopsAskingWhileTheProviderIsUnavailable(t *testing.T) {
	filler := newManualFiller()
	filler.fail["RJ00000001"] = errors.Join(ErrProviderUnavailable, errors.New("synthetic rate limit"))
	filler.Enqueue([]string{"RJ00000001", "RJ00000002"})
	filler.runWorker()
	if got := strings.Join(filler.filled, ","); got != "RJ00000001" {
		t.Fatalf("filled = %s, want the queue dropped after the provider failed", got)
	}
	// A retry does not lift the pause; the page says when it ends.
	filler.Retry([]string{"RJ00000003"})
	filler.Enqueue([]string{"RJ00000003"})
	if got := filler.State([]string{"RJ00000003"}); got != (PageState{Failed: 1, ResumeIn: 5 * time.Minute}) || filler.worker != nil {
		t.Fatalf("state during the pause = %+v, worker started %v", got, filler.worker != nil)
	}
	filler.now = filler.now.Add(5 * time.Minute)
	filler.Enqueue([]string{"RJ00000003"})
	filler.runWorker()
	if got := strings.Join(filler.filled, ","); got != "RJ00000001,RJ00000003" {
		t.Fatalf("filled after the pause = %s", got)
	}
}

// A page's code belongs to no job, so a refusal has no job to hold it aside in.
func TestFillerPausesWhenTheProviderRefusesAPagesCode(t *testing.T) {
	filler := newManualFiller()
	filler.fail["RJ00000001"] = errors.Join(ErrProviderRefused, errors.New("synthetic refusal"))
	filler.Enqueue([]string{"RJ00000001", "RJ00000002"})
	filler.runWorker()
	if got := strings.Join(filler.filled, ","); got != "RJ00000001" {
		t.Fatalf("filled = %s, want the queue dropped after the refusal", got)
	}
	if got := filler.State([]string{"RJ00000001"}); got != (PageState{Failed: 1, ResumeIn: 5 * time.Minute}) {
		t.Fatalf("state after the refusal = %+v", got)
	}
}

func TestFillerKeepsOnlyTheNewestCodesItsBoundAllows(t *testing.T) {
	filler := newManualFiller()
	codes := make([]string, 0, maxQueued+5)
	for index := range maxQueued + 5 {
		codes = append(codes, "RJ"+strings.Repeat("0", 6)+string(rune('A'+index%26))+string(rune('A'+index/26)))
	}
	filler.Enqueue(codes)
	if got := filler.Pending(codes); got != maxQueued {
		t.Fatalf("pending = %d, want %d", got, maxQueued)
	}
}

func TestClearDeletesEveryCardAndNamesTheCoversNoWorkShows(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rating := 4.5
	for _, card := range []Card{
		{Code: "rj00000001", Status: StatusFound, Title: "Synthetic Work", Tags: namedTags("Tag", "Tag", " "), Rating: &rating, CoverCached: true},
		{Code: "RJ00000002", Status: StatusFound, CoverCached: true},
		{Code: "RJ00000003", Status: StatusNotFound},
	} {
		if err := Save(ctx, db, card, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO work (primary_code, title) VALUES ('RJ00000002', 'Library Work')`); err != nil {
		t.Fatal(err)
	}
	cards, err := Lookup(ctx, db, []string{"RJ00000001", "rj00000003", "RJ00000004"})
	if err != nil {
		t.Fatal(err)
	}
	if first := cards["RJ00000001"]; len(cards) != 2 || first.Title != "Synthetic Work" || storedTagNames(t, db, "RJ00000001", "origin") != "Tag" ||
		first.Rating == nil || *first.Rating != rating || cards["RJ00000003"].Status != StatusNotFound {
		t.Fatalf("cards = %+v", cards)
	}

	removed, covers, err := Clear(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// RJ00000002's cover is its work's cover now, so it stays.
	if removed != 3 || !slices.Equal(covers, []string{"RJ00000001"}) {
		t.Fatalf("removed %d, covers %v", removed, covers)
	}
	if count, err := Count(ctx, db); err != nil || count != 0 {
		t.Fatalf("count after clear = %d, %v", count, err)
	}
}

func TestCatalogCardsPreferAVoiceCatalogOverACircleCatalog(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t)
	for _, statement := range []string{
		`INSERT INTO party (id, display_name) VALUES (1, 'Example Circle')`,
		`INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) VALUES
			(1, 2, 'RJ00000001', 'Circle Title One', '2026-01-02'),
			(1, 2, 'RJ00000002', 'Circle Title Two', '2026-02-03')`,
		`INSERT INTO person (id, display_name) VALUES (1, 'Example Voice')`,
		`INSERT INTO voice_catalog_item (person_id, primary_code, title, circle, tags_json, voice_actors_json) VALUES
			(1, 'rj00000002', 'Voice Title Two', 'Voice Circle', '["Tag"]', '["Example Voice"]')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	cards, err := CatalogCards(ctx, db, []string{"RJ00000001", "RJ00000002", "RJ00000003"})
	if err != nil {
		t.Fatal(err)
	}
	one, two := cards["RJ00000001"], cards["RJ00000002"]
	if len(cards) != 2 || one.Title != "Circle Title One" || one.Circle != "Example Circle" || one.ReleaseDate != "2026-01-02" ||
		two.Title != "Voice Title Two" || two.Circle != "Voice Circle" || !slices.Equal(two.VoiceActors, []string{"Example Voice"}) {
		t.Fatalf("cards = %+v", cards)
	}
}

// syntheticCodes returns count codes in order, starting at RJ01000000.
func syntheticCodes(count int) []string {
	codes := make([]string, 0, count)
	for index := range count {
		codes = append(codes, fmt.Sprintf("RJ%08d", 1000000+index))
	}
	return codes
}

// listJob is a job over a fixed list of codes, read in batches after a cursor
// as the index is.
func listJob(sourceID int64, codes []string, cacheCovers bool) Job {
	return Job{SourceID: sourceID, CacheCovers: cacheCovers, Next: func(_ context.Context, after string, limit int) ([]string, error) {
		batch := []string{}
		for _, code := range codes {
			if code > after && len(batch) < limit {
				batch = append(batch, code)
			}
		}
		return batch, nil
	}}
}

func TestFillerJobFillsPastThePageBoundAndLetsAPageGoFirst(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(maxQueued + 50)
	filler.beforeFill = func(code string) {
		if code == codes[1] {
			// A viewer opens a page while the job runs.
			filler.Enqueue([]string{"RJ00000001"})
		}
	}
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	if err := filler.Start(listJob(7, codes, false)); !errors.Is(err, ErrJobActive) {
		t.Fatalf("second start = %v, want ErrJobActive", err)
	}
	filler.runWorker()
	if len(filler.filled) != len(codes)+1 || filler.filled[2] != "RJ00000001" || filler.filled[3] != codes[2] {
		t.Fatalf("filled %d codes, first %v; want every job code with the page code right after the one in progress", len(filler.filled), filler.filled[:4])
	}
	// The job did not ask for covers; the page's card always does.
	if !slices.Equal(filler.covers, []string{"RJ00000001"}) {
		t.Fatalf("covers = %v", filler.covers)
	}
	if state := filler.JobState(7); state.Running || state.Failed != 0 || state.Average != 2*time.Second {
		t.Fatalf("state after the job = %+v", state)
	}
}

func TestFillerJobWaitsOutAProviderPauseAndKeepsItsPlace(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	filler.fail[codes[1]] = errors.Join(ErrProviderUnavailable, errors.New("synthetic rate limit"))
	var during JobState
	filler.beforeFill = func(code string) {
		if code == codes[1] && len(filler.filled) == 2 {
			// The second attempt: the pause is over and the provider answers.
			delete(filler.fail, code)
			during = filler.JobState(7)
		}
	}
	if err := filler.Start(listJob(7, codes, true)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	want := []string{codes[0], codes[1], codes[1], codes[2]}
	if !slices.Equal(filler.filled, want) {
		t.Fatalf("filled = %v, want %v", filler.filled, want)
	}
	if !during.Running || during.Current != codes[1] || during.Failed != 0 {
		t.Fatalf("state when the job resumed = %+v", during)
	}
}

func TestFillerJobWaitsLongerEachRefusalAndStopsOnceTheProviderKeepsRefusing(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	filler.fail[codes[0]] = errors.Join(ErrProviderUnavailable, errors.New("synthetic rate limit"))
	var asked []time.Time
	filler.beforeFill = func(string) { asked = append(asked, filler.now) }
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	// Each refusal doubles the pause, up to the bound, until the provider
	// has refused for an hour.
	wantPauses := []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute}
	if len(asked) != len(wantPauses)+1 {
		t.Fatalf("asked %d times, want %d", len(asked), len(wantPauses)+1)
	}
	for index, pause := range wantPauses {
		if got := asked[index+1].Sub(asked[index]); got != pause+2*time.Second {
			t.Fatalf("wait before ask %d = %v, want the %v pause after a 2s fill", index+2, got, pause)
		}
	}
	state := filler.JobState(7)
	if state.Running || state.StopReason != StopProviderUnavailable || state.Failed != 0 || state.ResumeIn != 40*time.Minute {
		t.Fatalf("state after the provider kept refusing = %+v", state)
	}

	// Started again once the provider answers, the job waits out the pause
	// and fills everything.
	delete(filler.fail, codes[0])
	filler.filled = nil
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if !slices.Equal(filler.filled, codes) || filler.JobState(7).StopReason != "" {
		t.Fatalf("filled = %v, state %+v", filler.filled, filler.JobState(7))
	}
}

// A refusal pauses the job, which then asks a different code: when the
// provider answers it, the refused code is asked once more and, refused
// again, fails alone without another pause, so one code the provider refuses
// cannot hold the fill up or stop it.
func TestFillerJobFailsACodeTheProviderRefusesAloneAndGoesOn(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	filler.fail[codes[0]] = errors.Join(ErrProviderRefused, errors.New("synthetic 403"))
	var asked []time.Time
	filler.beforeFill = func(string) { asked = append(asked, filler.now) }
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	want := []string{codes[0], codes[1], codes[0], codes[2]}
	if !slices.Equal(filler.filled, want) {
		t.Fatalf("filled = %v, want %v", filler.filled, want)
	}
	if got := asked[1].Sub(asked[0]); got != 5*time.Minute+2*time.Second {
		t.Fatalf("wait after the first refusal = %v, want the first pause", got)
	}
	if got := asked[3].Sub(asked[2]); got != 2*time.Second {
		t.Fatalf("wait after the code's own refusal = %v, want none", got)
	}
	state := filler.JobState(7)
	if state.Running || state.StopReason != "" || state.Failed != 1 || state.ResumeIn != 0 {
		t.Fatalf("state after the job = %+v, want one failed code and no pause", state)
	}
}

// A refusal of every code is the provider's: the job keeps pausing, fails
// none of its codes, and stops once the provider has refused for an hour.
func TestFillerJobStopsWhenTheProviderRefusesEveryCode(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	for _, code := range codes {
		filler.fail[code] = errors.Join(ErrProviderRefused, errors.New("synthetic 403"))
	}
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	state := filler.JobState(7)
	if state.Running || state.StopReason != StopProviderUnavailable || state.Failed != 0 || state.ResumeIn != 40*time.Minute {
		t.Fatalf("state after the provider kept refusing = %+v", state)
	}
	if len(filler.filled) != 5 || filler.filled[0] != codes[0] || slices.Contains(filler.filled[1:], codes[2]) {
		t.Fatalf("filled = %v, want the first code held aside and the second asked after each pause", filler.filled)
	}
}

func TestFillerJobRemembersFailuresAndRetriesOnlyThem(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	filler.fail[codes[1]] = errors.New("synthetic failure")
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if state := filler.JobState(7); state.Running || state.Failed != 1 {
		t.Fatalf("state after the job = %+v", state)
	}
	delete(filler.fail, codes[1])
	filler.filled = nil
	if err := filler.RetryFailed(7, "", true); err != nil {
		t.Fatal(err)
	}
	if state := filler.JobState(7); !state.Running || !state.Retry || state.Left != 1 || state.Failed != 0 {
		t.Fatalf("state of the retry = %+v", state)
	}
	filler.runWorker()
	if !slices.Equal(filler.filled, []string{codes[1]}) || !slices.Equal(filler.covers, []string{codes[1]}) {
		t.Fatalf("retry filled %v with covers %v", filler.filled, filler.covers)
	}
}

func TestFillerForgetsAFailureOnceALaterFillSucceeds(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	filler.fail[codes[1]] = errors.New("synthetic failure")
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	delete(filler.fail, codes[1])
	// Fill remaining asks for the failed code again, not a retry.
	if err := filler.Start(listJob(7, codes[1:2], false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if state := filler.JobState(7); state.Failed != 0 {
		t.Fatalf("failed after the code was filled = %d, want 0", state.Failed)
	}
}

func TestFillerJobStopsAfterTheCodeInProgress(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(5)
	filler.beforeFill = func(code string) {
		if code == codes[1] {
			filler.Stop(7)
		}
	}
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if !slices.Equal(filler.filled, codes[:2]) || filler.JobState(7).Running {
		t.Fatalf("filled = %v, running %v", filler.filled, filler.JobState(7).Running)
	}
}

func TestFillerSaysWhyAJobStoppedUntilTheNextStarts(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	gone := listJob(7, codes, false)
	read := gone.Next
	gone.Next = func(ctx context.Context, after string, limit int) ([]string, error) {
		if after != "" {
			return nil, ErrSetChanged
		}
		return read(ctx, after, 1)
	}
	if err := filler.Start(gone); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if state := filler.JobState(7); state.Running || state.StopReason != StopSetChanged || !slices.Equal(filler.filled, codes[:1]) {
		t.Fatalf("state after the codes changed = %+v, filled %v", state, filler.filled)
	}

	broken := listJob(7, codes, false)
	broken.Next = func(context.Context, string, int) ([]string, error) { return nil, errors.New("synthetic read failure") }
	if err := filler.Start(broken); err != nil {
		t.Fatal(err)
	}
	if state := filler.JobState(7); state.StopReason != "" {
		t.Fatalf("a started job still says the last one stopped: %+v", state)
	}
	filler.runWorker()
	if state := filler.JobState(7); state.StopReason != StopReadFailed {
		t.Fatalf("state after a read failure = %+v", state)
	}

	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.Stop(7)
	if state := filler.JobState(7); state.StopReason != StopCanceled {
		t.Fatalf("state after a stop = %+v", state)
	}
	if err := filler.Start(listJob(7, codes, false)); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if state := filler.JobState(7); state.StopReason != "" || state.Running {
		t.Fatalf("state after a job that read every code = %+v", state)
	}
}

func TestFillerRetriesARefreshThatFailedAsARefresh(t *testing.T) {
	filler := newManualFiller()
	codes := syntheticCodes(3)
	filler.fail[codes[1]] = errors.New("synthetic failure")
	refresh := listJob(7, codes, false)
	refresh.Kind, refresh.Refresh = KindRefresh, true
	var during JobState
	filler.beforeFill = func(code string) {
		if code == codes[2] {
			during = filler.JobState(7)
		}
	}
	if err := filler.Start(refresh); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if during.Kind != KindRefresh || during.Done != 2 || during.JobFailed != 1 || during.Held != 1 {
		t.Fatalf("state during the refresh = %+v", during)
	}
	if !slices.Equal(filler.refreshed, codes) || filler.JobState(7).Failed != 1 {
		t.Fatalf("refreshed %v, state %+v", filler.refreshed, filler.JobState(7))
	}
	delete(filler.fail, codes[1])
	filler.refreshed = nil
	if err := filler.RetryFailed(7, "", false); err != nil {
		t.Fatal(err)
	}
	filler.runWorker()
	if !slices.Equal(filler.refreshed, codes[1:2]) {
		t.Fatalf("retry refreshed %v, want the failed code asked again as a refresh", filler.refreshed)
	}
}

// autoJob is a source's automatic job that keeps every code but those in
// carded.
func autoJob(sourceID int64, carded ...string) Job {
	return Job{SourceID: sourceID, Keep: func(_ context.Context, codes []string) ([]string, error) {
		kept := []string{}
		for _, code := range codes {
			if !slices.Contains(carded, code) {
				kept = append(kept, code)
			}
		}
		return kept, nil
	}}
}

func TestFillerAutomaticJobTakesNewCodesWhateverRunsAndDropsNone(t *testing.T) {
	filler := newManualFiller()
	manual := syntheticCodes(2)
	found := []string{"RJ02000001", "RJ02000002", "RJ02000003"}
	if err := filler.Start(listJob(7, manual, false)); err != nil {
		t.Fatal(err)
	}
	// An administrator's fill runs: the new codes wait for it.
	if err := filler.Add(autoJob(7, found[1]), found[:2]); err != nil {
		t.Fatalf("add while a fill runs = %v", err)
	}
	if state := filler.JobState(7); !state.Running || state.Auto {
		t.Fatalf("state while the administrator's fill runs = %+v", state)
	}
	filler.beforeFill = func(code string) {
		if code != found[0] {
			return
		}
		// The automatic job runs: a later run's codes join it.
		if state := filler.JobState(7); !state.Auto || state.Kind != KindFill {
			t.Fatalf("state of the automatic job = %+v", state)
		}
		if err := filler.Add(autoJob(7, found[1]), []string{found[0], found[2]}); err != nil {
			t.Fatalf("add while the automatic job runs = %v", err)
		}
	}
	filler.runWorker()
	// A code a card covers by the time it is read is kept out.
	if want := append(append([]string{}, manual...), found[0], found[2]); !slices.Equal(filler.filled, want) {
		t.Fatalf("filled %v, want %v", filler.filled, want)
	}
	if state := filler.JobState(7); state.Running || state.StopReason != "" {
		t.Fatalf("state after the automatic job = %+v", state)
	}
}

func TestFillerTurningAutomaticFillOffLeavesAnAdministratorsFill(t *testing.T) {
	filler := newManualFiller()
	manual := syntheticCodes(2)
	found := []string{"RJ02000001", "RJ02000002"}
	if err := filler.Start(listJob(7, manual, false)); err != nil {
		t.Fatal(err)
	}
	if err := filler.Add(autoJob(7), found); err != nil {
		t.Fatal(err)
	}
	filler.StopAuto(7, StopAutoOff)
	filler.runWorker()
	if !slices.Equal(filler.filled, manual) || filler.JobState(7).StopReason != "" {
		t.Fatalf("filled %v, state %+v; want the administrator's fill alone, finished", filler.filled, filler.JobState(7))
	}

	if err := filler.Add(autoJob(7), found); err != nil {
		t.Fatal(err)
	}
	filler.StopAuto(7, StopAutoOff)
	if state := filler.JobState(7); state.Running || state.StopReason != StopAutoOff {
		t.Fatalf("state after turning the automatic fill off = %+v", state)
	}
	// A stopped automatic fill takes the next run's codes again.
	if err := filler.Add(autoJob(7), found[1:]); err != nil {
		t.Fatal(err)
	}
	if state := filler.JobState(7); !state.Auto || state.Left != 1 || state.StopReason != "" {
		t.Fatalf("state of the next automatic job = %+v", state)
	}
	filler.runWorker()
	if !slices.Equal(filler.filled, append(append([]string{}, manual...), found[1])) {
		t.Fatalf("filled %v", filler.filled)
	}
}
