package httpapi

import (
	"context"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/watchpool"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// availabilityWatchScope is which sources one check asks.
type availabilityWatchScope struct {
	// sourceID is the one source the check asks, or 0 for any.
	sourceID int64
	// remote and index report whether the scope has an enabled source with a
	// remote API, and one that only lists which codes its server has.
	remote bool
	index  bool
	// healthy holds the sources with a remote API that answered their probe.
	healthy map[int64]bool
	// down reports whether an enabled source with a remote API did not. It is
	// not asked about any work, so it leaves the question open.
	down bool
	// unhealthy is why the sources that did not answer it failed.
	unhealthy workflow.FailureCode
	// held limits the codes asked to those the source holds, for a check of
	// one source's stored list; nil asks every code.
	held func(ctx context.Context, codes []string) (map[string]bool, error)
}

// availabilityWatchOffer is the source and the family edition that make a
// target available.
type availabilityWatchOffer struct {
	sourceID int64
	code     string
}

// availabilityWatchUnanswered is why the sources gave no answer about a
// target: what the run records, what the target shows, and the failure code
// behind it, empty when it is not known.
type availabilityWatchUnanswered struct {
	failure string
	message string
	cause   workflow.FailureCode
}

func (unanswered availabilityWatchUnanswered) because(cause workflow.FailureCode) *availabilityWatchUnanswered {
	unanswered.cause = cause
	return &unanswered
}

// What a target's last_error can hold.
const (
	watchErrorSourceUnavailable = "Remote source is unavailable"
	watchErrorCheckFailed       = "Availability check failed"
	watchErrorIndexIncomplete   = "Source index is incomplete"
	watchErrorTrackFailed       = "Track failed"
	watchErrorFetchNotQueued    = "Fetch could not be queued"
)

// availabilityWatchErrorCodes names each stored error for the app to word in
// its language. The table keeps the text, so targets recorded before the
// codes have one too.
var availabilityWatchErrorCodes = map[string]string{
	watchErrorSourceUnavailable: "source_unavailable",
	watchErrorCheckFailed:       "check_failed",
	watchErrorIndexIncomplete:   "index_incomplete",
	watchErrorTrackFailed:       "track_failed",
	watchErrorFetchNotQueued:    "fetch_not_queued",
}

var (
	availabilityWatchNoHealthySource = availabilityWatchUnanswered{failure: "no healthy remote source", message: watchErrorSourceUnavailable}
	availabilityWatchSourceDown      = availabilityWatchUnanswered{failure: "a remote source is unavailable", message: watchErrorSourceUnavailable}
	availabilityWatchCheckFailed     = availabilityWatchUnanswered{failure: "availability check failed", message: watchErrorCheckFailed}
	availabilityWatchIndexIncomplete = availabilityWatchUnanswered{failure: "source index is incomplete", message: watchErrorIndexIncomplete}
)

func (s *Server) availabilityWatchScope(ctx context.Context, payload availabilityWatchJobPayload) (availabilityWatchScope, error) {
	scope := availabilityWatchScope{sourceID: payload.SourceID}
	records, err := filesource.List(ctx, s.db, filesource.AllSources)
	if err != nil {
		return scope, err
	}
	remoteIDs := []int64{}
	for _, record := range records {
		if !record.Enabled || (payload.SourceID > 0 && record.ID != payload.SourceID) {
			continue
		}
		if isRemoteSourceType(record.SourceType) {
			remoteIDs = append(remoteIDs, record.ID)
		}
		scope.index = scope.index || record.SourceType == sourceTypeDLTree
	}
	scope.remote = len(remoteIDs) > 0
	if payload.ListOnly {
		// The source's list answers, so the source is not asked for its health.
		scope.healthy = map[int64]bool{payload.SourceID: true}
		scope.held = func(ctx context.Context, codes []string) (map[string]bool, error) {
			return s.sourceListHolds(ctx, payload.SourceID, codes)
		}
		return scope, nil
	}
	scope.healthy, scope.unhealthy, err = s.probeRemoteSourcesForAvailability(ctx, payload.SourceID)
	scope.down = slices.ContainsFunc(remoteIDs, func(id int64) bool { return !scope.healthy[id] })
	return scope, err
}

// executeAvailabilityWatchTarget checks a target that needs one and records
// what the sources offer; it never tracks or fetches.
func (s *Server) executeAvailabilityWatchTarget(
	ctx context.Context,
	job workflowJobRecord,
	snapshot availabilityWatchTargetSnapshot,
	scope availabilityWatchScope,
	execution *availabilityWatchExecution,
) error {
	target, err := s.watchPool.Target(ctx, snapshot.ID)
	if err != nil {
		s.failJobAsOrLog(ctx, job, err, "Availability Watch target state could not be loaded")
		return err
	}
	if !target.Active || target.Revision != snapshot.Revision {
		return nil
	}
	code := strings.ToUpper(strings.TrimSpace(snapshot.WorkCode))
	if target.NeedsCheck {
		ready, err := s.checkAvailabilityWatchTarget(ctx, job, snapshot.ID, code, scope, target, execution)
		if err != nil || !ready {
			return err
		}
	} else if target.State != "ready" {
		return nil
	}
	execution.recordReady(code)
	return nil
}

// checkAvailabilityWatchTarget asks the sources about a target and reports
// whether one offers it.
func (s *Server) checkAvailabilityWatchTarget(
	ctx context.Context,
	job workflowJobRecord,
	targetID int64,
	code string,
	scope availabilityWatchScope,
	target watchpool.Target,
	execution *availabilityWatchExecution,
) (bool, error) {
	result := &execution.result
	result.Checked++
	if !execution.listOnly {
		if err := s.refreshAvailabilityWatchFamilyMetadata(ctx, execution.syncer, targetID, code, &execution.metadata); err != nil {
			if ctx.Err() == nil {
				s.failJobAsOrLog(ctx, job, err, "Availability Watch family metadata state could not be saved")
			}
			return false, err
		}
	}
	familyCodes, err := s.availabilityWatchFamilyCodes(ctx, code)
	if err != nil {
		s.failJobAsOrLog(ctx, job, err, "Availability Watch family could not be loaded")
		return false, err
	}
	offer, unanswered, err := s.findAvailabilityWatchOffer(ctx, scope, familyCodes)
	if err != nil {
		if ctx.Err() == nil {
			s.failJobAsOrLog(ctx, job, err, "Availability Watch source lists could not be read")
		}
		return false, err
	}
	switch {
	case offer != nil:
	case execution.listOnly:
		// One source's list settles what it holds and says nothing about the
		// other sources.
		return false, nil
	case unanswered != nil:
		result.Failures = append(result.Failures, code+": "+unanswered.failure)
		execution.causes.Add(unanswered.cause)
		logWorkflowWriteError(ctx, "record Availability Watch target error", job, s.watchPool.RecordTargetError(ctx, targetID, target.Revision, unanswered.message))
		return false, nil
	default:
		if err := s.watchPool.RecordTargetNotFound(ctx, targetID, target.Revision); err != nil {
			s.failJobAsOrLog(ctx, job, err, "Availability Watch result could not be saved")
			return false, err
		}
		return false, nil
	}
	epoch := target.Epoch
	if target.LastStatus != "available" {
		epoch++
		result.NewlyAvailableCodes = append(result.NewlyAvailableCodes, code)
	}
	if err := s.watchPool.RecordTargetAvailable(ctx, targetID, target.Revision, offer.sourceID, offer.code, epoch); err != nil {
		s.failJobAsOrLog(ctx, job, err, "Availability Watch result could not be saved")
		return false, err
	}
	return true, nil
}

// findAvailabilityWatchOffer asks the sources in scope about the editions of a
// family, the watched code first. A source that holds the work's files comes
// before one that only lists its code. Without an offer, unanswered says why
// the sources do not settle that nobody has the work, and is nil when they do:
// one failed answer, or one source that is down, leaves the question open.
func (s *Server) findAvailabilityWatchOffer(ctx context.Context, scope availabilityWatchScope, codes []string) (*availabilityWatchOffer, *availabilityWatchUnanswered, error) {
	if scope.held != nil {
		held, err := scope.held(ctx, codes)
		if err != nil {
			return nil, nil, err
		}
		codes = heldAvailabilityWatchCodes(codes, held)
	}
	var unanswered *availabilityWatchUnanswered
	switch {
	case !scope.remote && !scope.index, scope.remote && len(scope.healthy) == 0:
		unanswered = availabilityWatchNoHealthySource.because(scope.unhealthy)
	case scope.remote:
		for _, code := range codes {
			response, err := s.checkWorkSourceAvailabilityForSourcesWithHealth(ctx, code, scope.sourceID, scope.healthy, "availability_watch", "workflow_run")
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, nil, ctxErr
			}
			if err != nil {
				unanswered = availabilityWatchCheckFailed.because(runfailure.Classify(err))
				break
			}
			if hit := firstAvailableSource(response); hit != nil {
				return &availabilityWatchOffer{sourceID: hit.SourceID, code: code}, nil, nil
			}
			if unanswered == nil {
				unanswered = unansweredAvailability(response)
			}
		}
		if unanswered == nil && scope.down {
			unanswered = availabilityWatchSourceDown.because(scope.unhealthy)
		}
	}
	if scope.index {
		offer, err := s.listedAvailabilityWatchOffer(ctx, scope.sourceID, codes)
		if err != nil || offer != nil {
			return offer, nil, err
		}
	}
	return nil, unanswered, nil
}

