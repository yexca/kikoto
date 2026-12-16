package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// A DLTree source's cards are the code cards of the codes its mirror lists.
// They are filled on the same worker as an OpenList source's (see
// newCodeCardFiller): an administrator refreshes or rechecks them, or retries
// the codes that failed, and a source that turns on autoFillCards fills the
// cards of the codes each sync found newly listed (see autoFillDLTreeCards).
// No fill asks for every listed code: a mirror lists far more works than
// anyone browses, so the rest are filled as pages show them.

var errDLTreeCardFillNoMirror = &requestError{
	status: http.StatusConflict, code: "mirror_empty", message: "the source's mirror lists no works yet",
}

var errDLTreeCardFillRequest = &requestError{
	status: http.StatusBadRequest, code: "invalid_request", message: "invalid card fill request",
}

// dltreeSourceSync is a DLTree source's last mirror sync with its cards.
type dltreeSourceSync struct {
	dltree.SyncState
	// Cards is null while the mirror lists nothing.
	Cards *openListCardProgress `json:"cards"`
}

// dltreeCardScope names a code set's counts in the DLTree coverage cache:
// a source's mirror by its id, or the directed fill by dltreePicksFillJob.
func dltreeCardScope(id int64, key string) openlist.Scope {
	return openlist.Scope{SourceID: id, Key: key}
}

// dltreeSyncStamp sums up a mirror's sync state, so its cards are counted
// again once a sync changed what it lists.
func dltreeSyncStamp(state dltree.SyncState) string {
	stamp, _ := json.Marshal([]any{state.Revision, state.LastSuccessAt, state.EntryCount})
	return string(stamp)
}

// dltreeSourceSyncOf reads a DLTree source's sync state with its cards.
// Cards that cannot be read are left out rather than failing the answer.
func (s *Server) dltreeSourceSyncOf(ctx context.Context, sourceID int64) (*dltreeSourceSync, error) {
	state, err := s.dltree.State(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	sync := &dltreeSourceSync{SyncState: state}
	if state.EntryCount == 0 {
		return sync, nil
	}
	set := dltree.Listed{SourceID: sourceID, AnyState: true, Ownership: dltree.OwnershipAll}.CodeSet()
	cards, err := s.codeSetCardProgress(ctx, dltreeCardScope(sourceID, "source"), dltreeSyncStamp(state), sourceID, set)
	if err != nil {
		slog.Warn("dltree card coverage could not be read", "source_id", sourceID, "error", err)
		return sync, nil
	}
	sync.Cards = cards
	return sync, nil
}

// codeSetCardProgress reads the cards of a code set, counted through the
// DLTree coverage cache under scope and stamp, with the card fill the filler
// runs as jobID.
func (s *Server) codeSetCardProgress(ctx context.Context, scope openlist.Scope, stamp string, jobID int64, set codecard.CodeSet) (*openListCardProgress, error) {
	coverage, err := s.dltreeCoverage(ctx, scope, stamp, set)
	if err != nil {
		return nil, err
	}
	job := s.codeCards.JobState(jobID)
	progress := &openListCardProgress{
		Coverage: coverage, Running: job.Running, Waiting: job.Waiting, Kind: job.Kind, Retry: job.Retry, Auto: job.Auto,
		CacheCovers: job.CacheCovers, Current: job.Current, Done: job.Done, Failed: job.Failed,
		SecondsPerRequest: s.cardRequestSeconds(ctx),
	}
	if job.StopReason != "" {
		reason := job.StopReason
		progress.StopReason = &reason
	}
	if job.ResumeIn > 0 {
		// Rounded up, so a viewer never expects the fill back before it is.
		progress.ResumeInSeconds = int((job.ResumeIn + time.Second - 1) / time.Second)
	}
	if !job.Running {
		return progress, nil
	}
	left := int64(job.Left)
	if job.Left < 0 {
		key := job.Selection.Kind + "\x00" + job.Selection.Before.UTC().Format(time.RFC3339Nano) + "\x00" + job.Cursor
		after, err := s.dltreeDiscovery.coverages.fillLeft(scope, key, func() (int64, error) {
			return codecard.CountPicked(ctx, s.db, set, job.Selection, job.Cursor)
		})
		if err != nil {
			return nil, err
		}
		left = int64(job.Held) + after
	}
	progress.Left = &left
	if job.Average > 0 {
		eta := int(math.Ceil(float64(left) * job.Average.Seconds()))
		if job.ResumeIn > 0 {
			eta += progress.ResumeInSeconds
		}
		progress.EtaSeconds = &eta
	}
	return progress, nil
}

// dltreeCoverage counts the cards of a code set through the DLTree coverage
// cache under scope and stamp.
func (s *Server) dltreeCoverage(ctx context.Context, scope openlist.Scope, stamp string, set codecard.CodeSet) (codecard.Coverage, error) {
	return s.dltreeCoverageWith(scope, stamp, func() (codecard.Coverage, bool, error) {
		coverage, err := codecard.CoverageOf(ctx, s.db, set, time.Now())
		return coverage, err == nil, err
	})
}

// dltreeCoverageWith is dltreeCoverage with its own count.
func (s *Server) dltreeCoverageWith(scope openlist.Scope, stamp string, count func() (codecard.Coverage, bool, error)) (codecard.Coverage, error) {
	coverage, _, err := s.dltreeDiscovery.coverages.get(scope, stamp, s.codeCardGeneration.Load(), s.codeCards.Busy(), count)
	return coverage, err
}

type dltreeCardFillRequest struct {
	// Mode is refresh or recheck; a DLTree source has no fill of every
	// listed code.
	Mode string `json:"mode"`
	// OlderThanDays is the age, one of codecard.RefreshAges, past which a
	// refresh asks again for a found card.
	OlderThanDays int  `json:"olderThanDays"`
	RetryFailed   bool `json:"retryFailed"`
	CacheCovers   bool `json:"cacheCovers"`
}

func (request dltreeCardFillRequest) selection(now time.Time) (codecard.Selection, bool) {
	switch request.Mode {
	case codecard.KindRefresh:
		if !slices.Contains(codecard.RefreshAges, request.OlderThanDays) {
			return codecard.Selection{}, false
		}
		return codecard.Selection{Kind: codecard.KindRefresh, Before: now.AddDate(0, 0, -request.OlderThanDays)}, true
	case codecard.KindRecheck:
		return codecard.Selection{Kind: codecard.KindRecheck, Before: now}, true
	}
	return codecard.Selection{}, false
}

// dltreeCardSource reads the DLTree source a card fill request names.
func (s *Server) dltreeCardSource(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if _, ok := s.requirePermission(w, r, "sources:write"); !ok {
		return 0, false
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return 0, false
	}
	record, err := filesource.Get(r.Context(), s.db, id)
	if err != nil || record.SourceType != sourceTypeDLTree {
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
		} else {
			writeError(w, err)
		}
		return 0, false
	}
	return id, true
}

