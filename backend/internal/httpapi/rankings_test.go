package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/ranking"
)

func rankingItems(codes ...string) ranking.Pull {
	pull := ranking.Pull{}
	for _, code := range codes {
		pull.Items = append(pull.Items, ranking.PulledItem{Code: code, Title: "Example Work " + code[len(code)-2:], Maker: "Example Circle"})
	}
	return pull
}

func (env subscriptionTestEnv) insertRankingList(t *testing.T, statement string, args ...any) ranking.List {
	t.Helper()
	result, err := env.db.Exec(statement, args...)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	var provider, period string
	if err := env.db.QueryRow(`SELECT provider, period FROM ranking_list WHERE id = ?`, id).Scan(&provider, &period); err != nil {
		t.Fatal(err)
	}
	for _, order := range ranking.OrdersFor(provider, period) {
		if _, err := env.db.Exec(`INSERT INTO ranking_variant (ranking_list_id, release_window, sort) VALUES (?, ?, ?)`, id, order.ReleaseWindow, order.Sort); err != nil {
			t.Fatal(err)
		}
	}
	return env.rankingList(t, id)
}

func (env subscriptionTestEnv) addRankingList(t *testing.T, provider string, sourceID any, period string, enabled bool) ranking.List {
	t.Helper()
	return env.insertRankingList(t, `INSERT INTO ranking_list (provider, file_source_id, period, enabled) VALUES (?, ?, ?, ?)`, provider, sourceID, period, enabled)
}

func (env subscriptionTestEnv) addAnnualRankingList(t *testing.T, year int, autoRefresh bool) ranking.List {
	t.Helper()
	return env.insertRankingList(t, `INSERT INTO ranking_list (provider, period, year, depth, auto_refresh, refresh_interval_minutes)
		VALUES ('dlsite', 'year', ?, 50, ?, 10080)`, year, autoRefresh)
}

