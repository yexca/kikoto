package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

// A DLTree source is an index: it says which work codes its server lists and
// nothing more. Kikoto keeps a mirror of that list per source, so card badges
// and the work detail read the database and never the server. The mirror
// never creates a work and never records source presence.

const (
	sourceTypeDLTree = filesource.TypeDLTree
	// dltreeSyncTimeout bounds one sync, every page included. Pages are sent
	// with the remote request delay, about a second each by default, so the
	// bound leaves room for a first snapshot of a large index.
	dltreeSyncTimeout = 30 * time.Minute
	// dltreeRequestTimeout bounds one request of a sync, so a stalled page
	// ends that request and not the whole sync's budget.
	dltreeRequestTimeout = 2 * time.Minute
	// dltreeLookupTimeout bounds one live lookup.
	dltreeLookupTimeout = 20 * time.Second
	// dltreeScheduleCheckPeriod is how often due syncs are looked for.
	dltreeScheduleCheckPeriod = 15 * time.Minute
	// dltreeScheduleInitialDelay lets startup settle before the first check.
	dltreeScheduleInitialDelay = 2 * time.Minute
)

func (s *Server) dltreeClientForSource(source remoteSourceForUse, timeout time.Duration) (*dltree.Client, error) {
	return dltree.NewClient(source.Endpoint.APIURL, s.sourceCrawlHTTPClient(source, timeout), source.Credential.Password)
}

// syncDLTreeSource syncs one enabled source and records the outcome as the
// source's health. The protected log keeps the upstream failure. A sync whose
// source changed address while it read is discarded and run once more against
// the new address.
func (s *Server) syncDLTreeSource(ctx context.Context, sourceID int64) (dltree.Result, error) {
	result, err := s.syncDLTreeSourceOnce(ctx, sourceID)
	if errors.Is(err, dltree.ErrSourceChanged) {
		return s.syncDLTreeSourceOnce(ctx, sourceID)
	}
	return result, err
}

func (s *Server) syncDLTreeSourceOnce(ctx context.Context, sourceID int64) (dltree.Result, error) {
	// The epoch is read before the settings it describes, so a save that
	// lands between the two makes this sync stale instead of mixing them.
	epoch := s.dltree.Epoch(sourceID)
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		return dltree.Result{}, err
	}
	if source.SourceType != sourceTypeDLTree || !source.Enabled {
		return dltree.Result{}, errDLTreeSourceNotUsable
	}
	ctx, cancel := context.WithTimeout(ctx, dltreeSyncTimeout)
	defer cancel()
	client, err := s.dltreeClientForSource(source, dltreeRequestTimeout)
	if err != nil {
		return dltree.Result{}, err
	}
	result, syncErr := s.dltree.SyncAt(ctx, source.ID, client, time.Now(), epoch)
	// A cancelled sync, such as at shutdown, says nothing about the source, nor
	// does one that read the source before its address changed; one that ran
	// out of time is a failed attempt.
	if syncErr != nil && (errors.Is(ctx.Err(), context.Canceled) || errors.Is(syncErr, dltree.ErrSourceChanged)) {
		return dltree.Result{}, syncErr
	}
	status := "healthy"
	if syncErr != nil {
		status = "unavailable"
		slog.Warn("dltree sync failed", "source_id", source.ID, "error", syncErr)
	}
	if err := s.updateSourceHealth(context.WithoutCancel(ctx), source.ID, status); err != nil {
		return dltree.Result{}, errors.Join(syncErr, err)
	}
	if syncErr == nil && !result.Unchanged {
		s.checkAvailabilityWatchList(context.WithoutCancel(ctx), source.ID)
	}
	return result, syncErr
}

var errDLTreeSourceNotUsable = &requestError{
	status: http.StatusConflict, code: "source_not_usable", message: "the source is not an enabled DLTree source",
}

