package httpapi

import (
	"fmt"

	"github.com/yexca/kikoto/backend/internal/library"
)

// Circle reads keep SQL projection, availability aggregation, and catalog
// presentation together behind the HTTP composition layer.

func mergeCircleSourceStats(left []circleSourceStat, right []circleSourceStat) []circleSourceStat {
	result := append([]circleSourceStat{}, left...)
	seen := map[string]int{}
	for index, item := range result {
		seen[circleSourceStatKey(item)] = index
	}
	for _, item := range right {
		key := circleSourceStatKey(item)
		if index, ok := seen[key]; ok {
			result[index].Count += item.Count
			if voiceSourceStatusPriority(item.Status) > voiceSourceStatusPriority(result[index].Status) {
				result[index].Status = item.Status
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, item)
	}
	return result
}

func circleSourceStatKey(item circleSourceStat) string {
	if item.SourceID != nil {
		return fmt.Sprintf("%s:%d", item.Key, *item.SourceID)
	}
	return item.Key
}

// circleWorkSourceTags lists the sources a circle page shows for one work:
// its files, the source catalogs that list it under the circle, and the
// answers of the enabled sources.
func circleWorkSourceTags(sources library.FamilySources, catalog []library.CatalogSource) []circleSourceStat {
	// Keep the JSON contract stable for catalog-only works: an empty source
	// collection must encode as [] rather than null for frontend consumers.
	tags := workSourceTagAccumulator{items: []circleSourceStat{}, sourceIDs: map[int64]bool{}, observed: map[int64]int{}}
	for _, media := range sources.Media {
		tags.addMedia(media.ID, media.DisplayName, media.LocationType, media.Count)
	}
	for _, source := range catalog {
		tags.addRemoteIfMissing(source.ID, source.DisplayName, source.Count)
	}
	for index := 0; index < len(sources.Presence); {
		// One answer of a source counts once for all the remote codes it was
		// given under.
		presence, count := sources.Presence[index], 0
		for ; index < len(sources.Presence) && sources.Presence[index].ID == presence.ID && sources.Presence[index].Availability == presence.Availability; index++ {
			count += sources.Presence[index].Count
		}
		if !presence.Enabled {
			continue
		}
		if status := voiceSourceAvailabilityStatus(presence.Availability); status == "available" {
			tags.addRemoteIfMissing(presence.ID, presence.DisplayName, count)
		} else {
			tags.addObserved(presence.ID, presence.DisplayName, status)
		}
	}
	if tags.hasRemote {
		return append([]circleSourceStat{{Key: "remote", DisplayName: "Remote", Status: "available", Count: 1}}, tags.items...)
	}
	return tags.items
}

type workSourceTagAccumulator struct {
	items     []circleSourceStat
	sourceIDs map[int64]bool
	// observed indexes the items of sources whose answer is not available,
	// so a later available row of another edition replaces the answer.
	observed  map[int64]int
	hasRemote bool
}

func (tags *workSourceTagAccumulator) addMedia(sourceID int64, sourceName, locationType string, count int) {
	if locationType == "local" {
		tags.items = append(tags.items, circleSourceStat{Key: "local", DisplayName: "Local", Status: "available", Count: count})
		return
	}
	tags.hasRemote = true
	tags.sourceIDs[sourceID] = true
	tags.items = append(tags.items, circleSourceStat{Key: fmt.Sprintf("source:%d", sourceID), SourceID: &sourceID, DisplayName: sourceName, Status: "available", Count: count})
}

func (tags *workSourceTagAccumulator) addRemoteIfMissing(sourceID int64, sourceName string, count int) {
	if index, ok := tags.observed[sourceID]; ok {
		delete(tags.observed, sourceID)
		tags.hasRemote = true
		tags.items[index].Status = "available"
		tags.items[index].Count = count
		return
	}
	if tags.sourceIDs[sourceID] {
		return
	}
	tags.hasRemote = true
	tags.sourceIDs[sourceID] = true
	tags.items = append(tags.items, circleSourceStat{Key: fmt.Sprintf("source:%d", sourceID), SourceID: &sourceID, DisplayName: sourceName, Status: "available", Count: count})
}

// addObserved records a source's answer that is not available, such as
// not_found, so a card can tell a work no source has from one never checked.
// It never marks the work remote, and an available source keeps its tag.
func (tags *workSourceTagAccumulator) addObserved(sourceID int64, sourceName, status string) {
	if index, ok := tags.observed[sourceID]; ok {
		if voiceSourceStatusPriority(status) > voiceSourceStatusPriority(tags.items[index].Status) {
			tags.items[index].Status = status
		}
		return
	}
	if tags.sourceIDs[sourceID] {
		return
	}
	tags.sourceIDs[sourceID] = true
	tags.observed[sourceID] = len(tags.items)
	tags.items = append(tags.items, circleSourceStat{Key: fmt.Sprintf("source:%d", sourceID), SourceID: &sourceID, DisplayName: sourceName, Status: status})
}
