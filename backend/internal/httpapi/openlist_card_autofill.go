package httpapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// An OpenList source that turns on autoFillCards fills, after each index run,
// the cards of the codes that run found new to its index: every run counts,
// whether a start resumed it, an administrator asked for it, or a source
// change started it. Of those codes it asks only for the ones no card and no
// described work covers, as a fill does, on the same job lane (see
// codecard.Filler.Add): one request at a time, the pages first, the same
// pause after a rate limit. It never asks for the codes the index held
// before, never refreshes or rechecks a card, and a restart forgets it; what
// it left is what an administrator's fill asks for. Turning it off, or a
// change of address, username, or root, which drops the index, stops it
// (see stopOpenListAutoFill).

// autoFillOpenListCards hands the codes an index run found new to the
// source's automatic card fill, when the source turns it on and the run read
// the index the source's settings still name.
func (s *Server) autoFillOpenListCards(ctx context.Context, scope openlist.Scope, codes []string) {
	if _, ok := s.openListAutoFillSource(ctx, scope); !ok {
		return
	}
	keep := s.openListAutoFillKeep(scope)
	kept := make([]string, 0, len(codes))
	for start := 0; start < len(codes); start += openListAutoFillBatch {
		batch, err := keep(ctx, codes[start:min(start+openListAutoFillBatch, len(codes))])
		if err != nil {
			if !errors.Is(err, codecard.ErrSetChanged) {
				slog.Warn("openlist automatic card fill could not read its codes", "source_id", scope.SourceID, "error", err)
			}
			return
		}
		kept = append(kept, batch...)
	}
	if len(kept) == 0 {
		return
	}
	// A save that turns the fill off, or changes the index, stops it while it
	// holds this lock, so a fill is never added after that stop.
	s.remoteSourceConfigMu.RLock()
	defer s.remoteSourceConfigMu.RUnlock()
	source, ok := s.openListAutoFillSource(ctx, scope)
	if !ok {
		return
	}
	err := s.codeCards.Add(codecard.Job{SourceID: source.ID, CacheCovers: source.Config.AutoFillCovers, Keep: keep}, kept)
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

// openListAutoFillBatch bounds the codes one check of what still needs a card
// reads.
const openListAutoFillBatch = 100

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
