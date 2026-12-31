package library

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// seedForYouLibrary is a twelve-work local library: work 1 is a five-star
// finished work of a circle the account likes, work 2 is being listened to,
// and work 3 was left half-finished two months ago. Work 13 has no files.
func seedForYouLibrary(t *testing.T) (*Store, int64, time.Time) {
	t.Helper()
	store, userID := seedPaginationLibrary(t, 12, 1, 0)
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := store.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	played := func(days int) string { return now.AddDate(0, 0, -days).Format(time.RFC3339) }
	exec("DELETE FROM user_work_state")
	exec("INSERT INTO party (id, display_name) VALUES (1, 'Example Circle'), (2, 'Example Other Circle')")
	exec("INSERT INTO tag (id, namespace, normalized_name, display_name) VALUES (1, 'metadata', 'example-familiar', 'Example Familiar'), (2, 'metadata', 'example-rare', 'Example Rare')")
	for id := 1; id <= 12; id++ {
		circle := 1
		if id > 4 {
			circle = 2
		}
		exec("INSERT INTO work_party (work_id, party_id, role) VALUES (?, ?, 'circle')", id, circle)
		tag := 1
		if id > 8 {
			tag = 2
		}
		exec("INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'test')", id, tag)
	}
	exec("INSERT INTO work (primary_code, title) VALUES (?, 'Example Remote Work')", testfixture.WorkCode(testfixture.PrefixRJ, 50))
	exec("INSERT INTO work_party (work_id, party_id, role) VALUES (13, 1, 'circle')")
	exec("INSERT INTO user_work_state (user_id, work_id, listening_status, rating) VALUES (?, 1, 'finished', 5), (?, 2, 'listening', NULL)", userID, userID)
	cursor := func(workID int, completed bool, days int) {
		exec(`INSERT INTO user_work_playback_cursor (user_id, work_id, media_item_id, position_seconds, duration_seconds, completed, last_played_at)
			SELECT ?, ?, id, 60, 600, ?, ? FROM media_item WHERE work_id = ?`, userID, workID, completed, played(days), workID)
	}
	cursor(1, true, 120)
	cursor(2, false, 2)
	cursor(3, false, 60)
	exec("INSERT INTO user_listening_day (user_id, work_id, day, listened_seconds, listen_count) VALUES (?, 1, '2026-06-01', 3600, 1), (?, 1, '2026-06-20', 3600, 1)", userID, userID)
	scaleDrainCatalog(t, store)
	return store, userID, now
}

func forYouColumnIDs(draw ForYouDraw, column ForYouColumn) map[int64]ForYouPick {
	result := map[int64]ForYouPick{}
	for _, item := range draw.Columns {
		if item.Column == column {
			for _, pick := range item.Picks {
				result[pick.WorkID] = pick
			}
		}
	}
	return result
}

func TestForYouDrawsLocalWorksIntoOneColumnEach(t *testing.T) {
	store, userID, now := seedForYouLibrary(t)
	ctx := context.Background()
	for seed := int64(1); seed <= 5; seed++ {
		draw, err := store.DrawForYou(ctx, ForYouRequest{UserID: userID, Temperature: DefaultForYouTemperature, Seed: seed, Now: now})
		if err != nil {
			t.Fatal(err)
		}
		seen := map[int64]ForYouColumn{}
		for _, column := range draw.Columns {
			for _, pick := range column.Picks {
				if previous, ok := seen[pick.WorkID]; ok {
					t.Fatalf("seed %d: work %d is in %s and %s", seed, pick.WorkID, previous, column.Column)
				}
				seen[pick.WorkID] = column.Column
				if pick.WorkID > 12 {
					t.Fatalf("seed %d: drew work %d without files", seed, pick.WorkID)
				}
			}
		}
		if _, ok := seen[2]; ok {
			t.Fatalf("seed %d: drew the work being listened to", seed)
		}
		// Unheard works sharing the liked circle are what Maybe like is for.
		if pick, ok := forYouColumnIDs(draw, ForYouMaybeLike)[4]; !ok || pick.Reason.Kind != "liked_circle" || pick.Reason.Name != "Example Circle" {
			t.Fatalf("seed %d: maybe like = %+v", seed, forYouColumnIDs(draw, ForYouMaybeLike))
		}
		if pick, ok := forYouColumnIDs(draw, ForYouListenAgain)[1]; !ok || pick.Reason.Kind != "since_played" || pick.Reason.Days != 120 || pick.Reason.Rating != 5 {
			t.Fatalf("seed %d: listen again = %+v", seed, forYouColumnIDs(draw, ForYouListenAgain))
		}
	}
	var impressions, libraryEvents int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM recommendation_event WHERE surface = 'for_you' AND event_type = 'impression'").Scan(&impressions); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT COUNT(*) FROM recommendation_event WHERE surface = 'library'").Scan(&libraryEvents); err != nil {
		t.Fatal(err)
	}
	if impressions == 0 || libraryEvents != 0 {
		t.Fatalf("impressions = %d, library events = %d", impressions, libraryEvents)
	}
}

