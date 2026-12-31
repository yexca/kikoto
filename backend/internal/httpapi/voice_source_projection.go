package httpapi

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// voiceWorkSourceState lists the sources a voice actor page shows for one
// work, in source priority order, and every answer a remote source gave.
func voiceWorkSourceState(sources library.FamilySources) ([]circleSourceStat, []voiceRemoteObservation) {
	tags := availableVoiceSourceTags(sources.Media)
	observedTags, remoteObservations := observedVoiceSourceTags(sources.Presence)
	tagIndexes := make(map[string]int, len(tags)+len(observedTags))
	for index, tag := range tags {
		tagIndexes[circleSourceStatKey(tag)] = index
	}
	for _, tag := range observedTags {
		mergeObservedVoiceSourceTag(&tags, tagIndexes, tag)
	}
	if sourceStatsContain(tags, "remote") {
		tags = append([]circleSourceStat{{Key: "remote", DisplayName: "Remote", Status: "available", Count: 1}}, tags...)
	}
	return tags, remoteObservations
}

func compareSourcePriority(left, right library.WorkSource) int {
	return cmp.Or(cmp.Compare(left.Priority, right.Priority), strings.Compare(left.DisplayName, right.DisplayName))
}

func availableVoiceSourceTags(media []library.SourceMedia) []circleSourceStat {
	media = slices.Clone(media)
	slices.SortStableFunc(media, func(left, right library.SourceMedia) int {
		return compareSourcePriority(left.WorkSource, right.WorkSource)
	})
	tags := []circleSourceStat{}
	tagIndexes := map[string]int{}
	for _, item := range media {
		sourceID := item.ID
		switch item.LocationType {
		case "local":
			mergeAvailableVoiceSourceTag(&tags, tagIndexes, circleSourceStat{Key: "local", DisplayName: "Local", Status: "available", Count: item.Count})
		case "cache":
			mergeAvailableVoiceSourceTag(&tags, tagIndexes, circleSourceStat{Key: "cache", SourceID: &sourceID, DisplayName: "Cache", Status: "available", Count: item.Count})
		case "remote_stream", "remote_download":
			mergeAvailableVoiceSourceTag(&tags, tagIndexes, circleSourceStat{Key: fmt.Sprintf("source:%d", sourceID), SourceID: &sourceID, DisplayName: item.DisplayName, Status: "available", Count: item.Count})
		}
	}
	return tags
}

// Source presence is a work-level availability observation. It can make the
// remote source available without implying that concrete media rows exist.
func observedVoiceSourceTags(presence []library.SourcePresence) ([]circleSourceStat, []voiceRemoteObservation) {
	presence = slices.Clone(presence)
	slices.SortStableFunc(presence, func(left, right library.SourcePresence) int {
		return cmp.Or(
			compareSourcePriority(left.WorkSource, right.WorkSource),
			strings.Compare(left.Availability, right.Availability), strings.Compare(left.RemoteCode, right.RemoteCode),
		)
	})
	observedStats := map[int64]circleSourceStat{}
	observedSourceOrder := []int64{}
	remoteObservations := []voiceRemoteObservation{}
	for _, observed := range presence {
		sourceID, count := observed.ID, observed.Count
		status := voiceSourceAvailabilityStatus(observed.Availability)
		if status != "available" {
			count = 0
		}
		item := circleSourceStat{
			Key:         fmt.Sprintf("source:%d", sourceID),
			SourceID:    &sourceID,
			DisplayName: observed.DisplayName,
			Status:      status,
			Count:       count,
		}
		existing, ok := observedStats[sourceID]
		if !ok {
			observedSourceOrder = append(observedSourceOrder, sourceID)
			observedStats[sourceID] = item
		} else if voiceSourceStatusPriority(item.Status) > voiceSourceStatusPriority(existing.Status) {
			observedStats[sourceID] = item
		} else if item.Status == existing.Status && item.Status == "available" {
			existing.Count += item.Count
			observedStats[sourceID] = existing
		}
		if remoteCode := strings.TrimSpace(observed.RemoteCode); remoteCode != "" {
			remoteObservations = mergeVoiceRemoteObservations(remoteObservations, []voiceRemoteObservation{{
				SourceID:   sourceID,
				SourceCode: observed.Code,
				SourceName: observed.DisplayName,
				RemoteCode: remoteCode,
				Status:     status,
			}})
		}
	}
	observedTags := make([]circleSourceStat, 0, len(observedSourceOrder))
	for _, sourceID := range observedSourceOrder {
		observedTags = append(observedTags, observedStats[sourceID])
	}
	return observedTags, remoteObservations
}

