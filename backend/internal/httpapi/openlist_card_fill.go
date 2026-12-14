package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// An OpenList source's card fill is the step after its index: it asks DLsite
// for the card of every code the index holds that no card and no described
// work covers, one code at a time, on the worker the pages' card fill uses
// (see newCodeCardFiller). A refresh asks again for the found cards fetched
// more than some days ago, and a recheck for the codes DLsite did not list;
// both keep each stored card until its new answer replaces it. An
// administrator starts each from the index panel or the source card; only a
// source that fills cards on its own starts a fill of the codes its index
// runs found new (see autoFillOpenListCards). A restart forgets every fill.
// Its progress is counted from the database, so a fill started again reads
// only what is left.

var errOpenListCardFillActive = &requestError{
	status: http.StatusConflict, code: "card_fill_active", message: "a card fill of the source is already active",
}

var errOpenListCardFillNoIndex = &requestError{
	status: http.StatusConflict, code: "index_none", message: "the source's index holds no works yet",
}

var errOpenListCardFillRequest = &requestError{
	status: http.StatusBadRequest, code: "invalid_request", message: "invalid card fill request",
}

// openListCardProgress is a source's cards: what the database says covers
// its indexed codes, and the card fill an administrator started.
type openListCardProgress struct {
	codecard.Coverage
	Running bool `json:"running"`
	// Waiting says another source's card fill holds the worker.
	Waiting bool `json:"waiting"`
	// Path is the folder the running fill covers, or "" for the whole index.
	Path string `json:"path"`
	// Kind is what the running fill asks for: fill, refresh, recheck, or
	// retry; "" while none runs.
	Kind string `json:"kind"`
	// Retry says the running fill asks again for the codes that failed.
	Retry bool `json:"retry"`
	// Auto says the running fill is the source's automatic fill of the codes
	// its index runs found new.
	Auto        bool `json:"auto"`
	CacheCovers bool `json:"cacheCovers"`
	// Current is the code being requested, or "".
	Current string `json:"current"`
	// Done counts the codes the running fill filled or failed, and Left those
	// it still asks for; null while none runs.
	Done int    `json:"done"`
	Left *int64 `json:"left"`
	// Failed counts the codes whose fill failed and that no later fill
	// filled, since the server started.
	Failed int `json:"failed"`
	// StopReason says why the source's last fill stopped early: canceled,
	// set_changed, read_failed, auto_off, or provider_unavailable; null when
	// it read all its codes.
	StopReason *string `json:"stopReason"`
	// ResumeInSeconds is how long DLsite's pause still holds, by the server's
	// clock; absent while none holds.
	ResumeInSeconds int `json:"resumeInSeconds,omitempty"`
	// EtaSeconds estimates how long the running fill still takes, from the
	// recent fills; null while unknown.
	EtaSeconds *int `json:"etaSeconds"`
	// SecondsPerRequest estimates one DLsite request from the configured
	// request pacing, for the estimate shown before a fill starts.
	SecondsPerRequest float64 `json:"secondsPerRequest"`
}

// openListSourceIndex is an OpenList source's index at a glance with its
// cards, for the source list and a source tab.
type openListSourceIndex struct {
	openlist.Summary
	Cards *openListCardProgress `json:"cards"`
}

// openListIndexStateResponse is the index panel's state with the source's
// cards.
type openListIndexStateResponse struct {
	openlist.State
	Cards *openListCardProgress `json:"cards"`
}

// openListCodeSet is the codes the index holds in a folder's subtree, the
// root's when dir is empty. found is false while the index does not hold the
// folder.
func (s *Server) openListCodeSet(ctx context.Context, scope openlist.Scope, dir string) (codecard.CodeSet, bool, error) {
	query, args, found, err := s.openListIndex.Codes(ctx, scope, dir)
	return codecard.CodeSet{Query: query, Args: args}, found, err
}

// openListCoverage counts the cards of the codes the index holds in a
// folder's subtree, the root's when dir is empty, from the coverage cache
// (see openListCoverageCache). indexStamp sums up what the index says of the
// folder, such as its counts and when it was last listed, so a count is read
// again once the index changed. found is false while the index does not hold
// the folder.
func (s *Server) openListCoverage(ctx context.Context, scope openlist.Scope, dir, indexStamp string) (codecard.Coverage, bool, error) {
	return s.openListCoverages.get(scope, dir+"\x00"+indexStamp, s.codeCardGeneration.Load(), s.codeCards.Busy(), func() (codecard.Coverage, bool, error) {
		set, found, err := s.openListCodeSet(ctx, scope, dir)
		if err != nil || !found {
			return codecard.Coverage{}, false, err
		}
		coverage, err := codecard.CoverageOf(ctx, s.db, set, time.Now())
		return coverage, err == nil, err
	})
}

