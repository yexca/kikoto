package ranking

import "context"

// Change is how an item moved since the baseline.
type Change struct {
	// Kind is new, reentered, up, down, or same.
	Kind  string `json:"kind"`
	From  *int   `json:"from"`
	Delta int    `json:"delta"`
}

// Item is one ranked code of the shown snapshot with its history in the order.
type Item struct {
	Rank            int    `json:"rank"`
	Code            string `json:"code"`
	Change          Change `json:"change"`
	FirstSeenAt     string `json:"firstSeenAt"`
	StreakStartedAt string `json:"streakStartedAt"`
	BestRank        int    `json:"bestRank"`
	Appearances     int    `json:"appearances"`
}

// DroppedItem is a code of the baseline that the shown snapshot lacks.
type DroppedItem struct {
	Code         string `json:"code"`
	PreviousRank int    `json:"previousRank"`
}

type ChangeCounts struct {
	New       int `json:"new"`
	Reentered int `json:"reentered"`
	Up        int `json:"up"`
	Down      int `json:"down"`
	Dropped   int `json:"dropped"`
}

// Add counts one shown item.
func (counts *ChangeCounts) Add(change Change) {
	switch change.Kind {
	case "new":
		counts.New++
	case "reentered":
		counts.Reentered++
	case "up":
		counts.Up++
	case "down":
		counts.Down++
	}
}

// Entry is what an order's pulls recorded about a code: the ranking's own text
// and cover, and its statistics.
type Entry struct {
	Title, Maker, CoverURL       string
	FirstSeenAt, StreakStartedAt string
	BestRank, Appearances        int
}

// Contents is what a view shows: the snapshot's items in rank order, the codes
// that dropped out since the baseline, and the recorded text of both.
type Contents struct {
	Items   []Item
	Dropped []DroppedItem
	Counts  ChangeCounts
	Entries map[string]Entry
}

// Compare lists a snapshot's codes with their change against the baseline, and
// the baseline's codes missing from it in the order they had.
func Compare(codes, baseCodes []string, entries map[string]Entry, baseline *Baseline) Contents {
	contents := Contents{Items: make([]Item, 0, len(codes)), Dropped: []DroppedItem{}, Entries: entries}
	baseRanks := make(map[string]int, len(baseCodes))
	for index, code := range baseCodes {
		baseRanks[code] = index + 1
	}
	shown := make(map[string]bool, len(codes))
	for index, code := range codes {
		shown[code] = true
		entry := entries[code]
		item := Item{
			Rank: index + 1, Code: code, Change: changeSince(baseline, baseRanks, index+1, code, entry),
			FirstSeenAt: entry.FirstSeenAt, StreakStartedAt: entry.StreakStartedAt,
			BestRank: entry.BestRank, Appearances: entry.Appearances,
		}
		contents.Counts.Add(item.Change)
		contents.Items = append(contents.Items, item)
	}
	for index, code := range baseCodes {
		if !shown[code] {
			contents.Dropped = append(contents.Dropped, DroppedItem{Code: code, PreviousRank: index + 1})
		}
	}
	contents.Counts.Dropped = len(contents.Dropped)
	return contents
}

// changeSince compares an item with the baseline. A code missing from the
// baseline is new when the list first held it after the baseline, and
// re-entered otherwise.
func changeSince(baseline *Baseline, baseRanks map[string]int, rank int, code string, entry Entry) Change {
	if baseline == nil {
		return Change{Kind: "same"}
	}
	from, found := baseRanks[code]
	if !found {
		if entry.FirstSeenAt == "" || entry.FirstSeenAt > baseline.PulledAt {
			return Change{Kind: "new"}
		}
		return Change{Kind: "reentered"}
	}
	change := Change{From: &from, Delta: from - rank}
	switch {
	case change.Delta > 0:
		change.Kind = "up"
	case change.Delta < 0:
		change.Kind = "down"
	default:
		change.Kind = "same"
	}
	return change
}

func (s *Store) loadEntries(ctx context.Context, variantID int64) (map[string]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT primary_code, title, maker_name, remote_cover_url, first_seen_at, streak_started_at, best_rank, appearances
		FROM ranking_entry WHERE ranking_variant_id = ?
	`, variantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	entries := map[string]Entry{}
	for rows.Next() {
		var code string
		var entry Entry
		if err := rows.Scan(&code, &entry.Title, &entry.Maker, &entry.CoverURL, &entry.FirstSeenAt, &entry.StreakStartedAt, &entry.BestRank, &entry.Appearances); err != nil {
			return nil, err
		}
		entries[code] = entry
	}
	return entries, rows.Err()
}
