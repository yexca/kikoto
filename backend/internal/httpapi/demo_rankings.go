package httpapi

import (
	"fmt"
	"slices"
	"time"

	"github.com/yexca/kikoto/backend/internal/ranking"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Demo shows Rankings with fixed synthetic lists and a short history. Every
// title and circle is an obvious sample, every code comes from the
// repository-reserved RJ00000000 sequence, and nothing is stored, refreshed,
// or linked. Each order of a list shows the sample history in its own
// arrangement.

type demoRankingSnapshot struct {
	pulledAt, confirmedUntil string
	codes                    []string
}

type demoRankingList struct {
	list ranking.List
	// snapshots are the default order's, oldest first.
	snapshots []demoRankingSnapshot
}

// demoRankingYear is the annual ranking year the samples treat as current.
const demoRankingYear = 2026

var demoRankingLists = []demoRankingList{
	{
		list: ranking.List{ID: 1, Provider: ranking.ProviderDLsite, Period: "day", Depth: ranking.DefaultDepth, Enabled: true, AutoRefresh: true, RefreshIntervalMinutes: 60, LastStatus: "succeeded"},
		snapshots: []demoRankingSnapshot{
			{"2026-10-12 09:00:00", "2026-10-12 21:00:00", demoRankingCodes(72, 70, 71, 73, 80, 75, 74, 81, 77, 79)},
			{"2026-10-13 09:00:00", "2026-10-13 18:00:00", demoRankingCodes(71, 70, 73, 80, 72, 75, 81, 77, 74, 79)},
			{"2026-10-14 09:00:00", "2026-10-14 12:00:00", demoRankingCodes(70, 71, 72, 73, 74, 75, 76, 77, 78, 79)},
		},
	},
	{
		list: ranking.List{ID: 2, Provider: ranking.ProviderDLsite, Period: "week", Depth: ranking.DefaultDepth, Enabled: true, AutoRefresh: true, RefreshIntervalMinutes: 360, LastStatus: "succeeded"},
		snapshots: []demoRankingSnapshot{
			{"2026-10-13 09:00:00", "2026-10-13 21:00:00", demoRankingCodes(82, 83, 71, 70, 84, 85, 86, 87)},
			{"2026-10-14 09:00:00", "2026-10-14 12:00:00", demoRankingCodes(82, 71, 83, 70, 84, 85, 86, 87)},
		},
	},
	{
		list: ranking.List{ID: 3, Provider: ranking.ProviderDLsite, Period: "year", Year: demoRankingYear, Depth: ranking.DefaultDepth, Enabled: true, AutoRefresh: true, RefreshIntervalMinutes: 7 * 24 * 60, FollowCurrentYear: true, LastStatus: "succeeded"},
		snapshots: []demoRankingSnapshot{
			{"2026-10-07 09:00:00", "2026-10-07 09:00:00", demoRankingCodes(90, 91, 92, 93, 94, 95)},
			{"2026-10-14 09:00:00", "2026-10-14 09:00:00", demoRankingCodes(90, 92, 91, 93, 95, 94)},
		},
	},
	{
		list: ranking.List{ID: 4, Provider: ranking.ProviderDLsite, Period: "year", Year: demoRankingYear - 1, Depth: ranking.DefaultDepth, Enabled: true, RefreshIntervalMinutes: 7 * 24 * 60, LastStatus: "succeeded"},
		snapshots: []demoRankingSnapshot{
			{"2026-01-03 09:00:00", "2026-01-03 09:00:00", demoRankingCodes(96, 97, 98, 99, 90, 91)},
		},
	},
	{
		list: ranking.List{ID: 5, Provider: ranking.ProviderDLsite, Period: "total", Depth: ranking.DefaultDepth, Enabled: true, AutoRefresh: true, RefreshIntervalMinutes: 7 * 24 * 60, LastStatus: "succeeded"},
		snapshots: []demoRankingSnapshot{
			{"2026-10-07 09:00:00", "2026-10-07 09:00:00", demoRankingCodes(60, 61, 62, 63, 64, 65, 66, 67)},
			{"2026-10-14 09:00:00", "2026-10-14 09:00:00", demoRankingCodes(60, 62, 61, 63, 64, 65, 67, 66)},
		},
	},
}

func demoRankingCodes(numbers ...int) []string {
	codes := make([]string, 0, len(numbers))
	for _, number := range numbers {
		codes = append(codes, fmt.Sprintf("RJ%08d", number))
	}
	return codes
}

// demoRankingVariantID numbers the orders of a sample list after the list.
func demoRankingVariantID(listID int64, orderIndex int) int64 {
	return listID*10 + int64(orderIndex) + 1
}

// demoRankingHistory is the sample history of one order of a list, oldest
// first.
type demoRankingHistory struct {
	variantID int64
	snapshots []demoRankingSnapshot
}

// demoRankingHistoryFor arranges the sample history for an order: each further
// order starts its ranking a little further down the default one.
func demoRankingHistoryFor(demo demoRankingList, orderIndex int) demoRankingHistory {
	history := demoRankingHistory{variantID: demoRankingVariantID(demo.list.ID, orderIndex)}
	for _, snapshot := range demo.snapshots {
		shift := (2 * orderIndex) % len(snapshot.codes)
		snapshot.codes = append(slices.Clone(snapshot.codes[shift:]), snapshot.codes[:shift]...)
		history.snapshots = append(history.snapshots, snapshot)
	}
	return history
}

// ref describes the snapshot at an index, or is nil outside the history.
func (history demoRankingHistory) ref(index int) *ranking.SnapshotRef {
	if index < 0 || index >= len(history.snapshots) {
		return nil
	}
	snapshot := history.snapshots[index]
	return &ranking.SnapshotRef{ID: history.variantID*100 + int64(index) + 1, PulledAt: snapshot.pulledAt, ConfirmedUntil: snapshot.confirmedUntil}
}

// at is the index of the snapshot in effect at a time, or -1 before the first;
// a nil time reads the latest.
func (history demoRankingHistory) at(at *time.Time) int {
	if at == nil {
		return len(history.snapshots) - 1
	}
	shown := -1
	for index, snapshot := range history.snapshots {
		if snapshot.pulledAt <= sqlutil.Timestamp(*at) {
			shown = index
		}
	}
	return shown
}

func demoRankingListView(item demoRankingList) ranking.List {
	list := item.list
	latest := item.snapshots[len(item.snapshots)-1]
	pulledAt, changedAt := latest.confirmedUntil, latest.pulledAt
	list.LastPulledAt = &pulledAt
	list.SourceAvailable = true
	if list.Period == "year" && list.Year < demoRankingYear {
		finalAt := latest.pulledAt
		list.FinalAt = &finalAt
	}
	orders := ranking.OrdersFor(list.Provider, list.Period)
	list.Variants = make([]ranking.Variant, 0, len(orders))
	for index, order := range orders {
		list.Variants = append(list.Variants, ranking.Variant{
			ID: demoRankingVariantID(list.ID, index), ReleaseWindow: order.ReleaseWindow, Sort: order.Sort,
			LastPulledAt: &pulledAt, LastChangedAt: &changedAt, LastStatus: "succeeded",
			// The newest sample of the 24-hour default order is unread.
			Unseen: list.ID == 1 && index == 0,
		})
	}
	return list
}

func demoRankingOverview() rankingOverview {
	lists := make([]ranking.List, 0, len(demoRankingLists))
	for _, item := range demoRankingLists {
		lists = append(lists, demoRankingListView(item))
	}
	return rankingOverview{
		Lists:       lists,
		Workflows:   []ranking.WorkflowState{{Code: ranking.DLsiteWorkflowCode}, {Code: ranking.RemoteWorkflowCode}},
		Retention:   ranking.DefaultRetention,
		CurrentYear: demoRankingYear,
		Demo:        true,
	}
}

func demoRankingFallback(code string) rankingFallback {
	number := code[len(code)-2:]
	return rankingFallback{Code: code, Title: "Example Ranked Work " + number, Circle: fmt.Sprintf("Example Circle %c", number[1])}
}

// findDemoRanking returns a sample list with the history of one of its orders,
// or the error of a stored list that lacks them.
func findDemoRanking(id int64, order ranking.Order) (ranking.List, ranking.Variant, demoRankingHistory, error) {
	index := slices.IndexFunc(demoRankingLists, func(item demoRankingList) bool { return item.list.ID == id })
	if index < 0 {
		return ranking.List{}, ranking.Variant{}, demoRankingHistory{}, ranking.ErrListNotFound
	}
	demo := demoRankingLists[index]
	list := demoRankingListView(demo)
	variant, err := list.VariantFor(order)
	if err != nil {
		return list, variant, demoRankingHistory{}, err
	}
	return list, variant, demoRankingHistoryFor(demo, int(variant.ID-demoRankingVariantID(id, 0))), nil
}

// demoRankingPage builds a page from the sample history with the same rules
// as a stored list. The account last saw the snapshot before the latest one.
func demoRankingPage(id int64, request ranking.ViewRequest) (rankingPage, error) {
	const fullFrom = "2026-09-14 09:00:00"
	list, variant, history, err := findDemoRanking(id, request.Order)
	if err != nil {
		return rankingPage{}, err
	}
	first := history.snapshots[0].pulledAt
	view := ranking.View{List: list, Variant: variant, FirstPulledAt: &first}
	shown := history.at(request.At)
	view.Snapshot = history.ref(shown)
	view.PreviousSnapshot, view.NextSnapshot = history.ref(shown-1), history.ref(shown+1)
	if request.At != nil {
		at := sqlutil.Timestamp(*request.At)
		view.At = &at
		view.Coverage = ranking.CoverageAt(view.Snapshot, *request.At)
	}
	contents := ranking.Contents{}
	if view.Snapshot != nil {
		baseline, kind, err := history.baseline(shown, request)
		if err != nil {
			return rankingPage{}, err
		}
		var baseCodes []string
		if ref := history.ref(baseline); ref != nil {
			view.Baseline = &ranking.Baseline{SnapshotRef: *ref, Kind: kind}
			baseCodes = history.snapshots[baseline].codes
		}
		contents = ranking.Compare(history.snapshots[shown].codes, baseCodes, history.entries(), view.Baseline)
	}
	page := newRankingPage(view, contents, fullFrom)
	page.Demo = true
	page.Counts.NotInLibrary = len(page.Items)
	for code, card := range page.cards() {
		card.Fallback = demoRankingFallback(code)
	}
	return page, nil
}

// baseline picks the index of the snapshot to compare the shown one with; it
// is -1 when the shown snapshot is the first.
func (history demoRankingHistory) baseline(shown int, request ranking.ViewRequest) (int, string, error) {
	if request.Baseline != ranking.BaselineSnapshot {
		if request.At == nil && request.Baseline != ranking.BaselinePrevious {
			return shown - 1, ranking.BaselineSeen, nil
		}
		return shown - 1, ranking.BaselinePrevious, nil
	}
	index := int(request.SnapshotID - history.variantID*100 - 1)
	if request.BaselineAt != nil {
		index = history.at(request.BaselineAt)
	}
	if history.ref(index) == nil {
		return 0, "", ranking.ErrSnapshotNotFound
	}
	return index, ranking.BaselineSnapshot, nil
}

// entries derives each sample code's statistics from the history, as a pull
// would.
func (history demoRankingHistory) entries() map[string]ranking.Entry {
	entries := map[string]ranking.Entry{}
	var previous map[string]bool
	for _, snapshot := range history.snapshots {
		current := map[string]bool{}
		for index, code := range snapshot.codes {
			current[code] = true
			entry, known := entries[code]
			switch {
			case !known:
				entry = ranking.Entry{FirstSeenAt: snapshot.pulledAt, StreakStartedAt: snapshot.pulledAt, BestRank: index + 1}
			case !previous[code]:
				entry.StreakStartedAt = snapshot.pulledAt
			}
			entry.BestRank = min(entry.BestRank, index+1)
			entry.Appearances++
			entries[code] = entry
		}
		previous = current
	}
	return entries
}

func demoRankingTimeline(id int64, request ranking.TimelineRequest) (rankingTimeline, error) {
	_, _, history, err := findDemoRanking(id, request.Order)
	if err != nil {
		return rankingTimeline{}, err
	}
	first, last := history.snapshots[0].pulledAt, history.snapshots[len(history.snapshots)-1].pulledAt
	timeline := rankingTimeline{Timeline: ranking.Timeline{Snapshots: []ranking.SnapshotRef{}, FirstPulledAt: &first, LastPulledAt: &last}, Demo: true}
	for index := range history.snapshots {
		ref := history.ref(index)
		if (request.From != nil && ref.PulledAt < sqlutil.Timestamp(*request.From)) ||
			(request.To != nil && ref.PulledAt >= sqlutil.Timestamp(*request.To)) || ref.ID <= request.AfterID {
			continue
		}
		timeline.Snapshots = append(timeline.Snapshots, *ref)
	}
	return timeline, nil
}