// openListSummaryStamp sums up an index summary for openListCoverage.
func openListSummaryStamp(summary openlist.Summary) string {
	stamp, _ := json.Marshal(summary)
	return string(stamp)
}

// openListCardProgress reads the cards of a source whose index summary is
// summary, or nil while its index holds nothing to count.
func (s *Server) openListCardProgress(ctx context.Context, scope openlist.Scope, summary openlist.Summary) (*openListCardProgress, error) {
	coverage, found, err := s.openListCoverage(ctx, scope, "", openListSummaryStamp(summary))
	if err != nil || !found {
		return nil, err
	}
	job := s.codeCards.JobState(scope.SourceID)
	progress := &openListCardProgress{
		Coverage: coverage, Running: job.Running, Waiting: job.Waiting, Path: job.Path, Kind: job.Kind, Retry: job.Retry, Auto: job.Auto,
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
	left, err := s.openListCardFillLeft(ctx, scope, job)
	if err != nil {
		return nil, err
	}
	progress.Left = &left
	if job.Average <= 0 {
		return progress, nil
	}
	eta := int(math.Ceil(float64(left) * job.Average.Seconds()))
	if job.ResumeIn > 0 {
		eta += progress.ResumeInSeconds
	}
	progress.EtaSeconds = &eta
	return progress, nil
}

// openListCardFillLeft counts what a running fill still asks for: the codes
// it holds and those its selection still picks after its cursor, which the
// coverage cache keeps until the fill reads its next batch or for
// openListCoverageTTL. A retry holds all of its codes.
func (s *Server) openListCardFillLeft(ctx context.Context, scope openlist.Scope, job codecard.JobState) (int64, error) {
	if job.Left >= 0 {
		return int64(job.Left), nil
	}
	key := job.Path + "\x00" + job.Selection.Kind + "\x00" + job.Selection.Before.UTC().Format(time.RFC3339Nano) + "\x00" + job.Cursor
	after, err := s.openListCoverages.fillLeft(scope, key, func() (int64, error) {
		set, found, err := s.openListCodeSet(ctx, scope, job.Path)
		if err != nil || !found {
			return 0, err
		}
		return codecard.CountPicked(ctx, s.db, set, job.Selection, job.Cursor)
	})
	return int64(job.Held) + after, err
}

// cardRequestSeconds estimates one DLsite request: the configured pause
// between requests and about a second for the answer.
func (s *Server) cardRequestSeconds(ctx context.Context) float64 {
	return durationFromSettingSeconds(s.settingFloatContext(ctx, "remote_request_delay_base_seconds", 0.5)).Seconds() + 1
}

// openListSourceIndexOf adds a source's cards to its index summary, which
// names no path, so the running fill's folder is left out. Cards that cannot
// be read are left out rather than failing the answer.
func (s *Server) openListSourceIndexOf(ctx context.Context, scope openlist.Scope, summary openlist.Summary) *openListSourceIndex {
	cards, err := s.openListCardProgress(ctx, scope, summary)
	if err != nil {
		slog.Warn("openlist card coverage could not be read", "source_id", scope.SourceID, "error", err)
	}
	if cards != nil {
		cards.Path = ""
	}
	return &openListSourceIndex{Summary: summary, Cards: cards}
}

// openListIndexSummary is an OpenList source's index at a glance, for the
// source list.
func (s *Server) openListIndexSummary(ctx context.Context, record filesource.Record) (*openListSourceIndex, error) {
	scope := openListScopeOf(record.ID, record.Endpoint.APIURL, record.Credential.Username, record.Config)
	summary, err := s.openListIndex.Summary(ctx, scope)
	if err != nil {
		return nil, err
	}
	return s.openListSourceIndexOf(ctx, scope, summary), nil
}

// remoteWorksIndexSummary is the index summary a source tab shows above the
// works of a source without a catalog, or nil for a source with one. It names
// no path. A summary that cannot be read is left out rather than failing the
// page.
func (s *Server) remoteWorksIndexSummary(ctx context.Context, source remoteSourceForUse) *openListSourceIndex {
	if source.SourceType != sourceTypeOpenList {
		return nil
	}
	scope := openListScope(source)
	summary, err := s.openListIndex.Summary(ctx, scope)
	if err != nil {
		slog.Warn("openlist index summary could not be read", "source_id", source.ID, "error", err)
		return nil
	}
	return s.openListSourceIndexOf(ctx, scope, summary)
}

func (s *Server) writeOpenListIndexState(w http.ResponseWriter, ctx context.Context, source remoteSourceForUse, status int) {
	scope := openListScope(source)
	state, err := s.openListIndex.State(ctx, scope)
	if err != nil {
		writeError(w, err)
		return
	}
	cards, err := s.openListCardProgress(ctx, scope, state.Summary)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, openListIndexStateResponse{State: state, Cards: cards})
}