func (env subscriptionTestEnv) rankingList(t *testing.T, id int64) ranking.List {
	t.Helper()
	list, err := env.server.rankings.LoadList(context.Background(), env.adminID, id)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (env subscriptionTestEnv) rankingVariant(t *testing.T, list ranking.List, releaseWindow, sort string) ranking.Variant {
	t.Helper()
	variant, err := env.rankingList(t, list.ID).VariantFor(ranking.Order{ReleaseWindow: releaseWindow, Sort: sort})
	if err != nil {
		t.Fatalf("list %d order %q/%q: %v", list.ID, releaseWindow, sort, err)
	}
	return variant
}

func (env subscriptionTestEnv) addUser(t *testing.T, username, role string) int64 {
	t.Helper()
	result, err := env.db.Exec(`INSERT INTO user_account (username, display_name, role) VALUES (?, ?, ?)`, username, username, role)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	return id
}

func (env subscriptionTestEnv) recordVariant(t *testing.T, variant ranking.Variant, pull ranking.Pull, at time.Time) {
	t.Helper()
	if _, err := env.server.rankings.RecordPull(context.Background(), variant, 0, pull, at); err != nil {
		t.Fatal(err)
	}
}

// record stores a pull of a list's default order.
func (env subscriptionTestEnv) record(t *testing.T, list ranking.List, pull ranking.Pull, at time.Time) {
	t.Helper()
	env.recordVariant(t, env.rankingVariant(t, list, "", ""), pull, at)
}

func (env subscriptionTestEnv) rankingPage(t *testing.T, userID int64, list ranking.List, query url.Values) rankingPage {
	t.Helper()
	target := "/api/rankings/" + strconv.FormatInt(list.ID, 10)
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	response := env.request(t, userID, http.MethodGet, target, nil, env.server.getRanking, "id", strconv.FormatInt(list.ID, 10))
	if response.Code != http.StatusOK {
		t.Fatalf("ranking page = %d %s", response.Code, response.Body.String())
	}
	var page rankingPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func (env subscriptionTestEnv) rankingTimeline(t *testing.T, list ranking.List, query string) rankingTimeline {
	t.Helper()
	response := env.request(t, env.adminID, http.MethodGet, "/api/rankings/x/snapshots?"+query, nil, env.server.listRankingSnapshots, "id", strconv.FormatInt(list.ID, 10))
	var timeline rankingTimeline
	if err := json.Unmarshal(response.Body.Bytes(), &timeline); err != nil || response.Code != http.StatusOK {
		t.Fatalf("timeline %s = %d %s", query, response.Code, response.Body.String())
	}
	return timeline
}

func (env subscriptionTestEnv) markSeen(t *testing.T, list ranking.List, snapshotID int64) int {
	t.Helper()
	return env.request(t, env.adminID, http.MethodPost, "/api/rankings/x/seen", map[string]int64{"snapshotId": snapshotID}, env.server.markRankingSeen, "id", strconv.FormatInt(list.ID, 10)).Code
}

func (env subscriptionTestEnv) scalar(t *testing.T, query string, args ...any) sql.NullString {
	t.Helper()
	var value sql.NullString
	if err := env.db.QueryRow(query, args...).Scan(&value); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	return value
}

func rankingChangeKinds(page rankingPage) string {
	kinds := []string{}
	for _, item := range page.Items {
		kinds = append(kinds, item.Code[len(item.Code)-2:]+":"+item.Change.Kind)
	}
	return strings.Join(kinds, " ")
}

func TestRankingPageComparesWithSeenPreviousOrPickedSnapshot(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	list := env.addRankingList(t, ranking.ProviderDLsite, nil, "week", true)
	variant := env.rankingVariant(t, list, "", "")
	now := time.Now().UTC().Truncate(time.Second)
	env.recordVariant(t, variant, rankingItems("RJ00000001", "RJ00000002", "RJ00000003"), now.Add(-3*time.Hour))
	env.recordVariant(t, variant, rankingItems("RJ00000002", "RJ00000001", "RJ00000004"), now.Add(-2*time.Hour))
	env.recordVariant(t, variant, rankingItems("RJ00000003", "RJ00000002", "RJ00000005"), now.Add(-time.Hour))
	env.exec(t, `INSERT INTO work (id, primary_code, title) VALUES (2, 'RJ00000002', 'Example Work 2')`,
		`INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder')`,
		`INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability) VALUES (2, 1, 'local', 'available')`)

	firstVisit := env.rankingPage(t, env.adminID, list, nil)
	if firstVisit.Variant.ID != variant.ID || firstVisit.Baseline == nil || firstVisit.Baseline.Kind != "previous" || firstVisit.At != nil || firstVisit.Coverage != nil {
		t.Fatalf("first visit variant %+v baseline = %+v, at %v", firstVisit.Variant, firstVisit.Baseline, firstVisit.At)
	}
	if got, want := rankingChangeKinds(firstVisit), "03:reentered 02:down 05:new"; got != want {
		t.Fatalf("changes against previous = %q, want %q", got, want)
	}
	if len(firstVisit.Dropped) != 2 || firstVisit.Dropped[0].Code != "RJ00000001" || firstVisit.Dropped[0].PreviousRank != 2 || firstVisit.Dropped[1].Code != "RJ00000004" {
		t.Fatalf("dropped = %+v", firstVisit.Dropped)
	}
	if firstVisit.Counts.NotInLibrary != 2 || firstVisit.Items[1].Work == nil || !firstVisit.Items[1].InLibrary || firstVisit.Items[0].Work != nil {
		t.Fatalf("library state counts=%+v items=%+v", firstVisit.Counts, firstVisit.Items)
	}
	if firstVisit.Items[0].Fallback.Title != "Example Work 03" || firstVisit.Items[0].Fallback.Circle != "Example Circle" {
		t.Fatalf("text card = %+v", firstVisit.Items[0].Fallback)
	}
	if firstVisit.NextSnapshot != nil || firstVisit.PreviousSnapshot == nil {
		t.Fatalf("latest neighbors = previous %+v next %+v", firstVisit.PreviousSnapshot, firstVisit.NextSnapshot)
	}

	oldestID, _ := strconv.ParseInt(env.scalar(t, "SELECT MIN(id) FROM ranking_snapshot WHERE ranking_variant_id = ?", variant.ID).String, 10, 64)
	if code := env.markSeen(t, list, oldestID); code != http.StatusOK {
		t.Fatalf("seen = %d", code)
	}
	sinceVisit := env.rankingPage(t, env.adminID, list, url.Values{"compare": {"seen"}})
	if sinceVisit.Baseline == nil || sinceVisit.Baseline.Kind != "seen" || sinceVisit.Baseline.ID != oldestID {
		t.Fatalf("seen baseline = %+v", sinceVisit.Baseline)
	}
	if got, want := rankingChangeKinds(sinceVisit), "03:up 02:same 05:new"; got != want {
		t.Fatalf("changes since the visit = %q, want %q", got, want)
	}
	if sinceVisit.Items[0].Change.From == nil || *sinceVisit.Items[0].Change.From != 3 || sinceVisit.Items[0].Change.Delta != 2 {
		t.Fatalf("moved item = %+v", sinceVisit.Items[0].Change)
	}

	picked := env.rankingPage(t, env.adminID, list, url.Values{"compare": {strconv.FormatInt(oldestID, 10)}})
	if picked.Baseline == nil || picked.Baseline.Kind != "snapshot" || picked.Baseline.ID != oldestID {
		t.Fatalf("picked baseline = %+v", picked.Baseline)
	}
	for _, compare := range []string{"999999", "yesterday"} {
		invalid := env.request(t, env.adminID, http.MethodGet, "/api/rankings/x?compare="+compare, nil, env.server.getRanking, "id", strconv.FormatInt(list.ID, 10))
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("compare %s = %d", compare, invalid.Code)
		}
	}

	// A displayed snapshot older than the stored one leaves the state alone.
	env.markSeen(t, list, firstVisit.Snapshot.ID)
	env.markSeen(t, list, oldestID)
	if stored := env.scalar(t, "SELECT seen_snapshot_id FROM user_ranking_state WHERE user_id = ? AND ranking_variant_id = ?", env.adminID, variant.ID); stored.String != strconv.FormatInt(firstVisit.Snapshot.ID, 10) {
		t.Fatalf("seen snapshot = %v, want %d", stored, firstVisit.Snapshot.ID)
	}
	if seen := env.rankingVariant(t, list, "", ""); seen.Unseen {
		t.Fatalf("variant after seeing the latest = %+v", seen)
	}
}

func TestRankingOrdersKeepTheirOwnHistoryAndSeenState(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	list := env.addRankingList(t, ranking.ProviderDLsite, nil, "week", true)
	annual := env.addAnnualRankingList(t, 2025, false)
	if len(list.Variants) != 4 || len(annual.Variants) != 2 {
		t.Fatalf("orders = week %+v annual %+v", list.Variants, annual.Variants)
	}
	popular := env.rankingVariant(t, list, "", "")
	sales := env.rankingVariant(t, list, "", ranking.SortSales)
	newBySales := env.rankingVariant(t, list, ranking.ReleaseWindow30Days, ranking.SortSales)
	now := time.Now().UTC().Truncate(time.Second)
	env.recordVariant(t, popular, rankingItems("RJ00000001", "RJ00000002"), now.Add(-3*time.Hour))
	env.recordVariant(t, popular, rankingItems("RJ00000002", "RJ00000001"), now.Add(-2*time.Hour))
	env.recordVariant(t, sales, rankingItems("RJ00000003", "RJ00000001"), now.Add(-time.Hour))

	salesPage := env.rankingPage(t, env.adminID, list, url.Values{"sort": {"sale"}})
	if salesPage.Variant.ID != sales.ID || salesPage.Snapshot == nil || salesPage.PreviousSnapshot != nil || salesPage.Baseline != nil {
		t.Fatalf("sales page = variant %+v snapshot %+v previous %+v baseline %+v", salesPage.Variant, salesPage.Snapshot, salesPage.PreviousSnapshot, salesPage.Baseline)
	}
	// Statistics belong to the order: the sales order first held RJ00000001 an
	// hour ago, though the popularity order held it before.
	if got := rankingChangeKinds(salesPage); got != "03:same 01:same" || salesPage.Items[1].FirstSeenAt != formatWorkflowTimestamp(now.Add(-time.Hour)) {
		t.Fatalf("sales items = %q first seen %s", got, salesPage.Items[1].FirstSeenAt)
	}
	popularPage := env.rankingPage(t, env.adminID, list, nil)
	if popularPage.Variant.ID != popular.ID || rankingChangeKinds(popularPage) != "02:up 01:down" {
		t.Fatalf("popularity page = variant %+v changes %q", popularPage.Variant, rankingChangeKinds(popularPage))
	}
	empty := env.rankingPage(t, env.adminID, list, url.Values{"release": {"30d"}, "sort": {"sale"}})
	if empty.Variant.ID != newBySales.ID || empty.Snapshot != nil || len(empty.Items) != 0 {
		t.Fatalf("unpulled order = %+v", empty)
	}
	for _, attempt := range []struct {
		list  ranking.List
		query string
	}{{list, "sort=price"}, {list, "release=7d"}, {annual, "release=30d"}} {
		target := "/api/rankings/x?" + attempt.query
		if response := env.request(t, env.adminID, http.MethodGet, target, nil, env.server.getRanking, "id", strconv.FormatInt(attempt.list.ID, 10)); response.Code != http.StatusBadRequest {
			t.Fatalf("page %s of list %d = %d", attempt.query, attempt.list.ID, response.Code)
		}
		if response := env.request(t, env.adminID, http.MethodGet, "/api/rankings/x/snapshots?"+attempt.query, nil, env.server.listRankingSnapshots, "id", strconv.FormatInt(attempt.list.ID, 10)); response.Code != http.StatusBadRequest {
			t.Fatalf("timeline %s of list %d = %d", attempt.query, attempt.list.ID, response.Code)
		}
	}
	if timeline := env.rankingTimeline(t, list, "sort=sale"); len(timeline.Snapshots) != 1 || timeline.Snapshots[0].ID != salesPage.Snapshot.ID {
		t.Fatalf("sales timeline = %+v", timeline)
	}
	if timeline := env.rankingTimeline(t, list, ""); len(timeline.Snapshots) != 2 {
		t.Fatalf("popularity timeline = %+v", timeline)
	}

	// Seeing one order leaves the others unread, and a snapshot of another
	// list's order is refused.
	if code := env.markSeen(t, list, popularPage.Snapshot.ID); code != http.StatusOK {
		t.Fatalf("seen popularity = %d", code)
	}
	if code := env.markSeen(t, annual, salesPage.Snapshot.ID); code != http.StatusNotFound {
		t.Fatalf("seen through another list = %d", code)
	}
	seenPopular := env.rankingVariant(t, list, "", "")
	unseenSales := env.rankingVariant(t, list, "", ranking.SortSales)
	if seenPopular.Unseen || !unseenSales.Unseen {
		t.Fatalf("seen state = popularity %+v sales %+v", seenPopular, unseenSales)
	}
	if code := env.markSeen(t, list, salesPage.Snapshot.ID); code != http.StatusOK {
		t.Fatalf("seen sales = %d", code)
	}
	if states := env.scalar(t, "SELECT COUNT(*) FROM user_ranking_state WHERE user_id = ?", env.adminID); states.String != "2" {
		t.Fatalf("seen states = %s", states.String)
	}
}

func TestRankingHistoryReadsTheOrderInEffectAtATime(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	list := env.addRankingList(t, ranking.ProviderDLsite, nil, "day", true)
	variant := env.rankingVariant(t, list, "", "")
	base := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	env.recordVariant(t, variant, rankingItems("RJ00000001", "RJ00000002"), base)
	env.recordVariant(t, variant, rankingItems("RJ00000001", "RJ00000002"), base.Add(2*time.Hour))
	env.recordVariant(t, variant, rankingItems("RJ00000002", "RJ00000003"), base.Add(10*time.Hour))
	ids := []int64{}
	rows, err := env.db.Query("SELECT id FROM ranking_snapshot WHERE ranking_variant_id = ? ORDER BY pulled_at", variant.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	_ = rows.Close()
	at := func(value time.Time) url.Values { return url.Values{"at": {value.Format(time.RFC3339)}} }

	confirmed := env.rankingPage(t, env.adminID, list, at(base.Add(time.Hour)))
	if confirmed.Snapshot == nil || confirmed.Snapshot.ID != ids[0] || confirmed.Coverage == nil || confirmed.Coverage.State != "confirmed" {
		t.Fatalf("confirmed time = snapshot %+v coverage %+v", confirmed.Snapshot, confirmed.Coverage)
	}
	if confirmed.Baseline != nil || confirmed.NextSnapshot == nil || confirmed.NextSnapshot.ID != ids[1] || confirmed.PreviousSnapshot != nil {
		t.Fatalf("first snapshot neighbors = baseline %+v previous %+v next %+v", confirmed.Baseline, confirmed.PreviousSnapshot, confirmed.NextSnapshot)
	}
	// Between the last confirmation at +2h and the next pull at +10h no pull ran.
	gap := env.rankingPage(t, env.adminID, list, at(base.Add(5*time.Hour)))
	if gap.Snapshot.ID != ids[0] || gap.Coverage.State != "unpulled" || gap.Coverage.ConfirmedUntil == nil || *gap.Coverage.ConfirmedUntil != formatWorkflowTimestamp(base.Add(2*time.Hour)) {
		t.Fatalf("gap = snapshot %+v coverage %+v", gap.Snapshot, gap.Coverage)
	}
	// A history page compares with the order before it by default.
	later := env.rankingPage(t, env.adminID, list, at(base.Add(10*time.Hour)))
	if later.Snapshot.ID != ids[1] || later.Baseline == nil || later.Baseline.Kind != "previous" || later.Baseline.ID != ids[0] {
		t.Fatalf("later = snapshot %+v baseline %+v", later.Snapshot, later.Baseline)
	}
	if got, want := rankingChangeKinds(later), "02:up 03:new"; got != want {
		t.Fatalf("history changes = %q, want %q", got, want)
	}
	byTime := env.rankingPage(t, env.adminID, list, url.Values{"at": {base.Add(10 * time.Hour).Format(time.RFC3339)}, "compare": {base.Add(30 * time.Minute).Format(time.RFC3339)}})
	if byTime.Baseline == nil || byTime.Baseline.Kind != "snapshot" || byTime.Baseline.ID != ids[0] {
		t.Fatalf("compare by time = %+v", byTime.Baseline)
	}
	before := env.rankingPage(t, env.adminID, list, at(base.Add(-time.Hour)))
	if before.Snapshot != nil || before.Coverage.State != "before" || before.NextSnapshot == nil || before.NextSnapshot.ID != ids[0] || len(before.Items) != 0 {
		t.Fatalf("before the history = %+v", before)
	}
	if invalid := env.request(t, env.adminID, http.MethodGet, "/api/rankings/x?at=soon", nil, env.server.getRanking, "id", strconv.FormatInt(list.ID, 10)); invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid time = %d", invalid.Code)
	}

	page := env.rankingTimeline(t, list, "limit=1&from="+url.QueryEscape(base.Format(time.RFC3339)))
	if len(page.Snapshots) != 1 || page.Snapshots[0].ID != ids[0] || page.NextAfterID == nil || page.FirstPulledAt == nil {
		t.Fatalf("timeline page = %+v", page)
	}
	if rest := env.rankingTimeline(t, list, "afterId="+strconv.FormatInt(*page.NextAfterID, 10)); len(rest.Snapshots) != 1 || rest.Snapshots[0].ID != ids[1] || rest.NextAfterID != nil {
		t.Fatalf("next timeline page = %+v", rest)
	}
	if day := env.rankingTimeline(t, list, "from="+url.QueryEscape(base.Add(time.Hour).Format(time.RFC3339))+"&to="+url.QueryEscape(base.Add(9*time.Hour).Format(time.RFC3339))); len(day.Snapshots) != 0 {
		t.Fatalf("empty range = %+v", day)
	}
}

type fakeDLsiteRankings struct {
	options []dlsite.RankingOptions
}

func (rankings *fakeDLsiteRankings) FetchVoiceRanking(_ context.Context, options dlsite.RankingOptions) (dlsite.RankingResult, error) {
	rankings.options = append(rankings.options, options)
	result := dlsite.RankingResult{}
	for number := 50; number < 62; number++ {
		result.Items = append(result.Items, dlsite.RankingItem{Code: fmt.Sprintf("RJ%08d", number), Title: "Example Ranked Work", Maker: "Example Circle"})
	}
	return result, nil
}

func TestDLsiteRankingPullAsksForEachOrder(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	day := env.addRankingList(t, ranking.ProviderDLsite, nil, "day", true)
	env.exec(t, `UPDATE ranking_list SET depth = 10 WHERE id = `+strconv.FormatInt(day.ID, 10))
	day = env.rankingList(t, day.ID)
	annual := env.addAnnualRankingList(t, 2025, false)
	total := env.addRankingList(t, ranking.ProviderDLsite, nil, "total", true)
	if len(total.Variants) != 2 {
		t.Fatalf("all-time orders = %+v", total.Variants)
	}
	rankings := &fakeDLsiteRankings{}
	puller := rankingPuller{server: env.server, dlsite: rankings}
	for _, list := range []ranking.List{day, annual, total} {
		for _, variant := range list.Variants {
			pull, err := puller.Pull(context.Background(), list, variant)
			if err != nil {
				t.Fatal(err)
			}
			if len(pull.Items) != min(list.Depth, 12) || pull.Items[0].Code != "RJ00000050" {
				t.Fatalf("pull of %d = %+v", list.ID, pull.Items)
			}
		}
	}
	got := []string{}
	for _, options := range rankings.options {
		got = append(got, fmt.Sprintf("%s:%d:%s/%s", options.Period, options.Year, options.ReleaseWindow, options.Sort))
	}
	want := "day:0:/,day:0:30d/,day:0:/sale,day:0:30d/sale,year:2025:/,year:2025:/sale,total:0:/,total:0:/sale"
	if strings.Join(got, ",") != want {
		t.Fatalf("requested orders = %s, want %s", strings.Join(got, ","), want)
	}
}

func TestRankingDispatchQueuesOneRunPerProviderAndSource(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	ctx := context.Background()
	env.exec(t,
		`INSERT INTO file_source (id, code, display_name, source_type, enabled) VALUES
			(8, 'remote_a', 'Example Remote A', 'kikoeru_compatible', 1),
			(9, 'remote_b', 'Example Remote B', 'kikoeru_compatible_number178', 1),
			(10, 'remote_c', 'Example Remote C', 'kikoeru_compatible', 0)`,
		`INSERT INTO file_source_endpoint (file_source_id, base_url, api_url) VALUES
			(8, 'https://a.example.invalid', 'https://a.example.invalid/api'),
			(9, 'https://b.example.invalid', 'https://b.example.invalid/api'),
			(10, 'https://c.example.invalid', 'https://c.example.invalid/api')`,
	)
	past := formatWorkflowTimestamp(time.Now().UTC().Add(-time.Minute))
	for _, list := range []ranking.List{
		env.addRankingList(t, ranking.ProviderDLsite, nil, "day", true),
		env.addRankingList(t, ranking.ProviderDLsite, nil, "week", true),
		env.addRankingList(t, ranking.ProviderRemote, 8, "", true),
		env.addRankingList(t, ranking.ProviderRemote, 9, "", true),
		env.addRankingList(t, ranking.ProviderRemote, 10, "", true),
	} {
		env.exec(t, `UPDATE ranking_list SET next_pull_at = '`+past+`' WHERE id = `+strconv.FormatInt(list.ID, 10))
	}
	if err := env.server.rankings.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	dispatchers := map[string]workflowTriggerRecord{}
	for _, code := range []string{ranking.DLsiteWorkflowCode, ranking.RemoteWorkflowCode} {
		id, _ := strconv.ParseInt(env.scalar(t, `SELECT trigger.id FROM workflow_trigger AS trigger
			INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
			WHERE definition.code = ? AND trigger.trigger_type = 'schedule'`, code).String, 10, 64)
		trigger, err := env.server.loadWorkflowTrigger(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if trigger.NextRunAt == nil || *trigger.NextRunAt > formatWorkflowTimestamp(time.Now().UTC()) {
			t.Fatalf("%s dispatcher is not due: %v", code, trigger.NextRunAt)
		}
		if err := env.server.rankings.Dispatch(ctx, code, trigger.ID); err != nil {
			t.Fatal(err)
		}
		dispatchers[code] = trigger
	}
	rows, err := env.db.Query(`SELECT run.workflow_code, COALESCE(json_extract(run.input_json, '$.source_id'), 0), job.resource_key, run.trigger_id
		FROM workflow_run AS run INNER JOIN workflow_job AS job ON job.workflow_run_id = run.id ORDER BY run.id`)
	if err != nil {
		t.Fatal(err)
	}
	runs := []string{}
	for rows.Next() {
		var code, resourceKey string
		var sourceID, triggerID int64
		if err := rows.Scan(&code, &sourceID, &resourceKey, &triggerID); err != nil {
			t.Fatal(err)
		}
		if triggerID != dispatchers[code].ID {
			t.Fatalf("run of %s has trigger %d", code, triggerID)
		}
		runs = append(runs, code+":"+strconv.FormatInt(sourceID, 10)+":"+resourceKey)
	}
	_ = rows.Close()
	want := []string{
		ranking.DLsiteWorkflowCode + ":0:metadata:provider",
		ranking.RemoteWorkflowCode + ":8:" + sourceResourceKey("https://a.example.invalid/api"),
		ranking.RemoteWorkflowCode + ":9:" + sourceResourceKey("https://b.example.invalid/api"),
	}
	if strings.Join(runs, ",") != strings.Join(want, ",") {
		t.Fatalf("runs = %v, want %v", runs, want)
	}
	// While each target's run is active, the dispatchers wait for a later due list.
	for code := range dispatchers {
		if next := env.scalar(t, "SELECT next_run_at FROM workflow_trigger WHERE id = ?", dispatchers[code].ID); next.Valid {
			t.Fatalf("%s dispatcher next run while its runs are active = %v", code, next)
		}
	}
	// A manual refresh while a target's run is queued joins that run.
	results, err := env.server.rankings.RequestPulls(ctx, nil, env.adminID, "manual_run")
	if err != nil || len(results) != 3 {
		t.Fatalf("manual refresh = %+v %v", results, err)
	}
	if count := env.scalar(t, "SELECT COUNT(*) FROM workflow_run"); count.String != "3" {
		t.Fatalf("runs after the manual refresh = %s", count.String)
	}
	// The dispatchers are scheduled here, not on the Workflows page.
	id := strconv.FormatInt(dispatchers[ranking.DLsiteWorkflowCode].ID, 10)
	if response := env.request(t, env.adminID, http.MethodDelete, "/api/workflow-triggers/"+id, nil, env.server.deleteWorkflowTrigger, "id", id); response.Code != http.StatusConflict {
		t.Fatalf("delete dispatcher = %d", response.Code)
	}
	update := map[string]any{"workflowDefinitionId": dispatchers[ranking.DLsiteWorkflowCode].WorkflowDefinitionID, "triggerType": "schedule", "displayName": "Paused", "enabled": false, "scheduleJson": "{}", "configJson": "{}"}
	if response := env.request(t, env.adminID, http.MethodPut, "/api/workflow-triggers/"+id, update, env.server.updateWorkflowTrigger, "id", id); response.Code != http.StatusConflict {
		t.Fatalf("pause dispatcher = %d %s", response.Code, response.Body.String())
	}
}

func TestRemoteRankingPullSkipsCodelessWorksAndProxiesCovers(t *testing.T) {
	t.Parallel()
	remoteServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/recommender/popular" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(kikoeru.WorksPage{Works: []kikoeru.Work{
			{ID: 21, SourceID: "RJ00000020", Title: "Example Popular 20", ThumbnailCoverURL: "http://192.0.2.10/covers/20.jpg", Circle: &kikoeru.Circle{Name: "Example Circle"}},
			{ID: 22, Title: "Example without a code"},
			{ID: 23, SourceID: "RJ00000021", Title: "Example Popular 21"},
		}})
	}))
	defer remoteServer.Close()
	env := newSubscriptionTestEnv(t)
	env.exec(t, `INSERT INTO file_source (id, code, display_name, source_type, enabled) VALUES (8, 'remote_example', 'Example Remote', 'kikoeru_compatible', 1)`)
	if _, err := env.db.Exec(`INSERT INTO file_source_endpoint (file_source_id, base_url, api_url) VALUES (8, ?, ?)`, remoteServer.URL, remoteServer.URL); err != nil {
		t.Fatal(err)
	}
	list := env.addRankingList(t, ranking.ProviderRemote, 8, "", true)
	if len(list.Variants) != 1 {
		t.Fatalf("remote orders = %+v", list.Variants)
	}
	pull, err := rankingPuller{server: env.server}.Pull(context.Background(), list, list.Variants[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(pull.Items) != 2 || pull.SkippedWithoutCode != 1 || pull.Items[0].Maker != "Example Circle" || pull.Items[0].RemoteWorkID != 21 {
		t.Fatalf("pull = %+v", pull)
	}
	env.record(t, list, pull, time.Now().UTC())
	page := env.rankingPage(t, env.adminID, list, nil)
	cover := page.Items[0].Fallback.CoverURL
	if !strings.HasPrefix(cover, "/api/remote-sources/8/images/") || strings.Contains(cover, "192.0.2.10") {
		t.Fatalf("cover = %q", cover)
	}

	env.exec(t, `UPDATE file_source SET enabled = 0 WHERE id = 8`)
	if _, err := (rankingPuller{server: env.server}).Pull(context.Background(), list, list.Variants[0]); !errors.Is(err, ranking.ErrSourceUnavailable) {
		t.Fatalf("disabled source pull = %v", err)
	}
	if page := env.rankingPage(t, env.adminID, list, nil); len(page.Items) != 2 || page.List.SourceAvailable {
		t.Fatalf("the last snapshot of a disabled source = %+v available %v", page.Items, page.List.SourceAvailable)
	}
}

func TestRankingConfigurationNeedsMetadataSync(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	if err := env.server.rankings.EnsureDispatchers(context.Background()); err != nil {
		t.Fatal(err)
	}
	contributor := env.addUser(t, "ranking-contributor", "contributor")
	viewer := env.addUser(t, "ranking-viewer", "user")

	for _, attempt := range []struct {
		method, target string
		handler        func(http.ResponseWriter, *http.Request)
	}{
		{http.MethodPost, "/api/rankings", env.server.createRanking},
		{http.MethodPost, "/api/rankings/refresh", env.server.runRankingRefresh},
		{http.MethodPut, "/api/rankings/retention", env.server.updateRankingRetention},
	} {
		if response := env.request(t, contributor, attempt.method, attempt.target, map[string]any{"provider": "dlsite", "period": "day"}, attempt.handler); response.Code != http.StatusForbidden {
			t.Fatalf("contributor %s %s = %d", attempt.method, attempt.target, response.Code)
		}
	}
	for _, invalid := range []map[string]any{
		{"provider": "dlsite", "period": "day", "refreshIntervalMinutes": 10},
		{"provider": "dlsite", "period": "total", "refreshIntervalMinutes": 600},
		{"provider": "dlsite", "period": "quarter"},
	} {
		if response := env.request(t, env.adminID, http.MethodPost, "/api/rankings", invalid, env.server.createRanking); response.Code != http.StatusBadRequest {
			t.Fatalf("create %v = %d", invalid, response.Code)
		}
	}
	type createdBody struct {
		List  ranking.List `json:"list"`
		RunID int64        `json:"runId"`
	}
	create := func(request map[string]any) createdBody {
		t.Helper()
		response := env.request(t, env.adminID, http.MethodPost, "/api/rankings", request, env.server.createRanking)
		if response.Code != http.StatusCreated {
			t.Fatalf("create %v = %d %s", request, response.Code, response.Body.String())
		}
		var body createdBody
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	body := create(map[string]any{"provider": "dlsite", "period": "day"})
	if body.RunID <= 0 || body.List.Depth != ranking.DefaultDepth || body.List.RefreshIntervalMinutes != 60 || !body.List.AutoRefresh || !body.List.PullRequested || len(body.List.Variants) != 4 {
		t.Fatalf("created = %+v", body)
	}
	if run := env.scalar(t, "SELECT workflow_code FROM workflow_run WHERE id = ?", body.RunID); run.String != ranking.DLsiteWorkflowCode {
		t.Fatalf("first pull run = %v", run)
	}
	if allTime := create(map[string]any{"provider": "dlsite", "period": "total"}); allTime.List.RefreshIntervalMinutes != 7*24*60 || len(allTime.List.Variants) != 2 {
		t.Fatalf("all-time list = %+v", allTime.List)
	}
	duplicate := env.request(t, env.adminID, http.MethodPost, "/api/rankings", map[string]any{"provider": "dlsite", "period": "day"}, env.server.createRanking)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate = %d", duplicate.Code)
	}
	id := strconv.FormatInt(body.List.ID, 10)
	if response := env.request(t, env.adminID, http.MethodPatch, "/api/rankings/"+id, map[string]any{"refreshIntervalMinutes": 2 * 24 * 60}, env.server.updateRanking, "id", id); response.Code != http.StatusBadRequest {
		t.Fatalf("interval above the 24-hour range = %d", response.Code)
	}
	updated := env.request(t, env.adminID, http.MethodPatch, "/api/rankings/"+id, map[string]any{"refreshIntervalMinutes": 20, "depth": 50}, env.server.updateRanking, "id", id)
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), `"refreshIntervalMinutes":20`) {
		t.Fatalf("update = %d %s", updated.Code, updated.Body.String())
	}
	if response := env.request(t, contributor, http.MethodPatch, "/api/rankings/"+id, map[string]any{"enabled": false}, env.server.updateRanking, "id", id); response.Code != http.StatusForbidden {
		t.Fatalf("contributor update = %d", response.Code)
	}
	if response := env.request(t, env.adminID, http.MethodPatch, "/api/rankings/"+id, map[string]any{"enabled": false}, env.server.updateRanking, "id", id); response.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", response.Code, response.Body.String())
	}
	env.exec(t, `UPDATE ranking_list SET enabled = 0`)

	var overview rankingOverview
	listed := env.request(t, viewer, http.MethodGet, "/api/rankings", nil, env.server.listRankings)
	if err := json.Unmarshal(listed.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if len(overview.Lists) != 0 || len(overview.Workflows) != 2 || overview.Retention.FullDays != 30 || overview.Retention.DailyDays != 365 || overview.CurrentYear < 2026 {
		t.Fatalf("viewer overview = %+v", overview)
	}
	if response := env.request(t, viewer, http.MethodGet, "/api/rankings/"+id, nil, env.server.getRanking, "id", id); response.Code != http.StatusNotFound {
		t.Fatalf("viewer disabled list = %d", response.Code)
	}
	if response := env.request(t, env.adminID, http.MethodPut, "/api/rankings/retention", map[string]any{"fullDays": 30, "dailyDays": 7}, env.server.updateRankingRetention); response.Code != http.StatusBadRequest {
		t.Fatalf("daily retention shorter than the full one = %d", response.Code)
	}
	if response := env.request(t, env.adminID, http.MethodPut, "/api/rankings/retention", map[string]any{"fullDays": 14, "dailyDays": 0}, env.server.updateRankingRetention); response.Code != http.StatusOK {
		t.Fatalf("keep daily forever = %d %s", response.Code, response.Body.String())
	}
	if retention := env.server.rankingRetention(context.Background()); retention != (ranking.Retention{FullDays: 14, DailyDays: 0}) {
		t.Fatalf("retention = %+v", retention)
	}
	if response := env.request(t, env.adminID, http.MethodDelete, "/api/rankings/"+id, nil, env.server.deleteRanking, "id", id); response.Code != http.StatusOK {
		t.Fatalf("delete = %d", response.Code)
	}
	if orders := env.scalar(t, "SELECT COUNT(*) FROM ranking_variant WHERE ranking_list_id = ?", body.List.ID); orders.String != "0" {
		t.Fatalf("orders of a deleted list = %s", orders.String)
	}
}

