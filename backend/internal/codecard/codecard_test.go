package codecard

import (
	"context"
	"errors"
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
	fail   map[string]error
	now    time.Time
}

func newManualFiller() *manualFiller {
	manual := &manualFiller{fail: map[string]error{}, now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	manual.Filler = NewFiller(func(worker func(context.Context)) bool {
		manual.worker = worker
		return true
	}, func(_ context.Context, code string) error {
		manual.filled = append(manual.filled, code)
		return manual.fail[code]
	}, 5*time.Minute)
	manual.Filler.now = func() time.Time { return manual.now }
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
	if got := filler.State([]string{"RJ00000003"}); got != (PageState{Failed: 1, ResumeAt: filler.now.Add(5 * time.Minute)}) || filler.worker != nil {
		t.Fatalf("state during the pause = %+v, worker started %v", got, filler.worker != nil)
	}
	filler.now = filler.now.Add(5 * time.Minute)
	filler.Enqueue([]string{"RJ00000003"})
	filler.runWorker()
	if got := strings.Join(filler.filled, ","); got != "RJ00000001,RJ00000003" {
		t.Fatalf("filled after the pause = %s", got)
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
		{Code: "rj00000001", Status: StatusFound, Title: "Synthetic Work", Tags: []string{"Tag", "Tag", " "}, Rating: &rating, CoverCached: true},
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
	if first := cards["RJ00000001"]; len(cards) != 2 || first.Title != "Synthetic Work" || !slices.Equal(first.Tags, []string{"Tag"}) ||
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
