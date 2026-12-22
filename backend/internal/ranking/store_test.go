package ranking

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

type testEnv struct {
	db     *sqlutil.DB
	store  *Store
	userID int64
}

func newTestEnv(t *testing.T) testEnv {
	t.Helper()
	db := storagetest.Open(t)
	env := testEnv{db: db, store: NewStore(db, workflow.NewStore(db), func(context.Context, int64) (string, error) {
		return "", errors.New("no remote source is configured")
	})}
	env.userID = env.addUser(t, "ranking-reader")
	return env
}

func (env testEnv) addUser(t *testing.T, username string) int64 {
	t.Helper()
	id, err := sqlutil.InsertID(context.Background(), env.db, `INSERT INTO user_account (username, display_name, role) VALUES (?, ?, 'user')`, username, username)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (env testEnv) exec(t *testing.T, statements ...string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := env.db.Exec(statement); err != nil {
			t.Fatalf("%v\n%s", err, statement)
		}
	}
}

func (env testEnv) scalar(t *testing.T, query string, args ...any) sql.NullString {
	t.Helper()
	var value sql.NullString
	if err := env.db.QueryRow(query, args...).Scan(&value); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	return value
}

func (env testEnv) insertList(t *testing.T, statement string, args ...any) List {
	t.Helper()
	ctx := context.Background()
	tx, err := env.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := sqlutil.InsertID(ctx, tx, statement, args...)
	if err != nil {
		t.Fatal(err)
	}
	var provider, period string
	if err := tx.QueryRow(`SELECT provider, period FROM ranking_list WHERE id = ?`, id).Scan(&provider, &period); err != nil {
		t.Fatal(err)
	}
	if err := ensureVariants(ctx, tx, id, provider, period); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return env.list(t, id)
}

func (env testEnv) addList(t *testing.T, provider string, sourceID any, period string, enabled bool) List {
	t.Helper()
	return env.insertList(t, `INSERT INTO ranking_list (provider, file_source_id, period, enabled) VALUES (?, ?, ?, ?)`, provider, sourceID, period, enabled)
}

func (env testEnv) addAnnualList(t *testing.T, year int, autoRefresh bool) List {
	t.Helper()
	return env.insertList(t, `INSERT INTO ranking_list (provider, period, year, depth, auto_refresh, refresh_interval_minutes)
		VALUES ('dlsite', 'year', ?, 50, ?, 10080)`, year, autoRefresh)
}

func (env testEnv) list(t *testing.T, id int64) List {
	t.Helper()
	list, err := env.store.LoadList(context.Background(), env.userID, id)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (env testEnv) variant(t *testing.T, list List, releaseWindow, sort string) Variant {
	t.Helper()
	variant, err := env.list(t, list.ID).VariantFor(Order{ReleaseWindow: releaseWindow, Sort: sort})
	if err != nil {
		t.Fatalf("list %d order %q/%q: %v", list.ID, releaseWindow, sort, err)
	}
	return variant
}

func (env testEnv) recordVariant(t *testing.T, variant Variant, pull Pull, at time.Time) Outcome {
	t.Helper()
	outcome, err := env.store.RecordPull(context.Background(), variant, 0, pull, at)
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

// record stores a pull of a list's default order and schedules the list as a
// pull whose every order succeeded would.
func (env testEnv) record(t *testing.T, list List, pull Pull, at time.Time) Outcome {
	t.Helper()
	outcome := env.recordVariant(t, env.variant(t, list, "", ""), pull, at)
	final, err := env.store.recordListPull(context.Background(), env.list(t, list.ID), "succeeded", "", at)
	if err != nil {
		t.Fatal(err)
	}
	outcome.Final = final
	return outcome
}

func pulled(codes ...string) Pull {
	pull := Pull{}
	for _, code := range codes {
		pull.Items = append(pull.Items, PulledItem{Code: code, Title: "Example Work " + code[len(code)-2:], Maker: "Example Circle"})
	}
	return pull
}

type pullerFunc func(context.Context, List, Variant) (Pull, error)

func (pull pullerFunc) Pull(ctx context.Context, list List, variant Variant) (Pull, error) {
	return pull(ctx, list, variant)
}

type fakePuller struct {
	// pulls are by list, and errs by list or by variant.
	pulls       map[int64]Pull
	errs        map[int64]error
	variantErrs map[int64]error
	seen        []int64
}

func (puller *fakePuller) Pull(_ context.Context, list List, variant Variant) (Pull, error) {
	puller.seen = append(puller.seen, variant.ID)
	if err := puller.errs[list.ID]; err != nil {
		return Pull{}, err
	}
	return puller.pulls[list.ID], puller.variantErrs[variant.ID]
}

type claimedPull struct {
	lease   workflow.JobLease
	payload string
}

// claim claims the queued pull as the job runner does.
func (env testEnv) claim(t *testing.T) claimedPull {
	t.Helper()
	const runner = "ranking-test-runner"
	job, ok, err := workflow.NewStore(env.db).ClaimJob(context.Background(), runner, env.queuedJob(t), workflow.SchedulePolicy{Capacity: 1})
	if err != nil || !ok || job.WorkerType != WorkerType {
		t.Fatalf("claim = %+v %v %v", job, ok, err)
	}
	return claimedPull{
		lease:   workflow.JobLease{JobID: job.JobID, RunID: job.RunID, NodeRunID: job.NodeRunID, LockedBy: runner},
		payload: job.PayloadJSON,
	}
}

func (env testEnv) queuedJob(t *testing.T) int64 {
	t.Helper()
	id, err := sqlutil.SelectID(context.Background(), env.db, "SELECT id FROM workflow_job WHERE status = 'queued'")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// runPull queues a DLsite pull, claims it, and runs it at a time.
func (env testEnv) runPull(t *testing.T, puller Puller, now time.Time) int64 {
	t.Helper()
	ctx := context.Background()
	if _, err := env.store.Enqueue(ctx, Target{Provider: ProviderDLsite}, workflow.RunTrigger{Type: "manual"}, env.userID); err != nil {
		t.Fatal(err)
	}
	job := env.claim(t)
	if err := env.store.RunPull(ctx, job.lease, job.payload, puller, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	return job.lease.RunID
}