// syncDLTreeSourceSoon brings a source that was just saved up to date, in the
// background under the server's lifetime, so a stop ends the sync and records
// nothing. clearFirst invalidates its mirror before the save answers, for a
// source whose address changed: a sync that read the old server is discarded
// when it writes. syncAfter then syncs it. A source that syncs reads as
// syncing before the save answers, so a list read right after it shows the
// sync in progress.
func (s *Server) syncDLTreeSourceSoon(ctx context.Context, sourceID int64, clearFirst, syncAfter bool) {
	if clearFirst {
		if err := s.dltree.Invalidate(context.WithoutCancel(ctx), sourceID); err != nil {
			slog.Warn("dltree mirror was not cleared after an address change", "source_id", sourceID, "error", err)
			return
		}
	}
	if !syncAfter {
		return
	}
	done := s.dltree.BeginSync(sourceID)
	if !s.Go(func(lifetime context.Context) {
		defer done()
		if _, err := s.syncDLTreeSource(lifetime, sourceID); err != nil && lifetime.Err() == nil &&
			!errors.Is(err, sql.ErrNoRows) && !errors.Is(err, errDLTreeSourceNotUsable) {
			slog.Warn("dltree sync after save did not finish", "source_id", sourceID, "error", err)
		}
	}) {
		done()
	}
}

// runDLTreeSyncWorker syncs each enabled DLTree source that syncs on its own
// once its interval has passed since its last attempt.
func (s *Server) runDLTreeSyncWorker(ctx context.Context) {
	timer := time.NewTimer(dltreeScheduleInitialDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if !s.layoutMigrationActive.Load() {
			s.syncDueDLTreeSources(ctx, time.Now())
		}
		timer.Reset(dltreeScheduleCheckPeriod)
	}
}

func (s *Server) syncDueDLTreeSources(ctx context.Context, now time.Time) {
	records, err := filesource.List(ctx, s.db, filesource.AllSources)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("list dltree sources", "error", err)
		}
		return
	}
	for _, record := range records {
		if record.SourceType != sourceTypeDLTree || !record.Enabled || !record.Config.AutoSync || ctx.Err() != nil {
			continue
		}
		state, err := s.dltree.State(ctx, record.ID)
		if err != nil {
			slog.Error("read dltree sync state", "source_id", record.ID, "error", err)
			continue
		}
		if !dltreeSyncDue(state, record.Config.SyncIntervalHours, now) {
			continue
		}
		if _, err := s.syncDLTreeSource(ctx, record.ID); err != nil && ctx.Err() == nil {
			slog.Warn("scheduled dltree sync did not finish", "source_id", record.ID, "error", err)
		}
	}
}

// dltreeSyncDue reports a source never attempted, or attempted at least its
// interval ago. A failed attempt waits the same interval, so an offline
// server is not asked every check.
func dltreeSyncDue(state dltree.SyncState, intervalHours int, now time.Time) bool {
	if state.LastAttemptAt == nil {
		return true
	}
	last, err := time.Parse(time.RFC3339, *state.LastAttemptAt)
	if err != nil {
		return true
	}
	interval := time.Duration(filesource.NormalizeSyncIntervalHours(intervalHours)) * time.Hour
	return !now.Before(last.Add(interval))
}

// syncDLTreeSourceNow is Settings' "Sync now". It answers with the source as
// the sync left it, its health and sync state included.
func (s *Server) syncDLTreeSourceNow(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return
	}
	// The sync runs under the server's lifetime and finishes even if the request
	// is dropped, for example by a proxy timeout, so a long first snapshot is
	// not thrown away; a stop ends it.
	type syncOutcome struct {
		result dltree.Result
		err    error
	}
	outcome := make(chan syncOutcome, 1)
	if !s.Go(func(lifetime context.Context) {
		var finished syncOutcome
		// The request waits for an outcome, also of a sync that panics.
		defer func() { outcome <- finished }()
		defer panicguard.Recover("dltree sync now", &finished.err)
		finished.result, finished.err = s.syncDLTreeSource(lifetime, id)
	}) {
		writeAPIError(w, http.StatusServiceUnavailable, "service_stopping", "The server is stopping.", true)
		return
	}
	var finished syncOutcome
	select {
	case finished = <-outcome:
	case <-r.Context().Done():
		return
	}
	result, err := finished.result, finished.err
	if errors.Is(err, sql.ErrNoRows) {
		writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
		return
	}
	var requestErr *requestError
	if err != nil && errors.As(err, &requestErr) {
		writeError(w, err)
		return
	}
	source, loadErr := s.loadFileSource(r, id)
	if loadErr != nil {
		writeError(w, loadErr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"synced": err == nil, "unchanged": result.Unchanged, "source": source})
}

