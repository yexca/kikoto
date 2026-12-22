package openlist

import (
	"context"
	"testing"
)

type panickingLister struct{}

func (panickingLister) List(context.Context, string) ([]Entry, error) {
	panic("synthetic listing defect")
}

func (panickingLister) ListRefreshed(context.Context, string) ([]Entry, bool, error) {
	panic("synthetic listing defect")
}

func TestPanickingIndexRunIsRecordedFailedAndFreesItsSource(t *testing.T) {
	store, id := newIndexStore(t)
	scope := Scope{SourceID: id, Key: "example", Root: "/", Depth: 1}
	runAndWait(t, store, RunSource{Scope: scope, Lister: panickingLister{}}, RunRequest{Kind: RunRoot})
	if summary := summaryOf(t, store, scope); summary.Running || summary.StopReason == nil || *summary.StopReason != ErrorUnavailable {
		t.Fatalf("summary = %+v, want a failed run", summary)
	}
	// The source takes another run.
	runAndWait(t, store, RunSource{Scope: scope, Lister: panickingLister{}}, RunRequest{Kind: RunRoot})
}
