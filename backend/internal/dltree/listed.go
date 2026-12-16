package dltree

import (
	"context"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// dltree_listed holds each code an enabled source lists once, merged from the
// mirror rows of the enabled sources that list it (see migration 111). A
// write to the mirror merges the codes it changed again in the same
// transaction, one statement per batch: a trigger per row would cost a
// statement per row. Turning a source on or off, changing its priority, or
// deleting it, is merged by triggers on file_source.
//
// Each text column takes the value of the first source, by priority, that
// gives one, as Details does, so a listed code is found by the values its
// details show. A folded column follows the source of its display column.
// The migration's triggers repeat this statement and must stay equal to it.

// mergedListingSQL selects the merged row of every code an enabled source
// lists whose mirror row meets the condition that follows it. Each enabled
// source carries an eight-digit rank by priority, so the smallest of a
// column's values prefixed with the rank is the first source's value. The
// statement holds no '%': sqlutil.StringInQuery formats it.
const mergedListingSQL = `INSERT INTO dltree_listed (code, title, circle, added_at, search_title, search_circle, search_voices, sale_date, work_type)
	SELECT entry.code,
		substr(MIN(CASE WHEN entry.title <> '' THEN source.rank || entry.title END), 9),
		substr(MIN(CASE WHEN entry.circle <> '' THEN source.rank || entry.circle END), 9),
		CASE WHEN COUNT(entry.added_at) = COUNT(*) THEN MIN(entry.added_at) END,
		substr(MIN(CASE WHEN entry.title <> '' THEN source.rank || entry.search_title END), 9),
		substr(MIN(CASE WHEN entry.circle <> '' THEN source.rank || entry.search_circle END), 9),
		substr(MIN(CASE WHEN entry.search_voices <> '' THEN source.rank || entry.search_voices END), 9),
		substr(MIN(CASE WHEN entry.sale_date <> '' THEN source.rank || entry.sale_date END), 9),
		substr(MIN(CASE WHEN entry.work_type <> '' THEN source.rank || entry.work_type END), 9)
	FROM dltree_entry AS entry
	INNER JOIN (SELECT id, substr('0000000' || ROW_NUMBER() OVER (ORDER BY priority, id), -8) AS rank
		FROM file_source WHERE enabled = 1 AND source_type = 'dltree') AS source ON source.id = entry.file_source_id
	WHERE `

// mergeBatch bounds the codes one mergeCodes statement names.
const mergeBatch = 500

// mergeCodes merges the codes again from the mirror rows they now have. Run
// it in the transaction that changed their rows.
func mergeCodes(ctx context.Context, db Execer, codes []string) error {
	unique := uniqueCatalogCodes(codes)
	for start := 0; start < len(unique); start += mergeBatch {
		chunk := unique[start:min(start+mergeBatch, len(unique))]
		query, args := sqlutil.StringInQuery(`DELETE FROM dltree_listed WHERE code IN (%s)`, chunk)
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			return err
		}
		query, args = sqlutil.StringInQuery(mergedListingSQL+`entry.code IN (%s) GROUP BY entry.code`, chunk)
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

// dropSourceFromListing merges the codes of a source's mirror again without
// its rows, before they are deleted.
func dropSourceFromListing(ctx context.Context, db Execer, sourceID int64) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM dltree_listed WHERE code IN (SELECT code FROM dltree_entry WHERE file_source_id = ?)`, sourceID); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, mergedListingSQL+`entry.file_source_id <> ?
		AND entry.code IN (SELECT code FROM dltree_entry WHERE file_source_id = ?) GROUP BY entry.code`, sourceID, sourceID)
	return err
}
