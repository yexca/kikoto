package httpapi

import (
	"context"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/metadatatitles"
)

// loadPlaybackQueueWorks loads the work information the player shows, the
// same title, cover, circle, and voice actors as loadWorkDetail, for several
// works in a fixed number of queries. A work that does not exist has no entry.
func (s *Server) loadPlaybackQueueWorks(ctx context.Context, workIDs []int64) (map[int64]playbackQueueWork, error) {
	stored, err := s.libraryStore.LoadPlaybackWorks(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	overridden := make([]int64, 0, 2*len(stored))
	for workID, work := range stored {
		// An edition without its own cover borrows the canonical work's.
		overridden = append(overridden, workID, work.CanonicalWorkID)
	}
	overrideRows, err := s.libraryStore.LoadManualOverrides(ctx, overridden)
	if err != nil {
		return nil, err
	}
	titleInputs, err := s.loadWorkTitleInputs(ctx, workIDs, true)
	if err != nil {
		return nil, err
	}
	languages := s.viewerMetadataLanguages(ctx)
	works := make(map[int64]playbackQueueWork, len(stored))
	for workID, work := range stored {
		overrides := s.manualOverridesFromRows(overrideRows[workID])
		canonicalOverrides := workManualOverrides{}
		if work.CanonicalWorkID != workID {
			canonicalOverrides = s.manualOverridesFromRows(overrideRows[work.CanonicalWorkID])
		}
		metadata := dlsiteCardMetadata(work.CardSummary, work.Snapshot)
		presented := playbackQueueWork{
			ID:          workID,
			PrimaryCode: work.PrimaryCode,
			Title:       workDetailTitle(titleInputs[workID], languages),
			CoverURL: firstNonBlankTrimmed(
				s.presentedCoverURL(work.PrimaryCode, overrides),
				s.presentedCoverURL(work.CanonicalCode, canonicalOverrides),
			),
			Circle:      metadata.Circle,
			VoiceActors: metadata.VoiceActors,
		}
		if name, _ := parsePartyLink(work.PartyLink); name != "" {
			presented.Circle = name
		}
		if overrides.Circle != nil {
			presented.Circle = overrides.Circle.Name
		}
		if len(overrides.VoiceActors) > 0 {
			presented.VoiceActors = manualPeopleNames(overrides.VoiceActors)
		}
		works[workID] = presented
	}
	return works, nil
}

func (s *Server) manualOverridesFromRows(rows []library.ManualOverrideRow) workManualOverrides {
	overrides := workManualOverrides{}
	for _, row := range rows {
		s.applyManualOverrideRow(&overrides, manualOverrideRow(row))
	}
	return overrides
}

func (s *Server) presentedCoverURL(primaryCode string, overrides workManualOverrides) string {
	if overrides.Cover != nil {
		return overrides.Cover.URL
	}
	return s.providerCoverURL(primaryCode)
}

// workDetailTitle is the title loadWorkDetail shows, chosen from the title
// inputs alone. Work detail shows the title of the metadata variant that
// loadWorkMetadataPresentation makes the default, which usually is, but need
// not be, the one title selection picks: a family whose original edition was
// never synced shows a translation it does have rather than the stored title.
func workDetailTitle(input workTitleInputs, priorities []string) string {
	selected := metadatatitles.Select(input.Variants, input.Manual, priorities, input.Fallback)
	if selected.Source == "llm" {
		return selected.Title
	}
	machine := machineTitleVariants(input)
	for _, variant := range machine {
		if variant.Language == selected.Language {
			return variant.Title
		}
	}
	editions := editionTitleVariants(input)
	if len(editions) == 0 {
		return selected.Title
	}
	for _, edition := range editions {
		if edition.MetadataCode == selected.Code && (edition.Language == selected.Language || selected.Language == "") {
			return edition.Title
		}
	}
	if hasManualLanguage(input, selected.Language) {
		return selected.Title
	}
	for _, language := range dlsite.NormalizeMetadataPriority(priorities) {
		for _, edition := range editions {
			// Remote titles are not editions the priority selects.
			if edition.PresentationOnly {
				continue
			}
			if edition.Language == language || edition.Origin && language == dlsite.OriginMetadataLanguage {
				return edition.Title
			}
		}
	}
	variants := append(editions, machine...)
	orderWorkMetadataVariants(variants, priorities)
	return variants[0].Title
}

// editionTitleVariants are the titles of the family's synced editions, or the
// titles a remote source declares by language.
func editionTitleVariants(input workTitleInputs) []workMetadataVariant {
	variants := []workMetadataVariant{}
	declared := false
	for _, variant := range input.Variants {
		remote := variant.RemoteSource != ""
		if variant.LLM || variant.ManualDescription || !remote && strings.TrimSpace(variant.Title) == "" {
			continue
		}
		declared = declared || !remote || variant.Language != ""
		variants = append(variants, workMetadataVariant{
			MetadataCode: variant.Code, Key: variant.Code, PresentationOnly: remote, Language: variant.Language,
			Title: metadatatitles.ForEdition(variant, input.Manual).Title, Origin: variant.Origin,
		})
	}
	if !declared {
		return nil
	}
	return variants
}

// machineTitleVariants are the languages an accepted machine translation
// presents.
func machineTitleVariants(input workTitleInputs) []workMetadataVariant {
	variants := []workMetadataVariant{}
	for _, language := range dlsite.SupportedMetadataLanguages {
		choice, _ := metadatatitles.ForLanguage(input.Variants, input.Manual, language, input.Fallback)
		if choice.Source == "llm" || choice.DescriptionSource == "llm" {
			variants = append(variants, workMetadataVariant{Key: "llm:" + language, Language: language, Title: choice.Title})
		}
	}
	return variants
}

// hasManualLanguage reports a manual title or description saved for a
// language, which makes the language a choice of its own.
func hasManualLanguage(input workTitleInputs, language string) bool {
	if language == "" {
		return false
	}
	return strings.TrimSpace(input.Manual[language]) != "" || slices.ContainsFunc(input.Variants, func(variant metadatatitles.Variant) bool {
		return variant.ManualDescription && variant.Language == language
	})
}
