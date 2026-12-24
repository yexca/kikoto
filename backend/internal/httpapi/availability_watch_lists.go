package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
)

// An OpenList source's index and a DLTree source's mirror are lists Kikoto
// stores. Once one changes, the watch looks its targets up there, so a work
// the source offers is reported without waiting for the next check. That
// lookup asks no source and no metadata provider anything, and starts a run
// only when the list holds a target no source offered.

// availabilityWatchListUpdates are the sources whose list changed while a
// check was active, which looks the targets up in them once it ends.
type availabilityWatchListUpdates struct {
	mu      sync.Mutex
	sources map[int64]bool
}

func (updates *availabilityWatchListUpdates) add(sourceID int64) {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	if updates.sources == nil {
		updates.sources = map[int64]bool{}
	}
	updates.sources[sourceID] = true
}

func (updates *availabilityWatchListUpdates) remove(sourceID int64) {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	delete(updates.sources, sourceID)
}

func (updates *availabilityWatchListUpdates) take() []int64 {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	sources := make([]int64, 0, len(updates.sources))
	for sourceID := range updates.sources {
		sources = append(sources, sourceID)
	}
	updates.sources = nil
	slices.Sort(sources)
	return sources
}

// checkAvailabilityWatchList looks the watch's targets up in a source's list
// that just changed. While a check is active, that check does it as it ends.
func (s *Server) checkAvailabilityWatchList(ctx context.Context, sourceID int64) {
	if s.cfg.IsDemo() {
		return
	}
	// Recorded first, so a check that ends in between takes it up.
	s.watchListUpdates.add(sourceID)
	err := s.enqueueAvailabilityWatchListCheck(ctx, sourceID)
	if errors.Is(err, errAvailabilityWatchRunActive) {
		return
	}
	s.watchListUpdates.remove(sourceID)
	if err != nil && ctx.Err() == nil {
		slog.Warn("availability watch did not check a source's list", "source_id", sourceID, "error", err)
	}
}

// checkUpdatedAvailabilityWatchLists takes up the lists that changed during
// the check that just ended. A check cut short leaves them to the next.
func (s *Server) checkUpdatedAvailabilityWatchLists(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	for _, sourceID := range s.watchListUpdates.take() {
		s.checkAvailabilityWatchList(ctx, sourceID)
	}
}

// enqueueAvailabilityWatchListCheck queues a check, against the source's list
// alone, of the targets that list holds and no source offers. It runs for the
// account that configured the watch, as the subscription refresh's check does.
func (s *Server) enqueueAvailabilityWatchListCheck(ctx context.Context, sourceID int64) error {
	watch, found, err := s.watchPool.Config(ctx)
	if err != nil || !found || (watch.SourceID > 0 && watch.SourceID != sourceID) {
		return err
	}
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !source.Enabled) {
		return nil
	}
	if err != nil {
		return err
	}
	targets, err := s.watchPool.Unsettled(ctx, isRemoteSourceType(source.SourceType))
	if err != nil || len(targets) == 0 {
		return err
	}
	families, err := s.loadWatchedFamilies(ctx)
	if err != nil {
		return err
	}
	codes := []string{}
	for code := range targets {
		codes = append(codes, familyCodesOf(code, families[code])...)
	}
	held, err := s.sourceListHolds(ctx, sourceID, codes)
	if err != nil {
		return err
	}
	targetIDs := []int64{}
	for code, id := range targets {
		if len(heldAvailabilityWatchCodes(familyCodesOf(code, families[code]), held)) > 0 {
			targetIDs = append(targetIDs, id)
		}
	}
	if len(targetIDs) == 0 {
		return nil
	}
	slices.Sort(targetIDs)
	owner, err := s.loadSystemWorkflowTriggerOwner(ctx, watch.UserID, availabilityWatchPermissions)
	if err != nil {
		return err
	}
	_, err = s.enqueueAvailabilityWatchCheck(ctx, availabilityWatchCheckRequest{
		userID: owner.ID, trigger: workflowRunTrigger{Type: "follow_up", Reason: fmt.Sprintf("source_list_updated:%d", sourceID)},
		targetIDs: targetIDs, listSourceID: sourceID,
	})
	return err
}

// sourceListHolds returns which of the codes the list Kikoto stores of a
// source holds. A source without such a list holds none.
func (s *Server) sourceListHolds(ctx context.Context, sourceID int64, codes []string) (map[string]bool, error) {
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	switch source.SourceType {
	case sourceTypeOpenList:
		return s.openListIndex.HeldAmong(ctx, openListScope(source), codes)
	case sourceTypeDLTree:
		return s.dltree.MirroredAmong(ctx, source.ID, codes)
	}
	return map[string]bool{}, nil
}

// heldAvailabilityWatchCodes keeps, in order, the codes a list holds.
func heldAvailabilityWatchCodes(codes []string, held map[string]bool) []string {
	kept := []string{}
	for _, code := range codes {
		if held[code] {
			kept = append(kept, code)
		}
	}
	return kept
}
