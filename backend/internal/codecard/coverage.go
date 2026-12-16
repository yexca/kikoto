package codecard

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// CodeSet is a query whose one column, code, holds normalized catalog codes,
// such as the work folders an OpenList index holds below a folder. A code may
// repeat. The query should stay a plain selection, so a statement that reads
// from it can use its table's index.
type CodeSet struct {
	Query string
	Args  []any
}

// RefreshAges are the ages, in days, a refresh of found cards may ask again
// for cards older than; Coverage counts the found cards older than each.
var RefreshAges = []int{30, 90, 180, 365}

// Coverage counts the distinct codes of a set by what describes them on a
// card. Each code counts once: a work a provider describes before a stored
// card.
type Coverage struct {
	Codes int64 `json:"codes"`
	// Described counts the codes of a work with a metadata snapshot.
	Described int64 `json:"described"`
	// Found and NotFound count the codes with a card and no described work.
	Found    int64 `json:"found"`
	NotFound int64 `json:"notFound"`
	// Remaining counts the codes nothing describes yet.
	Remaining int64 `json:"remaining"`
	// FoundOlderThan counts, by each of RefreshAges, the found cards of
	// Found fetched more than that many days ago.
	FoundOlderThan map[int]int64 `json:"foundOlderThan"`
}

// describedCode is the condition that a work with the code in column has a
// metadata snapshot, as DescribedWorks decides for a work. Both sides are
// expressions, so no column affinity applies and the lookup searches the
// index on UPPER(primary_code) instead of scanning every work.
func describedCode(column string) string {
	return `EXISTS (SELECT 1 FROM work INNER JOIN metadata_snapshot AS snapshot ON snapshot.work_id = work.id
		WHERE UPPER(work.primary_code) = UPPER(` + column + `))`
}

// CoverageOf counts the codes of a set by what describes them, and the found
// cards older than each of RefreshAges at now.
func CoverageOf(ctx context.Context, db *sqlutil.DB, set CodeSet, now time.Time) (Coverage, error) {
	coverages, err := CoveragesOf(ctx, db, set, nil, now)
	return coverages[0], err
}

// Part is an SQL condition on a code of a set, as codes.code, and its
// arguments, such as that one source lists it.
type Part struct {
	Condition string
	Args      []any
}

// CoveragesOf is CoverageOf of a set, then of each part of it, read in one
// pass over the set.
func CoveragesOf(ctx context.Context, db *sqlutil.DB, set CodeSet, parts []Part, now time.Time) ([]Coverage, error) {
	groups := append([]Part{{Condition: "1"}}, parts...)
	stamps := make([]any, len(RefreshAges))
	for index, days := range RefreshAges {
		stamps[index] = formatStamp(now.AddDate(0, 0, -days))
	}
	columns, members, args, memberArgs := []string{}, []string{}, []any{}, []any{}
	for index, group := range groups {
		member := "member" + strconv.Itoa(index)
		columns = append(columns,
			`COALESCE(SUM(`+member+`), 0)`,
			`COALESCE(SUM(`+member+` * described), 0)`,
			`COALESCE(SUM(CASE WHEN `+member+` AND described = 0 AND status = 'found' THEN 1 ELSE 0 END), 0)`,
			`COALESCE(SUM(CASE WHEN `+member+` AND described = 0 AND status = 'not_found' THEN 1 ELSE 0 END), 0)`)
		for range RefreshAges {
			columns = append(columns, `COALESCE(SUM(CASE WHEN `+member+` AND described = 0 AND status = 'found' AND fetched_at < ? THEN 1 ELSE 0 END), 0)`)
		}
		args = append(args, stamps...)
		members = append(members, `CASE WHEN `+group.Condition+` THEN 1 ELSE 0 END AS `+member)
		memberArgs = append(memberArgs, group.Args...)
	}
	coverages := make([]Coverage, len(groups))
	older := make([][]int64, len(groups))
	dest := []any{}
	for index := range groups {
		coverages[index].FoundOlderThan = make(map[int]int64, len(RefreshAges))
		older[index] = make([]int64, len(RefreshAges))
		dest = append(dest, &coverages[index].Codes, &coverages[index].Described, &coverages[index].Found, &coverages[index].NotFound)
		for age := range RefreshAges {
			dest = append(dest, &older[index][age])
		}
	}
	args = append(append(args, memberArgs...), set.Args...)
	// The LIMIT keeps SQLite from copying the described and member lookups
	// into every sum that reads them, so each runs once per code.
	err := db.QueryRowContext(ctx, `
		SELECT `+strings.Join(columns, ", ")+`
		FROM (
			SELECT `+describedCode("codes.code")+` AS described, card.status AS status, card.fetched_at AS fetched_at, `+strings.Join(members, ", ")+`
			FROM (SELECT DISTINCT code FROM (`+set.Query+`)) AS codes
			LEFT JOIN code_card AS card ON card.primary_code = codes.code
			LIMIT -1
		)`, args...).Scan(dest...)
	for index := range coverages {
		coverage := &coverages[index]
		coverage.Remaining = coverage.Codes - coverage.Described - coverage.Found - coverage.NotFound
		for age, days := range RefreshAges {
			coverage.FoundOlderThan[days] = older[index][age]
		}
	}
	return coverages, err
}

// Selection is which codes of a set a job asks for: those nothing describes
// yet (KindFill), the found cards fetched before Before (KindRefresh), or the
// codes DLsite did not list, checked before Before (KindRecheck). A code a
// library work describes is never selected, since its card shows the work.
type Selection struct {
	Kind   string
	Before time.Time
}

func (selection Selection) condition() (string, []any) {
	switch selection.Kind {
	case KindRefresh, KindRecheck:
		status := StatusFound
		if selection.Kind == KindRecheck {
			status = StatusNotFound
		}
		return `EXISTS (SELECT 1 FROM code_card AS card WHERE card.primary_code = codes.code AND card.status = ? AND card.fetched_at < ?)`,
			[]any{status, formatStamp(selection.Before)}
	default:
		return `NOT EXISTS (SELECT 1 FROM code_card AS card WHERE card.primary_code = codes.code)`, nil
	}
}

func (selection Selection) where(set CodeSet, after string) (string, []any) {
	condition, args := selection.condition()
	return `FROM (` + set.Query + `) AS codes
		WHERE codes.code > ? AND ` + condition + ` AND NOT ` + describedCode("codes.code"),
		append(append(append([]any{}, set.Args...), after), args...)
}

// Pick reads, by code, up to limit selected codes of a set after the given
// one.
func Pick(ctx context.Context, db *sqlutil.DB, set CodeSet, selection Selection, after string, limit int) ([]string, error) {
	where, args := selection.where(set, after)
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT codes.code `+where+` ORDER BY codes.code LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	codes := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

// CountPicked counts the selected codes of a set after the given one.
func CountPicked(ctx context.Context, db *sqlutil.DB, set CodeSet, selection Selection, after string) (int64, error) {
	where, args := selection.where(set, after)
	var count int64
	err := db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT codes.code) `+where, args...).Scan(&count)
	return count, err
}
