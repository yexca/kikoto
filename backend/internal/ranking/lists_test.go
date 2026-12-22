package ranking

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestListsFollowTheFixedChipOrder(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	env.exec(t, `INSERT INTO file_source (id, code, display_name, source_type, enabled, priority) VALUES
		(8, 'remote_a', 'Example Remote A', 'kikoeru_compatible', 1, 20),
		(9, 'remote_b', 'Example Remote B', 'kikoeru_compatible', 1, 10)`)
	env.addList(t, ProviderDLsite, nil, "total", true)
	env.addList(t, ProviderRemote, 8, "", true)
	env.addAnnualList(t, 2025, false)
	env.addList(t, ProviderDLsite, nil, "day", true)
	env.addList(t, ProviderRemote, 9, "", true)
	env.addAnnualList(t, 2026, true)
	env.addList(t, ProviderDLsite, nil, "month", true)
	env.addList(t, ProviderDLsite, nil, "week", true)
	lists, err := env.store.LoadLists(context.Background(), env.userID, false)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, list := range lists {
		switch {
		case list.Provider == ProviderRemote:
			got = append(got, list.SourceName)
		case list.Period == "year":
			got = append(got, strconv.Itoa(list.Year))
		default:
			got = append(got, list.Period)
		}
	}
	want := "day,week,month,2026,2025,total,Example Remote B,Example Remote A"
	if strings.Join(got, ",") != want {
		t.Fatalf("order = %s, want %s", strings.Join(got, ","), want)
	}
}

func TestAnnualListYearsFollowJapanTime(t *testing.T) {
	t.Parallel()
	newYearInJapan := time.Date(2026, time.December, 31, 15, 30, 0, 0, time.UTC)
	current, err := NormalizeListRequest(ListRequest{Provider: ProviderDLsite, Period: "year", Year: 2027}, newYearInJapan)
	if err != nil || !*current.AutoRefresh || current.RefreshIntervalMinutes != 7*24*60 {
		t.Fatalf("current year = %+v %v", current, err)
	}
	previous, err := NormalizeListRequest(ListRequest{Provider: ProviderDLsite, Period: "year", Year: 2026}, newYearInJapan)
	if err != nil || *previous.AutoRefresh || previous.FollowCurrentYear || !current.FollowCurrentYear {
		t.Fatalf("a past year is scheduled or continues: %+v %v", previous, err)
	}
	if _, err := NormalizeListRequest(ListRequest{Provider: ProviderDLsite, Period: "year", Year: 2028}, newYearInJapan); err == nil {
		t.Fatal("a future year was accepted")
	}
	if got := finalPullAt(2026); !got.Equal(time.Date(2027, time.January, 3, 0, 0, 0, 0, time.FixedZone("JST", 9*60*60))) {
		t.Fatalf("final pull = %v", got)
	}
}

func TestRetriesBackOffWithinTheListInterval(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	week := List{Period: "week", AutoRefresh: true, RefreshIntervalMinutes: 6 * 60}
	for failures, want := range map[int]time.Duration{1: time.Hour, 2: 2 * time.Hour, 9: 6 * time.Hour} {
		if got := retryPullAt(week, failures, now); got == nil || !got.Equal(now.Add(want)) {
			t.Errorf("after %d failures retry = %v, want %v", failures, got, now.Add(want))
		}
	}
	quick := List{Period: "day", AutoRefresh: true, RefreshIntervalMinutes: 20}
	if got := retryPullAt(quick, 1, now); !got.Equal(now.Add(20 * time.Minute)) {
		t.Errorf("a 20-minute list retries after %v", got)
	}
	if got := retryPullAt(List{Period: "day", RefreshIntervalMinutes: 60}, 1, now); got != nil {
		t.Errorf("a list without automatic pulls retries at %v", got)
	}
	// An annual list without automatic pulls waits for its final pull, and
	// retries a failed final pull.
	annual := List{Period: "year", Year: 2026, RefreshIntervalMinutes: 7 * 24 * 60}
	if got := retryPullAt(annual, 1, now); !got.Equal(finalPullAt(2026)) {
		t.Errorf("annual retry before the final pull = %v", got)
	}
	afterYear := time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC)
	if got := retryPullAt(annual, 2, afterYear); !got.Equal(afterYear.Add(2 * time.Hour)) {
		t.Errorf("final pull retry = %v", got)
	}
}
