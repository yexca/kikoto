package openlist

import (
	"context"
	"testing"
	"time"
)

// A viewer that reads the index after a run ended but before what follows it
// started, such as the source's automatic card fill, sees it coming instead of
// nothing running, and stops seeing it once it started.
func TestIndexReadsAsFollowingUpUntilWhatFollowsARunStarted(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":       {dir("Circle")},
		"/Circle": {dir("RJ00000001")},
	}}
	store, id := newIndexStore(t)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	store.OnAdded = func(context.Context, Scope) {
		entered <- struct{}{}
		<-release
	}
	scope := Scope{SourceID: id, Key: "scope-a", Root: "/", Depth: 2}
	source := RunSource{Scope: scope, Lister: newTestClient(t, fake, Credentials{}, nil)}
	runAndWait(t, store, source, RunRequest{Kind: RunRoot})
	runAndWait(t, store, source, RunRequest{Kind: RunContinue})
	if summary := summaryOf(t, store, scope); summary.Status != IndexComplete || summary.FollowUp {
		t.Fatalf("summary of the built index = %+v", summary)
	}

	fake.set("/Circle", []Entry{dir("RJ00000001"), dir("RJ00000002")})
	if err := store.Start(context.Background(), source, RunRequest{Kind: RunRefresh, Path: "/", Recursive: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not start what follows it")
	}
	if summary := summaryOf(t, store, scope); summary.Running || !summary.FollowUp {
		t.Fatalf("summary while what follows the run starts = %+v", summary)
	}
	close(release)
	deadline := time.Now().Add(10 * time.Second)
	for summaryOf(t, store, scope).FollowUp {
		if time.Now().After(deadline) {
			t.Fatal("the source still reads as following up")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