func TestForYouTemperatureWidensListenAgain(t *testing.T) {
	store, userID, now := seedForYouLibrary(t)
	ctx := context.Background()
	draw := func(temperature ForYouTemperature) map[int64]ForYouPick {
		t.Helper()
		result, err := store.DrawForYou(ctx, ForYouRequest{UserID: userID, Temperature: temperature, Columns: []ForYouColumn{ForYouListenAgain}, Seed: 7, Now: now})
		if err != nil {
			t.Fatal(err)
		}
		return forYouColumnIDs(result, ForYouListenAgain)
	}
	if safe := draw(1); len(safe) != 1 || safe[1].WorkID != 1 {
		t.Fatalf("safe listen again = %+v", safe)
	}
	adventurous := draw(5)
	if pick, ok := adventurous[3]; !ok || pick.Reason.Kind != "unfinished" || pick.Reason.Days != 60 {
		t.Fatalf("adventurous listen again = %+v", adventurous)
	}
}

func TestForYouColdStartRanksByPopularity(t *testing.T) {
	store, userID := seedPaginationLibrary(t, 6, 0, 0)
	if _, err := store.db.Exec("DELETE FROM user_work_state"); err != nil {
		t.Fatal(err)
	}
	// Without feedback a work scores 70 * rating/5 plus 7.5 * log10(sales+1)
	// capped at 30, so these literal scores come from the seeded rating and
	// sales alone. Work ids 1 to 6 hold decreasing popularity. The pick order
	// inside a column is a temperature-weighted draw, so the ranking is
	// asserted through each pick's score, not through a seed's sampled order.
	popularity := []struct {
		workID int64
		rating any
		sales  any
		score  int
		kind   string
	}{
		{1, 5.0, 10000, 100, "popular"},
		{2, 4.0, 1000, 79, "popular"},
		{3, 3.0, 100, 57, "popular"},
		{4, 2.0, 10, 36, "popular"},
		{5, 1.0, 1, 16, "popular"},
		{6, nil, nil, 0, "unexplored"},
	}
	for _, work := range popularity {
		if _, err := store.db.Exec("UPDATE work SET rating_average = ?, sales_count = ? WHERE id = ?", work.rating, work.sales, work.workID); err != nil {
			t.Fatal(err)
		}
	}
	draw, err := store.DrawForYou(context.Background(), ForYouRequest{UserID: userID, Temperature: 1, Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(draw.Columns) != len(ForYouColumns) {
		t.Fatalf("columns = %d, want %d", len(draw.Columns), len(ForYouColumns))
	}
	picked := map[int64]ForYouPick{}
	for index, column := range draw.Columns {
		if column.Column != ForYouColumns[index] {
			t.Fatalf("column %d = %s, want %s", index, column.Column, ForYouColumns[index])
		}
		if !column.ColdStart {
			t.Fatalf("column %s is not a cold start", column.Column)
		}
		if column.Column == ForYouListenAgain && len(column.Picks) != 0 {
			t.Fatalf("listen again without history = %+v", column.Picks)
		}
		if column.Column == ForYouMaybeLike && len(column.Picks) == 0 {
			t.Fatal("cold maybe like has no picks")
		}
		for _, pick := range column.Picks {
			if _, repeated := picked[pick.WorkID]; repeated {
				t.Fatalf("work %d is drawn twice", pick.WorkID)
			}
			picked[pick.WorkID] = pick
			if column.Column == ForYouMaybeLike && pick.Reason.Kind != "popular" && pick.Reason.Kind != "unexplored" {
				t.Fatalf("cold maybe like reason = %+v", pick.Reason)
			}
		}
	}
	if len(picked) != len(popularity) {
		t.Fatalf("drew %d works across the columns, want all %d: %+v", len(picked), len(popularity), picked)
	}
	maybeLike := forYouColumnIDs(draw, ForYouMaybeLike)
	for _, work := range popularity {
		pick, ok := maybeLike[work.workID]
		if !ok {
			continue
		}
		if pick.Score != work.score || pick.Reason.Kind != work.kind {
			t.Fatalf("maybe like work %d = score %d reason %+v, want score %d reason %s", work.workID, pick.Score, pick.Reason, work.score, work.kind)
		}
	}
}

func TestForYouTryNewSkipsDislikedSimilarity(t *testing.T) {
	config := DefaultRecommendationConfig()
	disliked := recommendationFeature{Kind: "circle", ID: 1}
	unknown := recommendationFeature{Kind: "circle", ID: 2}
	profile := emptyRecommendationProfile()
	profile.Entities[disliked.key()] = recommendationProfileEntity{Negative: 125, Disliked: 1, Specificity: 1}
	settings := ForYouTemperature(5).settings()
	similar := &forYouCandidate{WorkID: 1, State: recommendationFrozenState{ListeningStatus: "none"}, Features: []recommendationFeature{disliked}}
	if _, ok := forYouTryNew(similar, profile, config, map[string]int{}, settings); ok {
		t.Fatal("try new offered a work like a disliked one")
	}
	fresh := &forYouCandidate{WorkID: 2, State: recommendationFrozenState{ListeningStatus: "none"}, Features: []recommendationFeature{unknown}}
	scored, ok := forYouTryNew(fresh, profile, config, map[string]int{}, settings)
	if !ok || scored.reason.Kind != "new_circle" || scored.score != 100 {
		t.Fatalf("try new = %+v, %v", scored, ok)
	}
	// Temperature 1 aims at works near the listened profile, not the most novel ones.
	familiar := map[string]int{unknown.key(): 1}
	safe, _ := forYouTryNew(fresh, profile, config, familiar, ForYouTemperature(1).settings())
	adventurous, _ := forYouTryNew(fresh, profile, config, familiar, settings)
	if safe.score <= adventurous.score {
		t.Fatalf("half-familiar work: safe = %v, adventurous = %v", safe.score, adventurous.score)
	}
}

func TestForYouRotationLowersUnopenedWorks(t *testing.T) {
	pool := []forYouScored{}
	for id := int64(1); id <= 30; id++ {
		pool = append(pool, forYouScored{candidate: &forYouCandidate{WorkID: id}, score: 60})
	}
	pool[0].score, pool[0].candidate.Unopened = 90, 3
	order := forYouSample(pool, ForYouTemperature(1).settings(), rand.New(rand.NewPCG(1, 2)))
	if position := slices.Index(forYouOrderIDs(order), 1); position < 2*ForYouDrawSize {
		t.Fatalf("rotated work is candidate %d, inside the window", position)
	}
}

func forYouOrderIDs(items []forYouScored) []int64 {
	ids := []int64{}
	for _, item := range items {
		ids = append(ids, item.candidate.WorkID)
	}
	return ids
}

// forYouCirclePool scores one work of each named circle in turn, with ids from
// firstID; an empty name is a work without a known circle.
func forYouCirclePool(firstID int64, score float64, circles ...string) []forYouScored {
	pool := []forYouScored{}
	for index, circle := range circles {
		candidate := &forYouCandidate{WorkID: firstID + int64(index)}
		if circle != "" {
			candidate.Circles = []string{circle}
		}
		pool = append(pool, forYouScored{candidate: candidate, score: score})
	}
	return pool
}

func forYouCircleCounts(items []forYouScored) map[string]int {
	counts := map[string]int{}
	for _, item := range items {
		for _, circle := range item.candidate.Circles {
			counts[circle]++
		}
	}
	return counts
}

// Thirty better works of one circle would fill every window up to temperature
// 3; the column still holds two of them beside other circles.
func TestForYouDrawHoldsTwoWorksOfACircle(t *testing.T) {
	pool := forYouCirclePool(1, 90, slices.Repeat([]string{"liked"}, 30)...)
	pool = append(pool, forYouCirclePool(101, 50, "other-1", "other-1", "other-1", "other-2", "other-3", "other-4")...)
	columns := []ForYouColumn{ForYouMaybeLike}
	for temperature := MinForYouTemperature; temperature <= MaxForYouTemperature; temperature++ {
		lastDrawn := false
		for seed := uint64(1); seed <= 20; seed++ {
			draw := func() []forYouScored {
				return forYouAssemble(map[ForYouColumn][]forYouScored{ForYouMaybeLike: pool}, columns, map[int64]bool{},
					temperature.settings(), rand.New(rand.NewPCG(seed, 9)))[ForYouMaybeLike]
			}
			drawn := draw()
			if len(drawn) != ForYouDrawSize {
				t.Fatalf("temperature %d, seed %d: drew %d works", temperature, seed, len(drawn))
			}
			for circle, count := range forYouCircleCounts(drawn) {
				if count > 2 {
					t.Fatalf("temperature %d, seed %d: %d works of %s", temperature, seed, count, circle)
				}
			}
			if again := draw(); !reflect.DeepEqual(forYouOrderIDs(again), forYouOrderIDs(drawn)) {
				t.Fatalf("temperature %d, seed %d: drew %v, then %v", temperature, seed, forYouOrderIDs(drawn), forYouOrderIDs(again))
			}
			lastDrawn = lastDrawn || slices.Contains(forYouOrderIDs(drawn), 106)
		}
		// The other circles are in the window, so every draw of them varies.
		if !lastDrawn {
			t.Fatalf("temperature %d never drew the last of the equal works", temperature)
		}
	}
}

// The limit reads the circles of the library's own catalog.
func TestForYouCountsCatalogCircles(t *testing.T) {
	store, userID, now := seedForYouLibrary(t)
	// Works 5 to 8 stay with one circle; works 9 to 12 get one each.
	for id := 9; id <= 12; id++ {
		if _, err := store.db.Exec("INSERT INTO party (id, display_name) VALUES (?, ?)", id, fmt.Sprintf("Example Circle %d", id)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec("UPDATE work_party SET party_id = ? WHERE work_id = ?", id, id); err != nil {
			t.Fatal(err)
		}
	}
	scaleDrainCatalog(t, store)
	for seed := int64(1); seed <= 10; seed++ {
		draw, err := store.DrawForYou(context.Background(), ForYouRequest{UserID: userID, Columns: []ForYouColumn{ForYouMaybeLike}, Seed: seed, Now: now})
		if err != nil {
			t.Fatal(err)
		}
		picks := forYouColumnIDs(draw, ForYouMaybeLike)
		shared := 0
		for id := int64(5); id <= 8; id++ {
			if _, ok := picks[id]; ok {
				shared++
			}
		}
		if len(picks) != ForYouDrawSize || shared > 2 {
			t.Fatalf("seed %d: %d works, %d of one circle", seed, len(picks), shared)
		}
	}
}

func TestForYouFillFollowsTheDrawnOrder(t *testing.T) {
	for _, test := range []struct {
		name    string
		circles []string
		want    []int64
	}{
		{"later circles replace a third work", []string{"a", "a", "a", "b", "a", "c", "d"}, []int64{1, 2, 4, 6, 7}},
		{"too few circles let the passed works back in order", []string{"a", "a", "a", "b", "a", "a"}, []int64{1, 2, 4, 3, 5}},
		{"one circle still fills the column", []string{"a", "a", "a", "a", "a", "a"}, []int64{1, 2, 3, 4, 5}},
		{"unknown circles are not one circle", []string{"", "", "", "", "", "a"}, []int64{1, 2, 3, 4, 5}},
		{"a small library gives what it has", []string{"a", "a", "a"}, []int64{1, 2, 3}},
	} {
		if got := forYouOrderIDs(forYouFill(nil, forYouCirclePool(1, 50, test.circles...), 5, 2)); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: drew %v, want %v", test.name, got, test.want)
		}
	}
	// A work of two circles counts under both.
	both := forYouCirclePool(1, 50, "a", "b", "a", "b", "c")
	both[1].candidate.Circles = []string{"a", "b"}
	if got := forYouOrderIDs(forYouFill(nil, both, 3, 2)); !reflect.DeepEqual(got, []int64{1, 2, 4}) {
		t.Errorf("work of two circles: drew %v", got)
	}
}

// The column that gives a work up refills within the circle limit, counting
// the works it keeps.
func TestForYouRefillKeepsTheCircleLimit(t *testing.T) {
	shared := forYouCirclePool(1, 60, "a", "b", "c", "d")
	maybe := append(slices.Clone(shared), forYouCirclePool(11, 60, slices.Repeat([]string{"liked"}, 20)...)...)
	maybe = append(maybe, forYouCirclePool(41, 20, "e", "f", "g", "h")...)
	// The shared works lead Try new, so it keeps them.
	tryNew := forYouCirclePool(51, 10, "i", "j", "k", "l")
	for _, item := range shared {
		tryNew = append(tryNew, forYouScored{candidate: item.candidate, score: 95})
	}
	for seed := uint64(1); seed <= 20; seed++ {
		drawn := forYouAssemble(map[ForYouColumn][]forYouScored{ForYouMaybeLike: maybe, ForYouTryNew: tryNew},
			[]ForYouColumn{ForYouMaybeLike, ForYouTryNew}, map[int64]bool{}, ForYouTemperature(1).settings(), rand.New(rand.NewPCG(seed, 5)))
		seen := map[int64]bool{}
		for column, items := range drawn {
			if len(items) != ForYouDrawSize || forYouCircleCounts(items)["liked"] > 2 {
				t.Fatalf("seed %d: %s = %v, circles %v", seed, column, forYouOrderIDs(items), forYouCircleCounts(items))
			}
			for _, id := range forYouOrderIDs(items) {
				if seen[id] {
					t.Fatalf("seed %d: work %d is in both columns", seed, id)
				}
				seen[id] = true
			}
		}
	}
}

// A listed code's circle is usually unknown to the profile, so the limit reads
// the listed name, however it is written, for any number of picks.
func TestListedPicksHoldTwoWorksOfAListedCircle(t *testing.T) {
	profile := ListedPickProfile{profile: emptyRecommendationProfile(), config: DefaultRecommendationConfig(), ColdStart: true}
	candidates := []ListedCandidate{}
	add := func(circle string, rating float64) {
		candidates = append(candidates, ListedCandidate{
			Code: testfixture.WorkCode(testfixture.PrefixRJ, len(candidates)+1), Circle: circle, Rating: rating, Sales: 1000,
		})
	}
	for range 15 {
		add("Example Circle", 5)
		add("EXAMPLE  CIRCLE", 5)
	}
	for index := range 5 {
		add(fmt.Sprintf("Example Other Circle %d", index), 3)
		add(fmt.Sprintf("Example Other Circle %d", index), 3)
	}
	circles := map[string]string{}
	for index, candidate := range candidates {
		circles[candidate.Code] = candidate.Circle
		if index < 30 {
			circles[candidate.Code] = "Example Circle"
		}
	}
	for _, count := range []int{6, 12} {
		for seed := int64(1); seed <= 10; seed++ {
			picks, err := (&Store{}).DrawListedPicks(context.Background(), profile, candidates, count, 1, seed, nil)
			if err != nil {
				t.Fatal(err)
			}
			perCircle := map[string]int{}
			for _, pick := range picks {
				perCircle[circles[pick.Code]]++
			}
			if len(picks) != count || perCircle["Example Circle"] != 2 {
				t.Fatalf("count %d, seed %d: %d picks, circles %v", count, seed, len(picks), perCircle)
			}
		}
	}
	// One circle alone still fills the draw.
	picks, err := (&Store{}).DrawListedPicks(context.Background(), profile, candidates[:30], 6, 1, 1, nil)
	if err != nil || len(picks) != 6 {
		t.Fatalf("one circle drew %d picks, %v", len(picks), err)
	}
}

func TestForYouAssembleGivesSharedWorkToItsStrongerColumn(t *testing.T) {
	shared := &forYouCandidate{WorkID: 1}
	maybe := []forYouScored{{candidate: shared, score: 10}}
	tryNew := []forYouScored{{candidate: shared, score: 90}}
	for id := int64(2); id <= 4; id++ {
		maybe = append(maybe, forYouScored{candidate: &forYouCandidate{WorkID: id}, score: 50})
		tryNew = append(tryNew, forYouScored{candidate: &forYouCandidate{WorkID: id + 10}, score: 50})
	}
	drawn := forYouAssemble(map[ForYouColumn][]forYouScored{ForYouMaybeLike: maybe, ForYouTryNew: tryNew},
		[]ForYouColumn{ForYouMaybeLike, ForYouTryNew}, map[int64]bool{}, DefaultForYouTemperature.settings(), rand.New(rand.NewPCG(3, 4)))
	contains := func(items []forYouScored, id int64) bool {
		for _, item := range items {
			if item.candidate.WorkID == id {
				return true
			}
		}
		return false
	}
	if contains(drawn[ForYouMaybeLike], 1) || !contains(drawn[ForYouTryNew], 1) || len(drawn[ForYouMaybeLike]) != 3 {
		t.Fatalf("maybe like = %d works, try new holds shared = %v", len(drawn[ForYouMaybeLike]), contains(drawn[ForYouTryNew], 1))
	}
}