// listedAvailabilityWatchOffer finds the first of the codes a DLTree source's
// mirror lists, from the first source by priority that lists it.
func (s *Server) listedAvailabilityWatchOffer(ctx context.Context, sourceID int64, codes []string) (*availabilityWatchOffer, error) {
	listings, err := s.dltree.Listed(ctx, codes)
	if err != nil {
		return nil, err
	}
	for _, code := range codes {
		for _, listing := range listings {
			if listing.Code == code && (sourceID <= 0 || listing.SourceID == sourceID) {
				return &availabilityWatchOffer{sourceID: listing.SourceID, code: code}, nil
			}
		}
	}
	return nil, nil
}

func firstAvailableSource(response sourceAvailabilityResponse) *sourceAvailabilitySummary {
	for index := range response.Sources {
		if response.Sources[index].Status == "available" {
			return &response.Sources[index]
		}
	}
	return nil
}

// unansweredAvailability is why a source did not answer a check, or nil when
// every source did.
func unansweredAvailability(response sourceAvailabilityResponse) *availabilityWatchUnanswered {
	var unanswered *availabilityWatchUnanswered
	for index := range response.Sources {
		if response.Sources[index].Status != "error" {
			continue
		}
		if !response.Sources[index].indexIncomplete {
			return availabilityWatchCheckFailed.because(availabilityFailure(response.Sources))
		}
		unanswered = &availabilityWatchIndexIncomplete
	}
	return unanswered
}

func (execution *availabilityWatchExecution) recordReady(code string) {
	if execution.readySeen[code] {
		return
	}
	execution.readySeen[code] = true
	execution.result.ReadyCodes = append(execution.result.ReadyCodes, code)
}