func TestDemoRankingsShowHistoryAndRefuseChanges(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{Mode: config.ModeDemo})
	env := subscriptionTestEnv{db: db, server: server, adminID: insertWorkflowGraphAPIUser(t, db, "demo-ranking-admin")}

	var overview rankingOverview
	if response := env.request(t, env.adminID, http.MethodGet, "/api/rankings", nil, server.listRankings); json.Unmarshal(response.Body.Bytes(), &overview) != nil || !overview.Demo || len(overview.Lists) != 5 {
		t.Fatalf("demo overview = %+v", overview)
	}
	if day := overview.Lists[0]; len(day.Variants) != 4 || !day.Variants[0].Unseen || day.Variants[1].Unseen {
		t.Fatalf("demo day orders = %+v", day.Variants)
	}
	latest := env.rankingPage(t, env.adminID, ranking.List{ID: 1}, nil)
	if !latest.Demo || latest.Snapshot == nil || latest.PreviousSnapshot == nil || latest.Baseline == nil || latest.Baseline.Kind != "seen" || latest.Counts.New == 0 {
		t.Fatalf("demo latest = %+v", latest)
	}
	history := env.rankingPage(t, env.adminID, ranking.List{ID: 1}, url.Values{"at": {"2026-10-13T12:00:00Z"}})
	if history.Snapshot == nil || history.Snapshot.ID != latest.PreviousSnapshot.ID || history.Coverage == nil || history.Coverage.State != "confirmed" || history.NextSnapshot == nil {
		t.Fatalf("demo history = %+v", history)
	}
	sales := env.rankingPage(t, env.adminID, ranking.List{ID: 1}, url.Values{"release": {"30d"}, "sort": {"sale"}})
	if sales.Variant.ReleaseWindow != "30d" || sales.Variant.Sort != "sale" || sales.Snapshot == nil || sales.Snapshot.ID == latest.Snapshot.ID || sales.Items[0].Code == latest.Items[0].Code {
		t.Fatalf("demo order = variant %+v snapshot %+v", sales.Variant, sales.Snapshot)
	}
	if response := env.request(t, env.adminID, http.MethodGet, "/api/rankings/3?release=30d", nil, server.getRanking, "id", "3"); response.Code != http.StatusBadRequest {
		t.Fatalf("demo annual new releases = %d", response.Code)
	}
	if snapshots := env.rankingTimeline(t, ranking.List{ID: 1}, "sort=sale"); len(snapshots.Snapshots) != 3 || !snapshots.Demo {
		t.Fatalf("demo timeline = %+v", snapshots)
	}
	for _, attempt := range []struct {
		method, target string
		handler        func(http.ResponseWriter, *http.Request)
	}{
		{http.MethodPost, "/api/rankings", server.createRanking},
		{http.MethodPatch, "/api/rankings/1", server.updateRanking},
		{http.MethodDelete, "/api/rankings/1", server.deleteRanking},
		{http.MethodPost, "/api/rankings/refresh", server.runRankingRefresh},
		{http.MethodPut, "/api/rankings/retention", server.updateRankingRetention},
		{http.MethodPost, "/api/rankings/1/metadata-sync", server.createRankingMetadataSyncRun},
		{http.MethodPost, "/api/rankings/1/source-check", server.createRankingSourceCheckRun},
	} {
		if response := env.request(t, env.adminID, attempt.method, attempt.target, map[string]any{}, attempt.handler, "id", "1"); response.Code != http.StatusForbidden {
			t.Fatalf("demo %s %s = %d", attempt.method, attempt.target, response.Code)
		}
	}
}
