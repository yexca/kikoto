// Package panicguard keeps a panic in a background goroutine from ending the
// process. It has no application imports.
//
// Each goroutine decides what a panic means for it: work whose caller waits
// for a result reports an error, a loop starts again, and a one-shot task ends
// after its own deferred calls released what it held. A goroutine recovers
// once, so a panic is logged once.
package panicguard

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

// ErrPanicked stands in for a recovered panic. It names no cause, so it may
// reach stored state and public errors; the panic itself is only logged.
var ErrPanicked = errors.New("background task stopped unexpectedly")

const (
	minimumRestartDelay = time.Second
	maximumRestartDelay = time.Minute
)

// Recover ends a panic of the function that deferred it: it logs the panic
// with its stack under the task's name and sets *err to ErrPanicked. A nil err
// only logs. It must be deferred directly, as in
//
//	defer panicguard.Recover("probe media", &err)
//
// and after the deferred calls that read *err.
func Recover(task string, err *error) {
	recovered := recover()
	if recovered == nil {
		return
	}
	slog.Error("background task panicked", "task", task, "panic", recovered, "stack", string(debug.Stack()))
	if err != nil {
		*err = ErrPanicked
	}
}

// Loop runs a long-running worker until it returns or ctx ends. A worker that
// panics starts again after a delay that doubles from a second to a minute and
// falls back to a second once the worker has run for a minute.
func Loop(ctx context.Context, task string, worker func(context.Context)) {
	delay := minimumRestartDelay
	for {
		started := time.Now()
		if runWorker(ctx, task, worker) == nil {
			return
		}
		if time.Since(started) >= maximumRestartDelay {
			delay = minimumRestartDelay
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, maximumRestartDelay)
	}
}

func runWorker(ctx context.Context, task string, worker func(context.Context)) (err error) {
	defer Recover(task, &err)
	worker(ctx)
	return nil
}

// TaskName names a function for Recover and Loop, such as
// "httpapi.(*Server).RefreshVideoHardware" for a method value, where a caller
// only has the function to run. A function literal is named after the function
// that holds it.
func TaskName(fn any) string {
	value := reflect.ValueOf(fn)
	if value.Kind() != reflect.Func || value.IsNil() {
		return "unnamed"
	}
	name := runtime.FuncForPC(value.Pointer()).Name()
	return strings.TrimSuffix(name[strings.LastIndex(name, "/")+1:], "-fm")
}
