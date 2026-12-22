package record

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yexca/kikoto/backend/internal/panicguard"
)

// A probe that panics ends the pass with an error once its group is recorded,
// and the next pass gets past the file.
func TestPanickingProbeFailsThePassAndNotTheProcess(t *testing.T) {
	store, db, _ := scannedStore(t, map[string]string{"a.mp4": "a", "b.mp4": "b", "c.mp4": "c"}, WithProber(func(_ context.Context, path string) ([]byte, error) {
		if filepath.Base(path) == "a.mp4" {
			panic("synthetic probe defect")
		}
		return []byte(videoProbeJSON), nil
	}))
	result, err := store.ProbePending(context.Background(), ProbeOptions{Concurrency: 2})
	if !errors.Is(err, panicguard.ErrPanicked) || result.Probed != 1 || result.Failed != 1 {
		t.Fatalf("pass = %+v, %v, want one probed, one failed, and ErrPanicked", result, err)
	}
	for name, want := range map[string]string{"a.mp4": "failed", "b.mp4": "ready", "c.mp4": "pending"} {
		if state, _, _ := probeState(t, db, name); state != want {
			t.Fatalf("%s = %s, want %s", name, state, want)
		}
	}
	if result, err := store.ProbePending(context.Background(), ProbeOptions{Concurrency: 2}); err != nil || result.Probed != 1 || result.Remaining != 0 {
		t.Fatalf("next pass = %+v, %v", result, err)
	}
}
