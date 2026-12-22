package ranking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

func TestPullsRecordSnapshotsOnlyWhenTheOrderChanges(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	list := env.addList(t, ProviderDLsite, nil, "day", true)
	variant := env.variant(t, list, "", "")
	now := time.Now().UTC().Truncate(time.Second)

	first := env.recordVariant(t, variant, pulled("RJ00000001", "RJ00000002", "RJ00000003"), now.Add(-4*time.Hour))
	if !first.Changed || first.New != 3 {
		t.Fatalf("first pull = %+v", first)
	}
	same := env.recordVariant(t, variant, pulled("RJ00000001", "RJ00000002", "RJ00000003"), now.Add(-3*time.Hour))
	if same.Changed || same.New != 0 {
		t.Fatalf("identical pull = %+v", same)
	}
	// An unchanged order moves the snapshot's confirmation instead of adding one.
	if confirmed := env.scalar(t, "SELECT confirmed_until FROM ranking_snapshot WHERE ranking_variant_id = ?", variant.ID); confirmed.String != sqlutil.Timestamp(now.Add(-3*time.Hour)) {
		t.Fatalf("confirmed until = %v", confirmed)
	}
	moved := env.recordVariant(t, variant, pulled("RJ00000002", "RJ00000004", "RJ00000001"), now.Add(-2*time.Hour))
	if !moved.Changed || moved.New != 1 || moved.Dropped != 1 || moved.Reentered != 0 {
		t.Fatalf("changed pull = %+v", moved)
	}
	back := env.recordVariant(t, variant, pulled("RJ00000003", "RJ00000002", "RJ00000001"), now.Add(-time.Hour))
	if back.New != 0 || back.Reentered != 1 || back.Dropped != 1 {
		t.Fatalf("re-entry pull = %+v", back)
	}

	if snapshots := env.scalar(t, "SELECT COUNT(*) FROM ranking_snapshot WHERE ranking_variant_id = ?", variant.ID); snapshots.String != "3" {
		t.Fatalf("snapshots = %s, want 3 (the identical pull adds none)", snapshots.String)
	}
	var streak, firstSeen string
	var best, appearances int
	if err := env.db.QueryRow(`
		SELECT streak_started_at, first_seen_at, best_rank, appearances FROM ranking_entry WHERE ranking_variant_id = ? AND primary_code = 'RJ00000003'
	`, variant.ID).Scan(&streak, &firstSeen, &best, &appearances); err != nil {
		t.Fatal(err)
	}
	if streak != sqlutil.Timestamp(now.Add(-time.Hour)) || firstSeen != sqlutil.Timestamp(now.Add(-4*time.Hour)) || best != 1 || appearances != 2 {
		t.Fatalf("re-entered entry streak=%s first=%s best=%d appearances=%d", streak, firstSeen, best, appearances)
	}
	if lastPulled := env.scalar(t, "SELECT last_pulled_at FROM ranking_variant WHERE id = ?", variant.ID); lastPulled.String != sqlutil.Timestamp(now.Add(-time.Hour)) {
		t.Fatalf("last pulled = %v", lastPulled)
	}
	if works := env.scalar(t, "SELECT COUNT(*) FROM work"); works.String != "0" {
		t.Fatalf("ranking pulls created %s works", works.String)
	}
}

