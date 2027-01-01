package httpapi

import (
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/searchtext"
)

func filterVoiceSummaries(items []voiceSummary, query string, filter string, tagFilter string) []voiceSummary {
	needle := searchtext.Fold(query)
	filter = strings.ToLower(strings.TrimSpace(filter))
	filtered := make([]voiceSummary, 0, len(items))
	for _, item := range items {
		if !voiceSummaryMatchesQuery(item, needle) {
			continue
		}
		if tagFilter != "" && !voiceSummaryHasTag(item, tagFilter) {
			continue
		}
		if voiceSummaryMatchesFilter(item, filter) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// filterVoiceSummariesByUserState applies the filters that depend only on the
// viewer's own state and tags; filterVoiceSummaries still applies them all.
func filterVoiceSummariesByUserState(items []voiceSummary, filter string, tagFilter string) []voiceSummary {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter != "favorite" && filter != "tagged" {
		filter = ""
	}
	if filter == "" && tagFilter == "" {
		return items
	}
	filtered := make([]voiceSummary, 0, len(items))
	for _, item := range items {
		if (tagFilter == "" || voiceSummaryHasTag(item, tagFilter)) && voiceSummaryMatchesFilter(item, filter) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func voiceSummaryMatchesQuery(item voiceSummary, needle string) bool {
	if needle == "" || searchtext.Contains(item.DisplayName, needle) || strings.Contains(strconv.FormatInt(item.PersonID, 10), needle) {
		return true
	}
	if anyValueContains(item.Aliases, needle) {
		return true
	}
	for _, tag := range item.UserTags {
		if searchtext.Contains(tag.Name, needle) {
			return true
		}
	}
	if item.LatestWork == nil {
		return false
	}
	return strings.Contains(strings.ToLower(item.LatestWork.PrimaryCode), needle) || searchtext.Contains(item.LatestWork.Title, needle)
}

func voiceSummaryHasTag(item voiceSummary, tagFilter string) bool {
	for _, tag := range item.UserTags {
		if tag.Name == tagFilter {
			return true
		}
	}
	return false
}

// voiceSummaryMatchesFilter also answers available, local, remote, and
// missing, which clients before API level 4 offer as views.
func voiceSummaryMatchesFilter(item voiceSummary, filter string) bool {
	switch filter {
	case "favorite":
		return item.Favorite
	case "tagged":
		return len(item.UserTags) > 0
	case "attention":
		return item.SyncState == catalogSyncAttention
	case "never":
		return item.SyncState == catalogSyncNever
	case "available":
		return item.PlayableWorks > 0
	case "local":
		return item.LocalWorks > 0
	case "remote":
		return item.RemoteWorks > 0
	case "missing":
		return item.PlayableWorks == 0
	default:
		return true
	}
}