func mergeAvailableVoiceSourceTag(tags *[]circleSourceStat, indexes map[string]int, item circleSourceStat) {
	key := circleSourceStatKey(item)
	if index, ok := indexes[key]; ok {
		(*tags)[index].Status = "available"
		(*tags)[index].Count += item.Count
		return
	}
	indexes[key] = len(*tags)
	*tags = append(*tags, item)
}

func mergeObservedVoiceSourceTag(tags *[]circleSourceStat, indexes map[string]int, item circleSourceStat) {
	key := circleSourceStatKey(item)
	if index, ok := indexes[key]; ok {
		existing := &(*tags)[index]
		if existing.Status == "available" {
			return
		}
		if voiceSourceStatusPriority(item.Status) > voiceSourceStatusPriority(existing.Status) {
			existing.Status = item.Status
			existing.Count = item.Count
		}
		return
	}
	indexes[key] = len(*tags)
	*tags = append(*tags, item)
}

func voiceSourceAvailabilityStatus(availability string) string {
	switch strings.ToLower(strings.TrimSpace(availability)) {
	case "available":
		return "available"
	case "missing", "not_found":
		return "not_found"
	case "unavailable":
		return "unavailable"
	case "disabled":
		return "disabled"
	case "error":
		return "error"
	default:
		return "unknown"
	}
}

func voiceSourceStatusPriority(status string) int {
	switch status {
	case "available":
		return 6
	case "disabled":
		return 5
	case "error":
		return 4
	case "unavailable":
		return 3
	case "not_found":
		return 2
	case "unknown":
		return 1
	default:
		return 0
	}
}

type voiceWorkRow struct {
	ID              int64
	PrimaryCode     string
	Title           string
	ReleaseDate     sql.NullString
	AgeRating       string
	Rating          *float64
	Sales           *int64
	RegularPrice    *int64
	Price           *int64
	PriceCurrency   string
	PermanentlyFree *bool
	CardSummary     string
	Snapshot        string
	CircleLink      sql.NullString
	ListeningStatus string
	Favorite        bool
	HasLocal        bool
	HasRemote       bool
	HasCache        bool
	SeriesTitleID   string
}

func scanVoiceWorkRow(rows *sql.Rows) (voiceWorkRow, error) {
	var item voiceWorkRow
	var hasLocal, hasRemote, hasCache int
	var favorite int
	var rating sql.NullFloat64
	var sales, regularPrice, currentPrice sql.NullInt64
	var permanentlyFree sql.NullBool
	err := rows.Scan(&item.ID, &item.PrimaryCode, &item.Title, &item.ReleaseDate, &item.AgeRating,
		&rating, &sales, &regularPrice, &currentPrice, &item.PriceCurrency, &permanentlyFree,
		&item.CardSummary, &item.Snapshot, &item.CircleLink, &item.ListeningStatus, &favorite, &hasLocal, &hasRemote, &hasCache, &item.SeriesTitleID)
	item.Rating = sqlutil.Float64(rating)
	item.Sales = sqlutil.Int64(sales)
	item.RegularPrice = sqlutil.Int64(regularPrice)
	item.Price = sqlutil.Int64(currentPrice)
	if permanentlyFree.Valid {
		item.PermanentlyFree = &permanentlyFree.Bool
	}
	item.Favorite = favorite != 0
	item.HasLocal = hasLocal != 0
	item.HasRemote = hasRemote != 0
	item.HasCache = hasCache != 0
	return item, err
}

func parseKikoeruVoiceActorIdentities(raw string) []voiceActorIdentity {
	if strings.TrimSpace(raw) == "" {
		return []voiceActorIdentity{}
	}
	var payload struct {
		VAs []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"vas"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return []voiceActorIdentity{}
	}
	seen := map[string]bool{}
	actors := []voiceActorIdentity{}
	for _, va := range payload.VAs {
		name := strings.TrimSpace(va.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		actors = append(actors, voiceActorIdentity{Name: name, ExternalID: strings.TrimSpace(va.ID)})
	}
	return actors
}

func splitAliases(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, "\x1f")
	aliases := []string{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			aliases = append(aliases, part)
		}
	}
	return aliases
}

func voiceNameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func voiceSourceSummaries(local int, remote int, cache int) []circleSourceStat {
	items := []circleSourceStat{}
	if local > 0 {
		items = append(items, circleSourceStat{Key: "local", DisplayName: "Local", Status: "available", Count: local})
	}
	if cache > 0 {
		items = append(items, circleSourceStat{Key: "cache", DisplayName: "Cache", Status: "available", Count: cache})
	}
	if remote > 0 {
		items = append(items, circleSourceStat{Key: "remote", DisplayName: "Remote", Status: "available", Count: remote})
	}
	return items
}

func remoteImportStatus(workID *int64) string {
	if workID == nil {
		return "remote"
	}
	return "imported"
}