func TestPullRunTakesTheListsDueWhenItStarts(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	if err := env.store.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.RequestPulls(ctx, nil, env.userID, "manual_run"); !errors.Is(err, ErrNothingToPull) {
		t.Fatalf("refresh without lists = %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	past, soon := sqlutil.Timestamp(now.Add(-time.Minute)), sqlutil.Timestamp(now.Add(time.Hour))
	due := env.addList(t, ProviderDLsite, nil, "day", true)
	waiting := env.addList(t, ProviderDLsite, nil, "week", true)
	requested := env.addList(t, ProviderDLsite, nil, "month", true)
	off := env.addList(t, ProviderDLsite, nil, "total", false)
	env.exec(t,
		`UPDATE ranking_list SET refresh_interval_minutes = 30, next_pull_at = '`+past+`' WHERE id = `+strconv.FormatInt(due.ID, 10),
		`UPDATE ranking_list SET refresh_interval_minutes = 360, next_pull_at = '`+soon+`' WHERE id = `+strconv.FormatInt(waiting.ID, 10),
		`UPDATE ranking_list SET auto_refresh = 0, next_pull_at = NULL, pull_requested_at = '`+past+`' WHERE id = `+strconv.FormatInt(requested.ID, 10),
		`UPDATE ranking_list SET next_pull_at = '`+past+`' WHERE id = `+strconv.FormatInt(off.ID, 10),
	)
	queued, err := env.store.Enqueue(ctx, Target{Provider: ProviderDLsite}, workflow.RunTrigger{Type: "schedule"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	again, err := env.store.Enqueue(ctx, Target{Provider: ProviderDLsite}, workflow.RunTrigger{Type: "manual"}, env.userID)
	if !errors.Is(err, ErrRunActive) || again.RunID != queued.RunID {
		t.Fatalf("second pull = %+v %v", again, err)
	}
	// The waiting list becomes due while the run waits for the provider.
	env.exec(t, `UPDATE ranking_list SET next_pull_at = '`+past+`' WHERE id = `+strconv.FormatInt(waiting.ID, 10))
	job := env.claim(t)
	failingOrder := env.variant(t, requested, ReleaseWindow30Days, "")
	puller := &fakePuller{
		pulls:       map[int64]Pull{due.ID: pulled("RJ00000010", "RJ00000011"), requested.ID: pulled("RJ00000012")},
		errs:        map[int64]error{waiting.ID: errors.New("example provider failure")},
		variantErrs: map[int64]error{failingOrder.ID: errors.New("example order failure")},
	}
	if err := env.store.RunPull(ctx, job.lease, job.payload, puller, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	// Each list is pulled in every one of its orders.
	if got := len(puller.seen); got != 12 {
		t.Fatalf("pulled orders = %v, want the four orders of the due, newly due, and requested lists", puller.seen)
	}
	if status := env.scalar(t, "SELECT status FROM workflow_run WHERE id = ?", queued.RunID); status.String != "partial" {
		t.Fatalf("run status = %v", status)
	}
	type schedule struct {
		next, requested sql.NullString
		failures        int
		status          string
	}
	read := func(id int64) schedule {
		var value schedule
		if err := env.db.QueryRow("SELECT next_pull_at, pull_requested_at, failure_count, last_status FROM ranking_list WHERE id = ?", id).Scan(&value.next, &value.requested, &value.failures, &value.status); err != nil {
			t.Fatal(err)
		}
		return value
	}
	if got := read(due.ID); got.next.String != sqlutil.Timestamp(now.Add(30*time.Minute)) || got.failures != 0 || got.status != "succeeded" {
		t.Fatalf("due list = %+v", got)
	}
	if got := read(waiting.ID); got.next.String != sqlutil.Timestamp(now.Add(time.Hour)) || got.failures != 1 || got.status != "failed" {
		t.Fatalf("failed list = %+v", got)
	}
	if got := read(requested.ID); got.next.Valid || got.requested.Valid || got.failures != 1 || got.status != "partial" {
		t.Fatalf("partly failed list = %+v", got)
	}
	if got := read(off.ID); got.status != "" || got.next.String != past {
		t.Fatalf("switched-off list = %+v", got)
	}
	// One failed order keeps its last snapshot; the other orders are recorded.
	statuses := env.scalar(t, `SELECT group_concat(release_window || '/' || sort || '=' || last_status, ',') FROM (
		SELECT * FROM ranking_variant WHERE ranking_list_id = ? ORDER BY sort, release_window)`, requested.ID)
	if statuses.String != "/=succeeded,30d/=failed,/sale=succeeded,30d/sale=succeeded" {
		t.Fatalf("order statuses = %s", statuses.String)
	}
	if snapshots := env.scalar(t, `SELECT COUNT(*) FROM ranking_snapshot AS snapshot
		INNER JOIN ranking_variant AS variant ON variant.id = snapshot.ranking_variant_id WHERE variant.ranking_list_id = ?`, requested.ID); snapshots.String != "3" {
		t.Fatalf("snapshots of the partly failed list = %s", snapshots.String)
	}
	// The dispatcher's next run is the earliest due list.
	next := env.scalar(t, `SELECT trigger.next_run_at FROM workflow_trigger AS trigger
		INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
		WHERE definition.code = ?`, DLsiteWorkflowCode)
	if next.String != sqlutil.Timestamp(now.Add(30*time.Minute)) {
		t.Fatalf("dispatcher next run = %v", next)
	}
}

func TestAnnualListFinalizesWhenEveryOrderHasTheFinalPull(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	list := env.addAnnualList(t, 2026, true)
	env.exec(t, `UPDATE ranking_list SET follow_current_year = 1, pull_requested_at = '2027-01-01 00:00:00' WHERE id = `+strconv.FormatInt(list.ID, 10))
	sales := env.variant(t, list, "", SortSales)
	puller := &fakePuller{pulls: map[int64]Pull{list.ID: pulled("RJ00000020", "RJ00000021")}}

	// 23:00 on 2 January in Japan: the year is still being settled, so the
	// next pull is the final one on 3 January rather than a week later.
	env.runPull(t, puller, time.Date(2027, time.January, 2, 14, 0, 0, 0, time.UTC))
	if pulled := env.list(t, list.ID); pulled.FinalAt != nil || pulled.NextPullAt == nil || *pulled.NextPullAt != "2027-01-02 15:00:00" {
		t.Fatalf("list before 3 January = %+v, want the final pull at midnight in Japan", pulled)
	}
	// A final pull with one order failing leaves the year open and retries.
	finalPull := time.Date(2027, time.January, 2, 15, 0, 0, 0, time.UTC)
	puller.variantErrs = map[int64]error{sales.ID: errors.New("example provider failure")}
	env.runPull(t, puller, finalPull)
	if partial := env.list(t, list.ID); partial.FinalAt != nil || partial.LastStatus != "partial" || partial.NextPullAt == nil || *partial.NextPullAt != "2027-01-02 16:00:00" {
		t.Fatalf("partly failed final pull = %+v", partial)
	}
	puller.variantErrs = nil
	runID := env.runPull(t, puller, finalPull.Add(time.Hour))
	finished := env.list(t, list.ID)
	if finished.FinalAt == nil || finished.NextPullAt != nil {
		t.Fatalf("finalized list = %+v", finished)
	}
	for _, variant := range finished.Variants {
		if variant.LastStatus != "succeeded" || variant.LastPulledAt == nil || *variant.LastPulledAt < sqlutil.Timestamp(finalPull) {
			t.Fatalf("order without the final pull = %+v", variant)
		}
	}
	var summary RunResult
	if err := json.Unmarshal([]byte(env.scalar(t, "SELECT summary_json FROM workflow_run WHERE id = ?", runID).String), &summary); err != nil {
		t.Fatal(err)
	}
	if len(summary.Lists) != 2 || !summary.Lists[0].Final || !summary.Lists[1].Final || summary.Status != "succeeded" {
		t.Fatalf("final run = %+v", summary)
	}
	var depth, interval, orders int
	var autoRefresh, follow bool
	var requested sql.NullString
	if err := env.db.QueryRow(`SELECT depth, auto_refresh, refresh_interval_minutes, follow_current_year, pull_requested_at,
		(SELECT COUNT(*) FROM ranking_variant WHERE ranking_list_id = ranking_list.id)
		FROM ranking_list WHERE period = 'year' AND year = 2027`).Scan(&depth, &autoRefresh, &interval, &follow, &requested, &orders); err != nil {
		t.Fatal(err)
	}
	if depth != 50 || !autoRefresh || interval != 10080 || !follow || !requested.Valid || orders != 2 {
		t.Fatalf("followed year = depth %d auto %v interval %d follow %v requested %v orders %d", depth, autoRefresh, interval, follow, requested, orders)
	}
	autoRefresh = true
	if _, err := finished.Updated(ListUpdate{AutoRefresh: &autoRefresh}, time.Now()); err == nil {
		t.Fatal("a finalized list accepted a schedule")
	}

	// A past year is pulled once and finalized at once.
	past := env.addAnnualList(t, 2020, false)
	if outcome := env.record(t, past, pulled("RJ00000030"), time.Now().UTC()); !outcome.Final {
		t.Fatalf("past year pull = %+v", outcome)
	}
	// Re-pulling a finalized list with the same order adds no snapshot.
	env.record(t, past, pulled("RJ00000030"), time.Now().UTC())
	if count := env.scalar(t, "SELECT COUNT(*) FROM ranking_snapshot WHERE ranking_variant_id = ?", env.variant(t, past, "", "").ID); count.String != "1" {
		t.Fatalf("finalized snapshots = %s", count.String)
	}
}

func TestPastAnnualListFinalizesWithoutAddingTheYearInProgress(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	ctx := context.Background()
	now := time.Now().UTC()
	request, err := NormalizeListRequest(ListRequest{Provider: ProviderDLsite, Period: "year", Year: 2020}, now)
	if err != nil {
		t.Fatal(err)
	}
	id, err := env.store.AddList(ctx, request, now)
	if err != nil {
		t.Fatal(err)
	}
	past := env.list(t, id)
	follow := true
	if _, err := past.Updated(ListUpdate{FollowCurrentYear: &follow}, now); err == nil {
		t.Fatal("a past year accepted following the current year")
	}
	if outcome := env.record(t, past, pulled("RJ00000030"), now); !outcome.Final {
		t.Fatalf("past year pull = %+v", outcome)
	}
	if count := env.scalar(t, "SELECT COUNT(*) FROM ranking_list WHERE period = 'year' AND year <> 2020"); count.String != "0" {
		t.Fatalf("a finalized past year added %s lists", count.String)
	}
}
