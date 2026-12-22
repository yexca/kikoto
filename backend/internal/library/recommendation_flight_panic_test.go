package library

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/panicguard"
)

func TestPanickingRecommendationPreparationReleasesItsWaiters(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Without a database the first read of the preparation panics.
	store := NewStore(nil)
	const waiters = 3
	results := make(chan error, waiters)
	for range waiters {
		go func() {
			_, err := store.joinRecommendationPreparation(ctx, "example", 1, 1, 1, RecommendationConfig{}, "{}")
			results <- err
		}()
	}
	for range waiters {
		if err := <-results; !errors.Is(err, panicguard.ErrPanicked) {
			t.Fatalf("waiter = %v, want ErrPanicked", err)
		}
	}
	store.recommendationMu.Lock()
	defer store.recommendationMu.Unlock()
	if len(store.recommendationFlights) != 0 {
		t.Fatal("the ended preparation still reads as running")
	}
}
