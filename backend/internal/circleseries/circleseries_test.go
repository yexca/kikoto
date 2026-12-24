package circleseries

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
)

type fixture struct {
	db       *sqlutil.DB
	provider int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{db: storagetest.Open(t)}
	if err := f.db.QueryRow("SELECT id FROM metadata_provider WHERE code = 'dlsite'").Scan(&f.provider); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO party (id, display_name) VALUES (1, 'Example Circle 1')")
	f.exec(t, "INSERT INTO party_external_id (party_id, provider_id, id_type, external_id, is_primary) VALUES (1, ?, 'maker_id', 'RG00001', 1)", f.provider)
	return f
}

func (f fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
}

func (f fixture) save(t *testing.T, complete bool, list ...dlsite.MakerSeries) {
	t.Helper()
	tx, err := f.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := SaveTx(context.Background(), tx, 1, f.provider, list, complete); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) stored(t *testing.T) map[string][]string {
	t.Helper()
	rows, err := f.db.Query(`
		SELECT series.title_id, COALESCE(member.primary_code, '')
		FROM party_series AS series
		LEFT JOIN party_series_work AS member ON member.series_id = series.id
		ORDER BY series.title_id, member.primary_code
	`)
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string][]string{}
	for rows.Next() {
		var titleID, code string
		if err := rows.Scan(&titleID, &code); err != nil {
			t.Fatal(err)
		}
		if stored[titleID] == nil {
			stored[titleID] = []string{}
		}
		if code != "" {
			stored[titleID] = append(stored[titleID], code)
		}
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		t.Fatal(err)
	}
	return stored
}

func series(titleID string, codes ...string) dlsite.MakerSeries {
	return dlsite.MakerSeries{TitleID: titleID, Name: "Example Series", WorkCodes: codes}
}

func TestSaveKeepsStoredWorksOfASeriesThatFailed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.save(t, true, series("SRI0000000001", "RJ00000001"), series("SRI0000000002", "RJ00000002"), series("SRI0000000003", "RJ00000003"))

	failed := series("SRI0000000001")
	failed.FetchErr = errors.New("unreadable")
	for _, pull := range []struct {
		name     string
		complete bool
		want     map[string][]string
	}{
		{"incremental", false, map[string][]string{"SRI0000000001": {"RJ00000001"}, "SRI0000000002": {"RJ00000004"}, "SRI0000000003": {"RJ00000003"}}},
		{"complete", true, map[string][]string{"SRI0000000001": {"RJ00000001"}, "SRI0000000002": {"RJ00000004"}}},
	} {
		f.save(t, pull.complete, failed, series("SRI0000000002", "RJ00000004"))
		if got := f.stored(t); !reflect.DeepEqual(got, pull.want) {
			t.Fatalf("%s pull stored %v, want %v", pull.name, got, pull.want)
		}
	}
}

func TestSaveKeepsManuallyAssignedWorks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.save(t, true, series("SRI0000000001", "RJ00000001"), series("SRI0000000002", "RJ00000002"))
	for index, value := range []string{
		`{"name":"Example Series","titleId":"SRI0000000001","circleExternalId":"RG00001"}`,
		`{"name":"Example Series","titleId":"SRI0000000002","circleExternalId":""}`,
		`{"name":"Example Series","titleId":"SRI0000000001","circleExternalId":"RG00002"}`,
	} {
		f.exec(t, "INSERT INTO work (id, primary_code, title) VALUES (?, ?, 'Example Work')", index+1, []string{"RJ00000011", "RJ00000012", "RJ00000013"}[index])
		f.exec(t, "INSERT INTO work_manual_override (work_id, field_name, value_json) VALUES (?, 'series', ?)", index+1, value)
	}

	// DLsite drops the second series, which only its assigned work keeps.
	f.save(t, true, series("SRI0000000001", "RJ00000001"))
	want := map[string][]string{"SRI0000000001": {"RJ00000001", "RJ00000011"}, "SRI0000000002": {"RJ00000012"}}
	if got := f.stored(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("stored %v, want %v", got, want)
	}

	f.exec(t, "DELETE FROM work_manual_override")
	f.save(t, true, series("SRI0000000001", "RJ00000001"))
	want = map[string][]string{"SRI0000000001": {"RJ00000001"}}
	if got := f.stored(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("stored %v after the overrides were removed, want %v", got, want)
	}
}

func TestOnlyAnUnreadSeriesWithAnActiveSubscriptionKeepsItsCircleWaiting(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.exec(t, "INSERT INTO user_account (id, username, role) VALUES (1, 'synthetic-user', 'user')")
	f.exec(t, "INSERT INTO creator_subscription (user_id, subject_kind, party_id, series_title_id) VALUES (1, 'series', 1, 'SRI0000000001')")
	unread := func(titleID string) dlsite.MakerSeries {
		failed := series(titleID)
		failed.FetchErr = errors.New("unreadable")
		return failed
	}
	for _, step := range []struct {
		name     string
		activate bool
		pull     []dlsite.MakerSeries
		want     map[int64]bool
	}{
		{"pending subscription", false, []dlsite.MakerSeries{unread("SRI0000000001")}, map[int64]bool{}},
		{"active subscription", true, []dlsite.MakerSeries{unread("SRI0000000001")}, map[int64]bool{1: true}},
		{"read without works", true, []dlsite.MakerSeries{series("SRI0000000001"), unread("SRI0000000002")}, map[int64]bool{}},
	} {
		if step.activate {
			f.exec(t, "UPDATE creator_subscription SET activated_at = CURRENT_TIMESTAMP")
		}
		f.save(t, true, step.pull...)
		got, err := CirclesWaitingForSubscribedSeries(context.Background(), f.db)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, step.want) {
			t.Fatalf("%s: waiting circles = %v, want %v", step.name, got, step.want)
		}
	}
}