type openListCardFillRequest struct {
	// Path limits the fill to a folder's subtree; empty fills the whole index.
	Path        string `json:"path"`
	CacheCovers bool   `json:"cacheCovers"`
	// RetryFailed asks again for the codes whose fill failed instead.
	RetryFailed bool `json:"retryFailed"`
	// Mode is fill (the default), refresh, or recheck.
	Mode string `json:"mode"`
	// OlderThanDays is the age, one of codecard.RefreshAges, past which a
	// refresh asks again for a found card.
	OlderThanDays int `json:"olderThanDays"`
}

// selection is the codes a request asks for, picked at now.
func (request openListCardFillRequest) selection(now time.Time) (codecard.Selection, bool) {
	switch request.Mode {
	case "", codecard.KindFill:
		return codecard.Selection{Kind: codecard.KindFill}, true
	case codecard.KindRefresh:
		if !slices.Contains(codecard.RefreshAges, request.OlderThanDays) {
			return codecard.Selection{}, false
		}
		return codecard.Selection{Kind: codecard.KindRefresh, Before: now.AddDate(0, 0, -request.OlderThanDays)}, true
	case codecard.KindRecheck:
		// Each code is checked once: the ones this recheck answered were
		// fetched after it started.
		return codecard.Selection{Kind: codecard.KindRecheck, Before: now}, true
	}
	return codecard.Selection{}, false
}

// startOpenListCardFill starts a card fill, refresh, or recheck of a source's
// indexed codes, or of one folder's subtree, in the background. Each batch of
// codes is read from the index as the fill goes, so a fill sees what the
// index holds then, and stops with set_changed once the source's settings
// change.
func (s *Server) startOpenListCardFill(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	var request openListCardFillRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, errOpenListCardFillRequest)
		return
	}
	selection, valid := request.selection(time.Now())
	if !valid {
		writeError(w, errOpenListCardFillRequest)
		return
	}
	scope := openListScope(source)
	if request.RetryFailed {
		s.writeCardFillStarted(w, r, source, s.codeCards.RetryFailed(source.ID, "", request.CacheCovers))
		return
	}
	_, found, err := s.openListCodeSet(r.Context(), scope, request.Path)
	if err != nil {
		writeError(w, err)
		return
	}
	if !found {
		if request.Path != "" {
			writeError(w, errOpenListIndexDirNotFound)
		} else {
			writeError(w, errOpenListCardFillNoIndex)
		}
		return
	}
	err = s.codeCards.Start(codecard.Job{
		SourceID: source.ID, Path: request.Path, Kind: selection.Kind, CacheCovers: request.CacheCovers,
		Refresh: selection.Kind != codecard.KindFill, Selection: selection,
		Next: func(ctx context.Context, after string, limit int) ([]string, error) {
			set, found, err := s.openListCodeSet(ctx, scope, request.Path)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, codecard.ErrSetChanged
			}
			return codecard.Pick(ctx, s.db, set, selection, after, limit)
		},
	})
	s.writeCardFillStarted(w, r, source, err)
}

// writeCardFillStarted answers a card fill start with the source's state.
func (s *Server) writeCardFillStarted(w http.ResponseWriter, r *http.Request, source remoteSourceForUse, err error) {
	switch {
	case errors.Is(err, codecard.ErrJobActive):
		writeError(w, errOpenListCardFillActive)
	case err != nil:
		writeError(w, err)
	default:
		s.writeOpenListIndexState(w, r.Context(), source, http.StatusAccepted)
	}
}

// stopOpenListCardFill stops a source's card fill. The code being requested
// finishes; every card stored stays.
func (s *Server) stopOpenListCardFill(w http.ResponseWriter, r *http.Request) {
	source, ok := s.openListIndexSource(w, r)
	if !ok {
		return
	}
	s.codeCards.Stop(source.ID)
	s.writeOpenListIndexState(w, r.Context(), source, http.StatusOK)
}
