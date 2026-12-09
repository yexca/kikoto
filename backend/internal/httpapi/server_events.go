package httpapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/yexca/kikoto/backend/internal/storage"
)

// serverEventTiming paces the server event stream.
type serverEventTiming struct {
	// Spacing is the shortest time between two reads of the bell inputs'
	// stamp after commits, so a burst of writes costs one read.
	Spacing time.Duration
	// Fallback is how often commits that leave the stamp unchanged still
	// make each stream read its bell, for a change the stamp cannot see.
	Fallback time.Duration
	// Heartbeat keeps proxies from closing an idle stream.
	Heartbeat time.Duration
	// Lifetime ends a stream that has stayed open this long; the client opens
	// another, which authenticates again.
	Lifetime time.Duration
}

var defaultServerEventTiming = serverEventTiming{
	Spacing:   2 * time.Second,
	Fallback:  time.Minute,
	Heartbeat: 15 * time.Second,
	Lifetime:  10 * time.Minute,
}

// bellChangeWatcher tells every open stream when the bell's inputs changed.
// It reads one stamp for the whole server after commits, so a running job's
// heartbeats and progress, which leave the stamp unchanged, cost no stream a
// read of its bell.
func (s *Server) bellChangeWatcher() *storage.StampWatcher {
	s.bellChangesOnce.Do(func() {
		timing := s.serverEvents
		s.bellChanges = storage.NewStampWatcher(s.commits, s.workflowStore.BellStamp, timing.Spacing, timing.Fallback)
	})
	return s.bellChanges
}

// streamServerEvents tells a client when what it shows has changed, without
// the change itself: the client reads it through the ordinary, permission
// checked endpoints. A `notifications` event carries the version of the
// header bell; it is sent once the stream opens and again whenever a commit
// changes the version. The stream reads its bell only after a commit changes
// what the bell is decided from, or once a minute while other commits keep
// coming. The stream takes the bell's page and pageSize.
func (s *Server) streamServerEvents(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireNotificationSummaryAccess(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "stream_unavailable", "event stream is unavailable", true)
		return
	}
	// Subscribing first means a commit made while the first version is read
	// is still seen afterwards.
	commits, unsubscribe := s.bellChangeWatcher().Subscribe()
	defer unsubscribe()
	readVersion := func() (string, error) {
		summary, err := s.loadNotificationSummary(r, actor)
		if err != nil {
			return "", err
		}
		return notificationSummaryVersion(summary)
	}
	version, err := readVersion()
	if err != nil {
		writeError(w, err)
		return
	}

	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	writeVersion := func() error {
		payload, err := json.Marshal(map[string]string{"version": version})
		if err != nil {
			return err
		}
		return writeWorkflowSSE(w, flusher, "notifications", 0, payload)
	}
	if err := writeVersion(); err != nil {
		return
	}

	timing := s.serverEvents
	lifetime := time.NewTimer(timing.Lifetime)
	defer lifetime.Stop()
	heartbeat := time.NewTicker(timing.Heartbeat)
	defer heartbeat.Stop()
	lastRead := time.Now()
	var due <-chan time.Time
	for {
		select {
		case <-r.Context().Done():
			return
		case <-lifetime.C:
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-commits:
			if due == nil {
				due = time.After(max(0, timing.Spacing-time.Since(lastRead)))
			}
		case <-due:
			due = nil
			next, err := readVersion()
			lastRead = time.Now()
			if err != nil {
				slog.Debug("server event stream ended", "user_id", actor.ID, "error", err)
				return
			}
			if next == version {
				continue
			}
			version = next
			if err := writeVersion(); err != nil {
				return
			}
		}
	}
}