// listDLTreeListings answers which of a page's codes an enabled DLTree source
// lists, from the mirrors only. enabled is false when no such source exists,
// so a client can stop asking.
func (s *Server) listDLTreeListings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "library:read"); !ok {
		return
	}
	enabled, err := s.dltree.HasEnabledSource(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	codes := strings.FieldsFunc(r.URL.Query().Get("codes"), func(char rune) bool { return char == ',' || char == ' ' })
	if len(codes) > dltree.MaxListedCodes {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "too many codes", false)
		return
	}
	listings := []dltree.Listing{}
	if enabled {
		if listings, err = s.dltree.Listed(r.Context(), codes); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "listings": listings})
}

// dltreeWorkSource is one enabled DLTree source on a work's detail page.
type dltreeWorkSource struct {
	SourceID      int64           `json:"sourceId"`
	DisplayName   string          `json:"displayName"`
	Listed        bool            `json:"listed"`
	Listing       *dltree.Listing `json:"listing"`
	LastSuccessAt *string         `json:"lastSuccessAt"`
	LastStatus    string          `json:"lastStatus"`
	// CheckError is set when a live check of this source failed; the mirror
	// row is then the last synced one.
	CheckError string `json:"checkError,omitempty"`
}

func (s *Server) getWorkDLTreeListings(w http.ResponseWriter, r *http.Request) {
	s.writeWorkDLTreeListings(w, r, false)
}

// checkWorkDLTreeListingsNow asks every enabled DLTree source about the work
// and records the answers in their mirrors.
func (s *Server) checkWorkDLTreeListingsNow(w http.ResponseWriter, r *http.Request) {
	s.writeWorkDLTreeListings(w, r, true)
}

func (s *Server) writeWorkDLTreeListings(w http.ResponseWriter, r *http.Request, live bool) {
	permission := "library:read"
	if live {
		permission = "remote:track"
	}
	if _, ok := s.requirePermission(w, r, permission); !ok {
		return
	}
	code := workcode.NormalizeCatalog(r.PathValue("code"))
	if code == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "a catalog work code is required", false)
		return
	}
	if !s.requireDemoWorkCode(w, r, code) {
		return
	}
	records, err := filesource.List(r.Context(), s.db, filesource.AllSources)
	if err != nil {
		writeError(w, err)
		return
	}
	sources := []dltreeWorkSource{}
	for _, record := range records {
		if record.SourceType != sourceTypeDLTree || !record.Enabled {
			continue
		}
		item := dltreeWorkSource{SourceID: record.ID, DisplayName: record.DisplayName}
		if live {
			item.CheckError = s.lookupDLTreeCode(r.Context(), record, code)
		}
		state, err := s.dltree.State(r.Context(), record.ID)
		if err != nil {
			writeError(w, err)
			return
		}
		item.LastSuccessAt, item.LastStatus = state.LastSuccessAt, state.LastStatus
		sources = append(sources, item)
	}
	listings, err := s.dltree.Listed(r.Context(), []string{code})
	if err != nil {
		writeError(w, err)
		return
	}
	for index := range sources {
		for _, listing := range listings {
			if listing.SourceID == sources[index].SourceID {
				sources[index].Listed, sources[index].Listing = true, &listing
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workCode": code, "sources": sources})
}

// lookupDLTreeCode asks one source about a code and records its answer. It
// returns a public failure label, never the upstream error.
func (s *Server) lookupDLTreeCode(ctx context.Context, record filesource.Record, code string) string {
	source, err := remoteSourceForUseFrom(record)
	if err != nil {
		return "unavailable"
	}
	ctx, cancel := context.WithTimeout(ctx, dltreeLookupTimeout)
	defer cancel()
	client, err := s.dltreeClientForSource(source, dltreeLookupTimeout)
	if err == nil {
		var result dltree.LookupResult
		if result, err = client.Lookup(ctx, []string{code}); err == nil {
			err = s.dltree.ApplyLookup(ctx, source.ID, result, time.Now())
		}
	}
	if err != nil {
		slog.Warn("dltree lookup failed", "source_id", source.ID, "error", err)
		return "unavailable"
	}
	return ""
}
