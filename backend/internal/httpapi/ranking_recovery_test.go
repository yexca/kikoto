package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/ranking"
)

type rankingPullerFunc func(context.Context, ranking.List, ranking.Variant) (ranking.Pull, error)

func (pull rankingPullerFunc) Pull(ctx context.Context, list ranking.List, variant ranking.Variant) (ranking.Pull, error) {
	return pull(ctx, list, variant)
}

func TestRankingFirstPullCancellationRetainsOnlyAutomaticSchedule(t *testing.T) {
	t.Parallel()
	for _, automatic := range []bool{false, true} {
		t.Run(strconv.FormatBool(automatic), func(t *testing.T) {
			env := newSubscriptionTestEnv(t)
			ctx := context.Background()
			if err := env.server.rankings.EnsureDispatchers(ctx); err != nil {
				t.Fatal(err)
			}
			list := env.insertRankingList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
				VALUES('dlsite','day',?,60,'2000-01-01 00:00:00')`, automatic)
			runs, err := env.server.rankings.RequestPulls(ctx, []int64{list.ID}, env.adminID, "ranking_added")
			if err != nil || len(runs) != 1 {
				t.Fatalf("queue: %+v %v", runs, err)
			}
			id := strconv.FormatInt(runs[0].RunID, 10)
			response := env.request(t, env.adminID, http.MethodPost, "/api/workflow-runs/"+id+"/cancel", nil,
				env.server.cancelWorkflowRun, "id", id)
			if response.Code != http.StatusOK {
				t.Fatalf("cancel = %d %s", response.Code, response.Body.String())
			}
			current := env.rankingList(t, list.ID)
			if current.PullRequested {
				t.Error("the cancelled first request remains pending")
			}
			next := env.scalar(t, `SELECT trigger.next_run_at FROM workflow_trigger AS trigger
				JOIN workflow_definition AS definition ON definition.id=trigger.workflow_definition_id
				WHERE definition.code=?`, ranking.DLsiteWorkflowCode)
			if automatic {
				if current.NextPullAt == nil || !next.Valid || next.String <= formatWorkflowTimestamp(time.Now().UTC()) {
					t.Fatalf("the automatic list has no future dispatch after cancellation: list=%+v dispatcher=%v", current, next)
				}
			} else if current.NextPullAt != nil || next.Valid {
				t.Fatalf("cancelling a manual pull scheduled another one: list=%+v dispatcher=%v", current, next)
			}
		})
	}
}

// A first pull interrupted before it took its lists consumed nothing: startup
// keeps its request, and the dispatcher retries the target after the retry
// delay.
func TestRankingStartupSettlesAnInterruptedFirstPullSchedule(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	ctx := context.Background()
	list := env.insertRankingList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	if _, err := env.server.rankings.RequestPulls(ctx, []int64{list.ID}, env.adminID, "ranking_added"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := env.server.claimNextQueuedWorkflowJob(ctx, "interrupted-ranking-runner"); err != nil || !ok {
		t.Fatalf("claim = %v %v", ok, err)
	}
	before := env.rankingList(t, list.ID)
	if _, err := env.server.settleInterruptedWorkflowRuns(ctx, "example restart"); err != nil {
		t.Fatal(err)
	}
	env.server.rankings.SettleEndedPulls(ctx)
	if err := env.server.rankings.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	current := env.rankingList(t, list.ID)
	if !current.PullRequested || (before.NextPullAt == nil) != (current.NextPullAt == nil) ||
		(before.NextPullAt != nil && *before.NextPullAt != *current.NextPullAt) {
		t.Fatalf("the interrupted first pull consumed its request or due pull: before %+v, after %+v", before, current)
	}
	now := time.Now().UTC()
	next := env.scalar(t, `SELECT trigger.next_run_at FROM workflow_trigger AS trigger
		JOIN workflow_definition AS definition ON definition.id=trigger.workflow_definition_id
		WHERE definition.code=?`, ranking.DLsiteWorkflowCode)
	if !next.Valid || next.String > formatWorkflowTimestamp(now.Add(ranking.DispatchRetryDelay+time.Minute)) {
		t.Fatalf("the dispatcher after an interrupted first pull = %v, want a retry within the retry delay", next)
	}
}

func TestRankingClaimRecoveryKeepsTheNextRefresh(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	ctx := context.Background()
	list := env.insertRankingList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	if err := env.server.rankings.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := env.server.rankings.RequestPulls(ctx, []int64{list.ID}, env.adminID, "ranking_added"); err != nil {
		t.Fatal(err)
	}
	job, ok, err := env.server.claimNextQueuedWorkflowJob(ctx, "interrupted-ranking-runner")
	if err != nil || !ok {
		t.Fatalf("claim = %v %v", ok, err)
	}
	stopping, stop := context.WithCancel(ctx)
	defer stop()
	puller := rankingPullerFunc(func(context.Context, ranking.List, ranking.Variant) (ranking.Pull, error) {
		if env.rankingList(t, list.ID).PullRequested {
			t.Fatal("the first request was not consumed before contacting the provider")
		}
		if _, err := env.server.rankings.RequestPulls(ctx, []int64{list.ID}, env.adminID, "manual_run"); err != nil {
			t.Fatal(err)
		}
		stop()
		return ranking.Pull{}, stopping.Err()
	})
	if err := env.server.rankings.RunPull(stopping, job.lease(), job.PayloadJSON, puller, time.Now); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted pull = %v", err)
	}
	// A new process reads only committed database state, including the claim
	// made before the request that did not finish.
	env.server = NewServer(env.db, config.Config{})
	if _, err := env.server.settleInterruptedWorkflowRuns(ctx, "example restart"); err != nil {
		t.Fatal(err)
	}
	if err := env.server.rankings.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	if current := env.rankingList(t, list.ID); !current.PullRequested || current.NextPullAt == nil {
		t.Fatalf("recovery lost the separate next request or its automatic schedule: %+v", current)
	}
}

func TestRankingLateProgressPreservesCancellationSettlement(t *testing.T) {
	t.Parallel()
	env := newSubscriptionTestEnv(t)
	ctx := context.Background()
	list := env.insertRankingList(t, `INSERT INTO ranking_list(provider,period,auto_refresh,refresh_interval_minutes,pull_requested_at)
		VALUES('dlsite','day',1,60,'2000-01-01 00:00:00')`)
	if err := env.server.rankings.EnsureDispatchers(ctx); err != nil {
		t.Fatal(err)
	}
	queued, err := env.server.rankings.Enqueue(ctx, ranking.Target{Provider: ranking.ProviderDLsite}, workflowRunTrigger{Type: "manual"}, env.adminID)
	if err != nil {
		t.Fatal(err)
	}
	job, ok, err := env.server.claimNextQueuedWorkflowJob(ctx, "cancelled-ranking-runner")
	if err != nil || !ok {
		t.Fatalf("claim = %v %v", ok, err)
	}
	stopping, stop := context.WithCancel(ctx)
	defer stop()
	var cancelledNext string
	puller := rankingPullerFunc(func(context.Context, ranking.List, ranking.Variant) (ranking.Pull, error) {
		// An upstream response can race cancellation before the executor sees
		// its cancelled context. The progress it wrote after the first order
		// must not reopen settlement.
		if cancelledNext != "" {
			stop()
			return ranking.Pull{}, stopping.Err()
		}
		id := strconv.FormatInt(queued.RunID, 10)
		response := env.request(t, env.adminID, http.MethodPost, "/api/workflow-runs/"+id+"/cancel", nil,
			env.server.cancelWorkflowRun, "id", id)
		if response.Code != http.StatusOK {
			t.Fatalf("cancel = %d %s", response.Code, response.Body.String())
		}
		current := env.rankingList(t, list.ID)
		if current.NextPullAt == nil || current.PullRequested {
			t.Fatalf("cancelled run has no future schedule or kept its old request: %+v", current)
		}
		cancelledNext = *current.NextPullAt
		return rankingItems("RJ00000000"), nil
	})
	if err := env.server.rankings.RunPull(stopping, job.lease(), job.PayloadJSON, puller, time.Now); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted pull = %v", err)
	}
	env.server.rankings.SettleEndedPulls(ctx)
	if settled := env.scalar(t, "SELECT json_extract(checkpoint_json, '$.rankingScheduleSettled') FROM workflow_job WHERE id=?", job.ID); settled.String != "1" {
		t.Fatalf("cancellation settlement was overwritten by progress: %v", settled)
	}
	if current := env.rankingList(t, list.ID); current.NextPullAt == nil || *current.NextPullAt != cancelledNext {
		t.Fatalf("recovery moved an already settled cancellation schedule: %+v", current)
	}
}
