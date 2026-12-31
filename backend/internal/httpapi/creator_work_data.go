package httpapi

import (
	"context"
	"strings"

	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/metasync"
)

// Circle and voice actor pages build their works from different rows but show
// the same facts about each. Those facts are read here once for all the rows
// of a page, so a page runs the same statements however many editions its
// works have.

// creatorWorkRef is the work one row of a page shows. WorkID is 0 for a work
// that is only in a catalog.
type creatorWorkRef struct {
	WorkID int64
	Code   string
}

type creatorWorkData struct {
	tags      map[int64]projectedWorkTags
	credits   map[int64][]voiceCredit
	progress  map[int64]workProgressSummary
	overrides map[int64]workManualOverrides
	// families, sources, and covers are keyed by the uppercase code.
	families map[string]library.WorkFamily
	sources  map[string]library.FamilySources
	covers   map[string]string
}

func (s *Server) loadCreatorWorkData(ctx context.Context, userID int64, refs []creatorWorkRef) (creatorWorkData, error) {
	workIDs, codes := make([]int64, 0, len(refs)), make([]string, 0, len(refs))
	for _, ref := range refs {
		workIDs, codes = append(workIDs, ref.WorkID), append(codes, ref.Code)
	}
	var data creatorWorkData
	var err error
	if data.tags, err = s.loadProjectedWorkTags(ctx, workIDs); err != nil {
		return creatorWorkData{}, err
	}
	if data.credits, err = s.loadWorkVoiceCredits(ctx, workIDs); err != nil {
		return creatorWorkData{}, err
	}
	if data.progress, err = s.loadWorkProgressSummaries(ctx, userID, workIDs); err != nil {
		return creatorWorkData{}, err
	}
	if data.overrides, err = s.loadWorksManualOverrides(ctx, workIDs); err != nil {
		return creatorWorkData{}, err
	}
	if data.families, err = s.libraryStore.LoadWorkFamilies(ctx, codes); err != nil {
		return creatorWorkData{}, err
	}
	if data.sources, err = s.libraryStore.LoadFamilySources(ctx, data.families); err != nil {
		return creatorWorkData{}, err
	}
	if data.covers, err = s.loadCoverURLs(ctx, codes); err != nil {
		return creatorWorkData{}, err
	}
	return data, nil
}

func (data creatorWorkData) source(code string) library.FamilySources {
	return data.sources[strings.ToUpper(code)]
}

func (data creatorWorkData) cover(code string) string {
	return data.covers[strings.ToUpper(strings.TrimSpace(code))]
}

// demoEligibleRefs reports which rows Demo may show; outside Demo it returns
// nil, which shows every row.
func (s *Server) demoEligibleRefs(ctx context.Context, refs []creatorWorkRef) (map[int64]bool, error) {
	if !s.cfg.IsDemo() {
		return nil, nil
	}
	workIDs := make([]int64, 0, len(refs))
	for _, ref := range refs {
		workIDs = append(workIDs, ref.WorkID)
	}
	return s.libraryStore.LoadDemoEligibleWorks(ctx, workIDs)
}

// projectedWorkTags are a work's shared tags named for the viewer. Projected
// tags replace the snapshot's own; see presentProjectedTags.
type projectedWorkTags struct {
	Names     []string
	Projected bool
}

// loadProjectedWorkTags returns the shared tags of each work's family named
// for the viewer. The canonical work row is normally kept in sync by the
// projection writer, but catalog and voice pages can arrive through a
// non-canonical edition and therefore read the fixed tag source edition
// directly as well.
func (s *Server) loadProjectedWorkTags(ctx context.Context, workIDs []int64) (map[int64]projectedWorkTags, error) {
	result := make(map[int64]projectedWorkTags, len(workIDs))
	if len(workIDs) == 0 {
		return result, nil
	}
	tagLanguages := s.viewerTagLanguages(ctx)
	sources, err := metasync.SelectDLsiteTagSourceVariants(ctx, s.db, workIDs)
	if err != nil {
		return nil, err
	}
	editions, linkedIDs := []metadatatags.EditionTags{}, []int64{}
	seen := map[int64]bool{}
	for _, workID := range workIDs {
		if workID <= 0 || seen[workID] {
			continue
		}
		seen[workID] = true
		source, ok := sources[workID]
		if !ok {
			linkedIDs = append(linkedIDs, workID)
			continue
		}
		legacy, err := editionTagNames(source)
		if err != nil {
			return nil, err
		}
		editions = append(editions, metadatatags.EditionTags{WorkID: workID, SourceID: source.WorkID, Legacy: legacy})
	}
	presented, err := metadatatags.PresentEditions(ctx, s.db, editions, tagLanguages)
	if err != nil {
		return nil, err
	}
	for index, edition := range editions {
		result[edition.WorkID] = projectedWorkTags{Names: cleanProjectedTags(presented[index]), Projected: true}
	}
	linked, err := metadatatags.LinkedNames(ctx, s.db, linkedIDs, tagLanguages)
	if err != nil {
		return nil, err
	}
	projected, err := metadatatags.ProjectedWorks(ctx, s.db, linkedIDs)
	if err != nil {
		return nil, err
	}
	for _, workID := range linkedIDs {
		if names := linked[workID]; projected[workID] || len(names) > 0 {
			result[workID] = projectedWorkTags{Names: cleanProjectedTags(names), Projected: projected[workID]}
		}
	}
	return result, nil
}

func (s *Server) loadWorkVoiceCredits(ctx context.Context, workIDs []int64) (map[int64][]voiceCredit, error) {
	stored, err := s.libraryStore.LoadVoiceCredits(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	// A work without credits has an empty list, which encodes as [].
	result := make(map[int64][]voiceCredit, len(workIDs))
	for _, workID := range workIDs {
		credits := make([]voiceCredit, 0, len(stored[workID]))
		for _, credit := range stored[workID] {
			credits = append(credits, voiceCredit{PersonID: credit.PersonID, DisplayName: credit.DisplayName})
		}
		result[workID] = credits
	}
	return result, nil
}

// loadWorksManualOverrides is loadWorkManualOverrides for many works. A work
// without manual metadata has no entry.
func (s *Server) loadWorksManualOverrides(ctx context.Context, workIDs []int64) (map[int64]workManualOverrides, error) {
	stored, err := s.libraryStore.LoadManualOverrides(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]workManualOverrides, len(stored))
	for workID, rows := range stored {
		overrides := workManualOverrides{}
		for _, row := range rows {
			s.applyManualOverrideRow(&overrides, manualOverrideRow(row))
		}
		result[workID] = overrides
	}
	return result, nil
}

func (s *Server) loadWorkProgressSummaries(ctx context.Context, userID int64, workIDs []int64) (map[int64]workProgressSummary, error) {
	stored, err := s.libraryStore.LoadPlaybackCursors(ctx, userID, workIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]workProgressSummary, len(stored))
	for workID, item := range stored {
		result[workID] = workProgressSummary(item)
	}
	return result, nil
}
