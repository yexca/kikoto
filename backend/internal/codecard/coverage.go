package codecard

import (
	"context"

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
}

// describedCode is the condition that a work with the code in column has a
// metadata snapshot, as DescribedWorks decides for a work. Both sides are
// expressions, so no column affinity applies and the lookup searches the
// index on UPPER(primary_code) instead of scanning every work.
func describedCode(column string) string {
	return `EXISTS (SELECT 1 FROM work INNER JOIN metadata_snapshot AS snapshot ON snapshot.work_id = work.id
		WHERE UPPER(work.primary_code) = UPPER(` + column + `))`
}

// CoverageOf counts the codes of a set by what describes them.
func CoverageOf(ctx context.Context, db *sqlutil.DB, set CodeSet) (Coverage, error) {
	var coverage Coverage
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*),
			COALESCE(SUM(described), 0),
			COALESCE(SUM(CASE WHEN described = 0 AND status = 'found' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN described = 0 AND status = 'not_found' THEN 1 ELSE 0 END), 0)
		FROM (
			SELECT `+describedCode("codes.code")+` AS described, card.status AS status
			FROM (SELECT DISTINCT code FROM (`+set.Query+`)) AS codes
			LEFT JOIN code_card AS card ON card.primary_code = codes.code
		)`, set.Args...).Scan(&coverage.Codes, &coverage.Described, &coverage.Found, &coverage.NotFound)
	coverage.Remaining = coverage.Codes - coverage.Described - coverage.Found - coverage.NotFound
	return coverage, err
}

// Uncarded reads, by code, up to limit codes of a set after the given one
// that have no card and no described work.
func Uncarded(ctx context.Context, db *sqlutil.DB, set CodeSet, after string, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT codes.code FROM (`+set.Query+`) AS codes
		WHERE codes.code > ?
			AND NOT EXISTS (SELECT 1 FROM code_card AS card WHERE card.primary_code = codes.code)
			AND NOT `+describedCode("codes.code")+`
		ORDER BY codes.code LIMIT ?`, append(append([]any{}, set.Args...), after, limit)...)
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
