package httpapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// An OpenList source that turns on autoFillCards fills the cards of the codes
// its index runs found new since it turned the fill on: the codes an index run
// marks added (see openlist.Store.AddedCodes), which turning the fill on
// clears (see openlist.ClearAdded). The fill starts after each run of the
// complete index, whether a start resumed it, an administrator asked for it,
// or a source change started it, and once after the server starts, so a fill
// a restart dropped picks up what it left. Of those codes it asks only for the
// ones no card and no described work covers, as a fill does, on the same job
// lane (see codecard.Filler.Add): one request at a time, the pages first, the
// same pause while DLsite limits, refuses, or cannot be reached. It never asks for the codes the index held
// before the fill was turned on, and never refreshes or rechecks a card.
// Turning it off, or a change of address, username, or root, which drops the
// index, stops it (see stopOpenListAutoFill).

// autoFillOpenListCards hands the codes the source's index marked added that
// still need a card to the source's automatic card fill, when the source
// turns it on and its index is the one the source's settings still name.
func (s *Server) autoFillOpenListCards(ctx context.Context, scope openlist.Scope) {
	// A save that turns the fill off or on, or changes the index, stops the
	// fill or clears the marks while it holds this lock, so a fill never
	// reads marks or is added across that save.
	s.remoteSourceConfigMu.RLock()
	defer s.remoteSourceConfigMu.RUnlock()
	source, ok := s.openListAutoFillSource(ctx, scope)
	if !ok {
		return
	}
	kept, err := s.openListAddedWithoutCard(ctx, scope)
	if err != nil {
		if !errors.Is(err, codecard.ErrSetChanged) {
			slog.Warn("openlist automatic card fill could not read its codes", "source_id", scope.SourceID, "error", err)
		}
		return
	}
	if len(kept) == 0 {
		return
	}
	err = s.codeCards.Add(codecard.Job{SourceID: source.ID, CacheCovers: source.Config.AutoFillCovers, Keep: s.openListAutoFillKeep(scope)}, kept)
	if err != nil {
		slog.Warn("openlist automatic card fill did not start", "source_id", source.ID, "error", err)
	}
}

// openListAutoFillSource reads the source an index run read under scope,
// and reports whether it fills cards on its own and still names that index.
func (s *Server) openListAutoFillSource(ctx context.Context, scope openlist.Scope) (remoteSourceForUse, bool) {
	source, err := s.loadRemoteSourceForUse(ctx, scope.SourceID)
	if err != nil {
		return remoteSourceForUse{}, false
	}
	ok := source.SourceType == sourceTypeOpenList && source.Config.AutoFillCards && openListScope(source).Key == scope.Key
	return source, ok
}

// openListAutoFillBatch bounds the codes one read of what still needs a card
// returns.
const openListAutoFillBatch = 100

// openListAddedWithoutCard reads, by code, the codes the source's index
// marked added that no card and no described work covers, or
// codecard.ErrSetChanged while the index follows other settings.
func (s *Server) openListAddedWithoutCard(ctx context.Context, scope openlist.Scope) ([]string, error) {
	query, args, found, err := s.openListIndex.AddedCodes(ctx, scope)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, codecard.ErrSetChanged
	}
	set := codecard.CodeSet{Query: query, Args: args}
	codes := []string{}
	for after := ""; ; {
		batch, err := codecard.Pick(ctx, s.db, set, codecard.Selection{Kind: codecard.KindFill}, after, openListAutoFillBatch)
		if err != nil {
			return nil, err
		}
		codes = append(codes, batch...)
		if len(batch) < openListAutoFillBatch {
			return codes, nil
		}
		after = batch[len(batch)-1]
	}
}

// openListAutoFillKeep returns, of some codes, those the source's index
// still holds that no card and no described work covers, or
// codecard.ErrSetChanged once the index follows other settings.
func (s *Server) openListAutoFillKeep(scope openlist.Scope) func(context.Context, []string) ([]string, error) {
	return func(ctx context.Context, codes []string) ([]string, error) {
		if len(codes) == 0 {
			return nil, nil
		}
		query, args, found, err := s.openListIndex.CodesAmong(ctx, scope, codes)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, codecard.ErrSetChanged
		}
		return codecard.Pick(ctx, s.db, codecard.CodeSet{Query: query, Args: args}, codecard.Selection{Kind: codecard.KindFill}, "", len(codes))
	}
}

// stopOpenListAutoFill stops what a saved OpenList source's card fill no
// longer reads: every fill of a source whose index was dropped, and the
// automatic fill of a source that turned it off. The caller holds
// remoteSourceConfigMu.
func (s *Server) stopOpenListAutoFill(sourceID int64, wasAuto, auto bool, indexChange openlist.Change) {
	switch {
	case indexChange == openlist.ChangeScope:
		s.codeCards.StopFor(sourceID, codecard.StopSetChanged)
	case wasAuto && !auto:
		s.codeCards.StopAuto(sourceID, codecard.StopAutoOff)
	}
}
