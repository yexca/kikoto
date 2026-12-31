package httpapi

import (
	"context"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
)

type remoteCatalogProjector struct {
	languages []string
}

type remoteCatalogWorkProjection struct {
	RemoteID        string
	RemoteCode      string
	Title           string
	ReleaseDate     string
	CoverURL        string
	SourceURL       string
	Circle          string
	CircleRef       *remoteEntityRef
	AgeRating       string
	Rating          *float64
	RatingCount     *int64
	Sales           *int64
	Price           *int64
	Tags            []string
	VoiceActors     []string
	VoiceRefs       []remoteEntityRef
	DurationSeconds *int64
}

// remoteCatalogProjector projects source's works for storage. Sources may have
// different fallback languages, so each needs its own projector.
func (s *Server) remoteCatalogProjector(ctx context.Context, source remoteSourceForUse) remoteCatalogProjector {
	return newRemoteCatalogProjectorWithLanguages(s.instanceRemoteSourceLanguages(ctx, source))
}

func newRemoteCatalogProjectorWithLanguages(languages []string) remoteCatalogProjector {
	ordered := make([]string, 0, len(languages))
	seen := map[string]bool{}
	for _, raw := range languages {
		language := dlsite.NormalizeMetadataLanguage(raw)
		if language == "" {
			language = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-"))
		}
		if language == "" || seen[language] {
			continue
		}
		seen[language] = true
		ordered = append(ordered, language)
	}
	if len(ordered) == 0 {
		ordered = []string{defaultDLsiteMetadataLanguage}
	}
	return remoteCatalogProjector{languages: ordered}
}

// remoteWorkMetadataPresentation presents a remote work in its default
// language alone. A source gives one title for every language, and tag names
// follow the viewer's languages, so another language would show nothing else.
func remoteWorkMetadataPresentation(work kikoeru.Work, languages []string) workMetadataPresentation {
	originLanguage := remoteWorkOriginLanguage(work)
	described := map[string]bool{}
	if originLanguage != "" {
		described[originLanguage] = true
	}
	for _, tag := range work.Tags {
		for language, localized := range tag.I18n {
			language = normalizeRemotePresentationLanguage(language)
			if language != "" && strings.TrimSpace(localized.Name) != "" {
				described[language] = true
			}
		}
	}
	// languages ends with the source's fallback language: the default is the
	// first preferred language the work describes, otherwise the fallback.
	requested := ""
	for _, language := range languages {
		if language = normalizeRemotePresentationLanguage(language); language != "" && language != "origin" {
			requested = language
			if described[language] {
				break
			}
		}
	}
	if requested == "" || requested == "origin" {
		requested = normalizeRemotePresentationLanguage(defaultRemoteRequestLanguage)
	}
	title := firstNonBlankTrimmed(strings.TrimSpace(work.Title), strings.TrimSpace(work.Name), normalizedRemoteWorkCode(work))
	return workMetadataPresentation{
		DefaultVariantKey: requested,
		Variants: []workMetadataVariant{{
			Key: requested, Language: requested, Title: title, Tags: cleanProjectedTags(remoteTagNames(work.Tags, languages)),
			Origin: requested == originLanguage,
		}},
	}
}

// remoteTagNames names a remote work's tags in the first of languages each tag
// describes, otherwise by its own name.
func remoteTagNames(tags []kikoeru.Tag, languages []string) []string {
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		if name := remoteTagNameForLanguages(tag, languages); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func remoteTagNameForLanguages(tag kikoeru.Tag, languages []string) string {
	for _, language := range languages {
		normalizedLanguage := normalizeRemotePresentationLanguage(language)
		if localized, ok := tag.I18n[language]; ok && strings.TrimSpace(localized.Name) != "" {
			return strings.TrimSpace(localized.Name)
		}
		for candidate, localized := range tag.I18n {
			if normalizeRemotePresentationLanguage(candidate) == normalizedLanguage && strings.TrimSpace(localized.Name) != "" {
				return strings.TrimSpace(localized.Name)
			}
		}
	}
	return strings.TrimSpace(tag.Name)
}

func remoteWorkOriginLanguage(work kikoeru.Work) string {
	for _, edition := range normalizedRemoteLanguageEditions(work) {
		if !edition.Origin {
			continue
		}
		if language := normalizeRemotePresentationLanguage(edition.Language); language != "" {
			return language
		}
	}
	return ""
}

func normalizeRemotePresentationLanguage(value string) string {
	value = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "_", "-"))
	if normalized := dlsite.NormalizeMetadataLanguage(value); normalized != "" {
		return normalized
	}
	return value
}

func (projector remoteCatalogProjector) project(sourceID int64, work kikoeru.Work) remoteCatalogWorkProjection {
	voiceActors := make([]string, 0, len(work.VAs))
	voiceRefs := make([]remoteEntityRef, 0, len(work.VAs))
	for _, voiceActor := range work.VAs {
		name := strings.TrimSpace(voiceActor.Name)
		if name == "" {
			continue
		}
		voiceActors = append(voiceActors, name)
		voiceRefs = append(voiceRefs, remoteEntityRef{
			SourceID: sourceID, ExternalID: strings.TrimSpace(voiceActor.ID), Name: name,
		})
	}

	circle := ""
	var circleRef *remoteEntityRef
	if work.Circle != nil {
		circle = strings.TrimSpace(work.Circle.Name)
		if work.Circle.ID > 0 {
			circleRef = &remoteEntityRef{
				SourceID: sourceID, ExternalID: strconv.FormatInt(work.Circle.ID, 10), Name: circle,
			}
		}
	}

	var duration *int64
	if work.Duration != nil && *work.Duration > 0 {
		value := int64(*work.Duration)
		duration = &value
	}

	return remoteCatalogWorkProjection{
		RemoteID:        strconv.FormatInt(work.ID, 10),
		RemoteCode:      normalizedRemoteWorkCode(work),
		Title:           firstNonBlankTrimmed(work.Title, work.Name),
		ReleaseDate:     work.Release,
		CoverURL:        firstNonBlankTrimmed(work.MainCoverURL, work.SamCoverURL, work.ThumbnailCoverURL),
		SourceURL:       strings.TrimSpace(work.SourceURL),
		Circle:          circle,
		CircleRef:       circleRef,
		AgeRating:       strings.TrimSpace(work.AgeCategoryString),
		Rating:          work.RateAverage2DP,
		RatingCount:     work.ReviewCount,
		Sales:           work.DLCount,
		Price:           work.Price,
		Tags:            remoteTagNames(work.Tags, projector.languages),
		VoiceActors:     voiceActors,
		VoiceRefs:       voiceRefs,
		DurationSeconds: duration,
	}
}
