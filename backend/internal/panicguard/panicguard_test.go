package panicguard

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &output
}

func explode(context.Context) { panic("synthetic private detail") }

func TestRecoverLogsAPanicOnceAndReturnsAnErrorWithoutItsText(t *testing.T) {
	log := captureLog(t)
	err := func() (err error) {
		defer Recover(TaskName(explode), &err)
		explode(context.Background())
		return nil
	}()
	if !errors.Is(err, ErrPanicked) || strings.Contains(err.Error(), "synthetic private detail") {
		t.Fatalf("error = %v, want ErrPanicked without the panic text", err)
	}
	record := log.String()
	if strings.Count(record, "\n") != 1 {
		t.Fatalf("log = %q, want one record", record)
	}
	for _, want := range []string{"level=ERROR", "task=panicguard.explode", "synthetic private detail", "panicguard_test.go"} {
		if !strings.Contains(record, want) {
			t.Fatalf("log = %q, want %q", record, want)
		}
	}
}

func TestLoopRestartsAPanickingWorkerWithABoundedDelay(t *testing.T) {
	captureLog(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := time.Now()
		var starts []time.Duration
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			Loop(ctx, "example worker", func(ctx context.Context) {
				starts = append(starts, time.Since(started).Round(time.Second))
				if len(starts) == 9 {
					// It ran for long enough that the next panic is a new one.
					time.Sleep(2 * time.Minute)
				}
				if len(starts) == 10 {
					<-ctx.Done()
					return
				}
				explode(ctx)
			})
		}()
		time.Sleep(time.Hour)
		synctest.Wait()
		want := []time.Duration{0, 1, 3, 7, 15, 31, 63, 123, 183, 304}
		if len(starts) != len(want) {
			t.Fatalf("starts = %v, want %d of them", starts, len(want))
		}
		for index := range want {
			if starts[index] != want[index]*time.Second {
				t.Fatalf("starts = %v, want seconds %d", starts, want)
			}
		}
		cancel()
		<-ended
	})
}

func TestLoopStopsWaitingToRestartOnceItsContextEnds(t *testing.T) {
	captureLog(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		started := time.Now()
		time.AfterFunc(500*time.Millisecond, cancel)
		Loop(ctx, "example worker", explode)
		if waited := time.Since(started); waited != 500*time.Millisecond {
			t.Fatalf("the loop ended after %v, want at the cancellation", waited)
		}
	})
}
