package ranking

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRetentionKeepsDaysAndProtectedSnapshots(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	now := time.Date(2026, time.October, 25, 3, 0, 0, 0, time.UTC)
	trackedList := env.addList(t, ProviderDLsite, nil, "day", true)
	finishedList := env.addAnnualList(t, 2020, false)
	env.exec(t, `UPDATE ranking_list SET final_at = '2021-01-03 00:00:00' WHERE id = `+strconv.FormatInt(finishedList.ID, 10))
	tracked := env.variant(t, trackedList, "", "")
	trackedSales := env.variant(t, trackedList, "", SortSales)
	finished := env.variant(t, finishedList, "", "")
	snapshot := func(variant Variant, hash, pulledAt string, codes ...string) {
		t.Helper()
		result, err := env.db.Exec(`INSERT INTO ranking_snapshot (ranking_variant_id, pulled_at, confirmed_until, item_count, content_hash) VALUES (?, ?, ?, ?, ?)`,
			variant.ID, pulledAt, pulledAt, len(codes), hash)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		for index, code := range codes {
			env.exec(t, `INSERT INTO ranking_snapshot_item (snapshot_id, rank, primary_code) VALUES (`+strconv.FormatInt(id, 10)+`, `+strconv.Itoa(index+1)+`, '`+code+`')`)
			env.exec(t, `INSERT INTO ranking_entry (ranking_variant_id, primary_code, first_seen_at, streak_started_at, last_seen_at, best_rank)
				VALUES (`+strconv.FormatInt(variant.ID, 10)+`, '`+code+`', '`+pulledAt+`', '`+pulledAt+`', '`+pulledAt+`', 1) ON CONFLICT DO NOTHING`)
		}
	}
	// One order replaced beyond the daily retention, one still in effect a
	// year ago, then three pulls on one day in Japan whose last is at 23:00
	// there, and the next day at 01:00 there, both on one UTC day. The sales
	// order's only snapshot is old but still its latest.
	snapshot(tracked, "beyond-daily", "2023-01-01 00:00:00", "RJ00000040")
	snapshot(trackedSales, "other-order", "2023-01-02 00:00:00", "RJ00000049")
	snapshot(tracked, "in-effect-a-year-ago", "2023-01-05 00:00:00", "RJ00000041")
	snapshot(tracked, "morning", "2026-06-01 01:00:00", "RJ00000042")
	snapshot(tracked, "seen", "2026-06-01 05:00:00", "RJ00000043")
	snapshot(tracked, "day-end", "2026-06-01 14:00:00", "RJ00000044")
	snapshot(tracked, "next-day", "2026-06-01 16:00:00", "RJ00000045")
	snapshot(tracked, "recent", "2026-10-20 00:00:00", "RJ00000046")
	snapshot(tracked, "latest", "2026-10-24 00:00:00", "RJ00000046")
	snapshot(finished, "final-a", "2021-01-02 00:00:00", "RJ00000047")
	snapshot(finished, "final-b", "2021-01-02 01:00:00", "RJ00000048")
	viewer := env.addUser(t, "ranking-history-viewer")
	env.exec(t, `INSERT INTO user_ranking_state (user_id, ranking_variant_id, seen_snapshot_id)
		SELECT `+strconv.FormatInt(viewer, 10)+`, ranking_variant_id, id FROM ranking_snapshot WHERE content_hash = 'seen'`)

	kept := func() string {
		t.Helper()
		rows, err := env.db.Query("SELECT content_hash FROM ranking_snapshot ORDER BY pulled_at, id")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		hashes := []string{}
		for rows.Next() {
			var hash string
			_ = rows.Scan(&hash)
			hashes = append(hashes, hash)
		}
		return strings.Join(hashes, ",")
	}
	if count, err := env.store.CountOldSnapshots(context.Background(), DefaultRetention, now); err != nil || count != 2 {
		t.Fatalf("removable = %d %v", count, err)
	}
	removed, err := env.store.RemoveOldSnapshots(context.Background(), DefaultRetention, now)
	if err != nil || removed != 2 {
		t.Fatalf("removed = %d %v", removed, err)
	}
	if got, want := kept(), "final-a,final-b,other-order,in-effect-a-year-ago,seen,day-end,next-day,recent,latest"; got != want {
		t.Fatalf("kept = %s, want %s", got, want)
	}
	entries := env.scalar(t, "SELECT group_concat(primary_code, ',') FROM (SELECT primary_code FROM ranking_entry ORDER BY primary_code)")
	if entries.String != "RJ00000041,RJ00000043,RJ00000044,RJ00000045,RJ00000046,RJ00000047,RJ00000048,RJ00000049" {
		t.Fatalf("entries = %s", entries.String)
	}

	// Keeping daily history forever keeps the last order of every day.
	env.exec(t, `INSERT INTO ranking_snapshot (ranking_variant_id, pulled_at, confirmed_until, item_count, content_hash)
		VALUES (`+strconv.FormatInt(tracked.ID, 10)+`, '2022-01-01 00:00:00', '2022-01-01 00:00:00', 0, 'old-day-end')`)
	forever := Retention{FullDays: DefaultRetention.FullDays}
	if _, err := env.store.RemoveOldSnapshots(context.Background(), forever, now); err != nil {
		t.Fatal(err)
	}
	if got := kept(); !strings.HasPrefix(got, "final-a,final-b,old-day-end,") {
		t.Fatalf("forever kept = %s", got)
	}
}