// startDLTreeCardFill refreshes or rechecks the cards of the codes a DLTree
// source's mirror lists, or asks again for the codes whose fill failed, in
// the background.
func (s *Server) startDLTreeCardFill(w http.ResponseWriter, r *http.Request) {
	id, ok := s.dltreeCardSource(w, r)
	if !ok {
		return
	}
	var request dltreeCardFillRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, errDLTreeCardFillRequest)
		return
	}
	if request.RetryFailed {
		s.writeDLTreeCardFillStarted(w, r, id, s.codeCards.RetryFailed(id, "", request.CacheCovers))
		return
	}
	selection, valid := request.selection(time.Now())
	if !valid {
		writeError(w, errDLTreeCardFillRequest)
		return
	}
	state, err := s.dltree.State(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	if state.EntryCount == 0 {
		writeError(w, errDLTreeCardFillNoMirror)
		return
	}
	set := dltree.Listed{SourceID: id, AnyState: true, Ownership: dltree.OwnershipAll}.CodeSet()
	err = s.codeCards.Start(codecard.Job{
		SourceID: id, Kind: selection.Kind, CacheCovers: request.CacheCovers, Refresh: true, Selection: selection,
		Next: func(ctx context.Context, after string, limit int) ([]string, error) {
			return codecard.Pick(ctx, s.db, set, selection, after, limit)
		},
	})
	s.writeDLTreeCardFillStarted(w, r, id, err)
}

func (s *Server) writeDLTreeCardFillStarted(w http.ResponseWriter, r *http.Request, id int64, err error) {
	switch {
	case errors.Is(err, codecard.ErrJobActive):
		writeError(w, errOpenListCardFillActive)
	case err != nil:
		writeError(w, err)
	default:
		s.writeDLTreeCardSource(w, r, id, http.StatusAccepted)
	}
}

// stopDLTreeCardFill stops a DLTree source's card fill. The code being
// requested finishes; every card stored stays.
func (s *Server) stopDLTreeCardFill(w http.ResponseWriter, r *http.Request) {
	id, ok := s.dltreeCardSource(w, r)
	if !ok {
		return
	}
	s.codeCards.Stop(id)
	s.writeDLTreeCardSource(w, r, id, http.StatusOK)
}

