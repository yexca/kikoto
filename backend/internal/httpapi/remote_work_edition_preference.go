package httpapi

import (
	"sort"
	"strings"

	"github.com/yexca/kikoto/backend/internal/dlsite"
)

// remoteEditionPreference decides which folded edition a card presents: the
// edition the query names, then the viewer's metadata languages in order,
// then the family's canonical code. Ties keep the earlier upstream entry.
type remoteEditionPreference struct {
	codes     []string
	languages []string
}

func (preference remoteEditionPreference) rank(work remoteWorkSummary) [3]int {
	edition := presentedRemoteWorkEdition(work)
	focus := 1
	for _, code := range preference.codes {
		if edition.RemoteCode != "" && strings.EqualFold(strings.TrimSpace(code), edition.RemoteCode) {
			focus = 0
			break
		}
	}
	language := len(preference.languages)
	for index, token := range preference.languages {
		if remoteEditionHasLanguage(edition, token) {
			language = index
			break
		}
	}
	canonical := 1
	if edition.RemoteCode != "" && strings.EqualFold(edition.RemoteCode, work.PrimaryCode) {
		canonical = 0
	}
	return [3]int{focus, language, canonical}
}

func (preference remoteEditionPreference) prefers(candidate, current remoteWorkSummary) bool {
	left, right := preference.rank(candidate), preference.rank(current)
	for index := range left {
		if left[index] != right[index] {
			return left[index] < right[index]
		}
	}
	return false
}

func remoteEditionHasLanguage(edition remoteWorkEdition, token string) bool {
	token = strings.TrimSpace(token)
	if token == dlsite.OriginMetadataLanguage {
		return edition.Origin
	}
	normalized := dlsite.NormalizeMetadataLanguage(token)
	return normalized != "" && normalized == edition.Language
}

// presentedRemoteWorkEdition is the folded edition whose title, cover, and
// actions a card shows.
func presentedRemoteWorkEdition(work remoteWorkSummary) remoteWorkEdition {
	for _, edition := range work.Editions {
		if edition.RemoteID == work.RemoteID && strings.EqualFold(edition.RemoteCode, work.RemoteCode) {
			return edition
		}
	}
	return remoteWorkEdition{RemoteID: work.RemoteID, RemoteCode: work.RemoteCode, Title: work.Title}
}

// mergeRemoteWorkFamily folds two cards of one work family. The preferred
// card's edition supplies every presented field, so a card never mixes one
// edition's code with another's title, cover, or price.
func mergeRemoteWorkFamily(existing, item remoteWorkSummary, preference remoteEditionPreference) remoteWorkSummary {
	merged, other := existing, item
	if preference.prefers(item, existing) {
		merged, other = item, existing
	}
	merged.Editions = mergeRemoteWorkEditions(existing.Editions, item.Editions)
	merged.RemotePlayable = merged.RemotePlayable || other.RemotePlayable
	merged.Favorite = merged.Favorite || other.Favorite
	if merged.ListeningStatus == "none" {
		merged.ListeningStatus = other.ListeningStatus
	}
	if merged.WorkID == nil {
		merged.WorkID, merged.ImportStatus = other.WorkID, other.ImportStatus
	}
	return merged
}

// mergeRemoteWorkEditions keeps each upstream entry once, the origin edition
// first and the rest in upstream order.
func mergeRemoteWorkEditions(left, right []remoteWorkEdition) []remoteWorkEdition {
	result := make([]remoteWorkEdition, 0, len(left)+len(right))
	seen := map[string]bool{}
	for _, edition := range append(append([]remoteWorkEdition(nil), left...), right...) {
		key := strings.ToUpper(edition.RemoteCode) + ":" + edition.RemoteID
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, edition)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Origin && !result[j].Origin })
	return result
}