func (s *Server) writeDLTreeCardSource(w http.ResponseWriter, r *http.Request, id int64, status int) {
	source, err := s.loadFileSource(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, source)
}

// A DLTree source that turns on autoFillCards fills, after each sync of a
// mirror that was already complete, the cards of the codes the sync added
// (see dltree.Store.OnNewCodes): of those, only the ones no card and no
// described work covers, on the job lane an OpenList source's automatic fill
// uses (see codecard.Filler.Add). The first sync, and the one that rebuilds
// the mirror after a change of address, adds nothing, so turning the fill on
// never asks for what the source already listed. Unlike an OpenList index,
// the mirror keeps no mark of what a sync handed to the fill: a restart drops
// a fill that had not finished, and the next sync hands over only its own
// codes. Turning the fill off, or a change of address, stops it (see
// stopDLTreeAutoFill).

// autoFillDLTreeCards hands the codes a sync of a DLTree source added that
// still need a card to the source's automatic card fill, when the source
// turns it on.
func (s *Server) autoFillDLTreeCards(ctx context.Context, sourceID int64, codes []string) {
	// A save that turns the fill off or changes the address stops the fill
	// while it holds this lock, so a fill is never added across that save.
	s.remoteSourceConfigMu.RLock()
	defer s.remoteSourceConfigMu.RUnlock()
	if s.cfg.IsDemo() {
		return
	}
	record, err := filesource.Get(ctx, s.db, sourceID)
	if err != nil || record.SourceType != sourceTypeDLTree || !record.Config.AutoFillCards {
		return
	}
	keep := s.dltreeAutoFillKeep(sourceID)
	kept, err := keep(ctx, codes)
	if err != nil {
		slog.Warn("dltree automatic card fill could not read its codes", "source_id", sourceID, "error", err)
		return
	}
	if len(kept) == 0 {
		return
	}
	err = s.codeCards.Add(codecard.Job{SourceID: sourceID, CacheCovers: record.Config.AutoFillCovers, Keep: keep}, kept)
	if err != nil {
		slog.Warn("dltree automatic card fill did not start", "source_id", sourceID, "error", err)
	}
}

// dltreeAutoFillKeep returns, of some codes, those the source's mirror still
// lists that no card and no described work covers.
func (s *Server) dltreeAutoFillKeep(sourceID int64) func(context.Context, []string) ([]string, error) {
	return func(ctx context.Context, codes []string) ([]string, error) {
		kept := []string{}
		for start := 0; start < len(codes); start += dltree.MaxListedCodes {
			chunk := codes[start:min(start+dltree.MaxListedCodes, len(codes))]
			args := make([]any, 0, len(chunk))
			for _, code := range chunk {
				args = append(args, code)
			}
			set := dltree.Listed{
				SourceID: sourceID, AnyState: true, Ownership: dltree.OwnershipAll,
				Where: "entry.code IN (" + sqlPlaceholders(len(chunk)) + ")", WhereArgs: args,
			}.CodeSet()
			picked, err := codecard.Pick(ctx, s.db, set, codecard.Selection{Kind: codecard.KindFill}, "", len(chunk))
			if err != nil {
				return nil, err
			}
			kept = append(kept, picked...)
		}
		return kept, nil
	}
}

// stopDLTreeAutoFill stops what a saved DLTree source's card fill no longer
// reads: every fill of a source whose address changed, which drops its
// mirror, and the automatic fill of a source that turned it off. The caller
// holds remoteSourceConfigMu.
func (s *Server) stopDLTreeAutoFill(sourceID int64, addressChanged, wasAuto, auto bool) {
	switch {
	case addressChanged:
		s.codeCards.StopFor(sourceID, codecard.StopSetChanged)
	case wasAuto && !auto:
		s.codeCards.StopAuto(sourceID, codecard.StopAutoOff)
	}
}

// dltreePicksFillJob is the card fill job of the directed fill (see
// startDLTreePicksFill): no source's id, since it reads every enabled DLTree
// source's mirror.
const dltreePicksFillJob int64 = -1

// dltreeInterestStamp sums up the interests a directed fill reads.
func dltreeInterestStamp(listed dltree.Listed, interests dltree.Interests) string {
	stamp, _ := json.Marshal([]any{strconv.FormatInt(listed.SourceID, 10), listed.Ownership, interests})
	return string(stamp)
}
