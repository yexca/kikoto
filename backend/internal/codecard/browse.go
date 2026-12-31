package codecard

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/searchtext"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// FolderSet is a query with one row per normalized code and the folder that
// carries it, in the columns code, name, path, and modified_at, such as the
// work folders an OpenList index holds. Browse reads it as a subquery.
//
// A set with Fallback also has the columns fallback_title, fallback_circle,
// and fallback_voices, folded as a card's search text is, and
// fallback_release, a YYYY-MM-DD date or "", which describe a code that no
// work and no found card describes, such as what a DLTree mirror lists for
// it. A circle, voice, or text term then matches them, and a release order
// reads the date, for such a code; a found card without a release date also
// takes the fallback's.
type FolderSet struct {
	Query    string
	Args     []any
	Fallback bool
}

// Term kinds. A code term matches a folder's code or name; a text term also
// what describes the code. The others match only what describes the code, so
// a code nothing describes matches none of them, and an Exclude term keeps it.
const (
	TermCode      = "code"
	TermText      = "text"
	TermTag       = "tag"
	TermCircle    = "circle"
	TermVoice     = "voice_actor"
	TermRatingMin = "rating_min"
	TermSalesMin  = "sales_min"
)

// Term is one condition a browsed folder meets.
type Term struct {
	Kind  string
	Value string
	// Number is the threshold of a rating or sales term.
	Number float64
	// Exclude keeps the folders a tag, circle, or voice term does not match.
	Exclude bool
}

// Orders a browse lists folders in. Every order breaks ties by code; a
// release, rating, or sales order lists the codes nothing describes, or
// whose description lacks the value, last in either direction.
const (
	OrderCode     = "code"
	OrderModified = "modified"
	OrderRelease  = "release"
	OrderRating   = "rating"
	OrderSales    = "sales"
)

// BrowseQuery selects a page of a folder set.
type BrowseQuery struct {
	// Terms all hold for a listed folder.
	Terms      []Term
	Order      string
	Descending bool
	Offset     int
	Limit      int
}

// Browsed is one folder a browse lists.
type Browsed struct {
	Code string
	Name string
	Path string
}

// The description of a code is the one its card shows: a library work with
// the code that a provider describes (see describedCode), read from the
// library's search document and work row, before the code's found card.
// Neither is ever written here; only the query's matching and order read
// them. The described work is looked up once per folder: the subquery that
// adds it has a LIMIT, so SQLite does not flatten it into the joins and
// repeat the lookup for every place that reads it.
const (
	describedIDColumn = `(SELECT work.id FROM work WHERE UPPER(work.primary_code) = UPPER(folder.code)
		AND EXISTS (SELECT 1 FROM metadata_snapshot AS snapshot WHERE snapshot.work_id = work.id)
		ORDER BY work.id LIMIT 1) AS described_id`
	describedJoin = ` LEFT JOIN work AS described ON described.id = folder.described_id`
	documentJoin  = ` LEFT JOIN work_search AS doc ON doc.rowid = folder.described_id`
	cardJoin      = ` LEFT JOIN code_card AS card ON card.primary_code = folder.code AND card.status = 'found'
		AND folder.described_id IS NULL`
)

// describedText picks the work's folded search text when a work describes the
// code and the card's otherwise, or with fallback the folder's fallback
// columns when no found card describes it either. The work's comes from the
// library's search document, whose columns hold folded values joined by a
// newline as a card's do.
func describedText(workColumns, cardColumns, fallbackColumns []string, fallback bool) string {
	join := func(table string, columns []string) string {
		qualified := make([]string, len(columns))
		for index, column := range columns {
			qualified[index] = table + "." + column
		}
		return strings.Join(qualified, ` || char(10) || `)
	}
	if fallback {
		return `(CASE WHEN folder.described_id IS NOT NULL THEN ` + join("doc", workColumns) +
			` WHEN card.primary_code IS NOT NULL THEN ` + join("card", cardColumns) + ` ELSE ` + join("folder", fallbackColumns) + ` END)`
	}
	return `(CASE WHEN folder.described_id IS NOT NULL THEN ` + join("doc", workColumns) + ` ELSE ` + join("card", cardColumns) + ` END)`
}

func describedValue(workColumn, cardColumn string) string {
	return `(CASE WHEN folder.described_id IS NOT NULL THEN described.` + workColumn + ` ELSE card.` + cardColumn + ` END)`
}

// describedRelease is a code's release date as describedValue reads it, or
// with fallback the folder's fallback_release where no work describes the
// code and its found card, if any, has none.
func describedRelease(fallback bool) string {
	if fallback {
		return `(CASE WHEN folder.described_id IS NOT NULL THEN described.release_date
			ELSE COALESCE(NULLIF(card.release_date, ''), folder.fallback_release) END)`
	}
	return describedValue("release_date", "release_date")
}

// browseJoins records which descriptions a statement reads, and which
// fallback columns of the folder set.
type browseJoins struct {
	described, document, card bool
	fallback                  []string
}

func (joins *browseJoins) add(other browseJoins) {
	joins.described = joins.described || other.described
	joins.document = joins.document || other.document
	joins.card = joins.card || other.card
	for _, column := range other.fallback {
		if !slices.Contains(joins.fallback, column) {
			joins.fallback = append(joins.fallback, column)
		}
	}
}

func (joins browseJoins) any() bool {
	return joins.described || joins.document || joins.card
}

func (joins browseJoins) from(set FolderSet) string {
	if !joins.any() {
		return `(` + set.Query + `) AS folder`
	}
	// Only the fallback columns a statement reads are copied: the subquery
	// is materialized, and a whole mirror's folded text is large.
	columns := `folder.code, folder.name, folder.path, folder.modified_at, `
	if set.Fallback {
		for _, column := range joins.fallback {
			columns += `folder.` + column + `, `
		}
	}
	from := `(SELECT ` + columns + describedIDColumn + `
		FROM (` + set.Query + `) AS folder LIMIT -1) AS folder`
	if joins.described {
		from += describedJoin
	}
	if joins.document {
		from += documentJoin
	}
	if joins.card {
		from += cardJoin
	}
	return from
}

// termTags returns, for each tag or text term, the arguments of cardTagMatch:
// the shared tags it matches by any name the library knows them by. A term
// that matches none has no arguments. A card keeps its tags' names in one
// language only.
func termTags(ctx context.Context, db *sqlutil.DB, terms []Term) ([][]any, error) {
	result := make([][]any, len(terms))
	var tags []metadatatags.SearchableTag
	var folded []string
	for index, term := range terms {
		needle := searchtext.Fold(term.Value)
		if (term.Kind != TermTag && term.Kind != TermText) || needle == "" {
			continue
		}
		if tags == nil {
			var err error
			if tags, err = metadatatags.SearchableTags(ctx, db); err != nil {
				return nil, err
			}
			for _, tag := range tags {
				folded = append(folded, foldNames(tag.Names))
			}
		}
		genres, names := []int64{}, []string{}
		for at, tag := range tags {
			if strings.Contains(folded[at], needle) {
				genres, names = append(genres, tag.GenreIDs...), append(names, tag.SourceNames...)
			}
		}
		if len(genres) == 0 && len(names) == 0 {
			continue
		}
		genresJSON, err := json.Marshal(genres)
		if err != nil {
			return nil, err
		}
		namesJSON, err := json.Marshal(names)
		if err != nil {
			return nil, err
		}
		result[index] = []any{string(genresJSON), string(namesJSON)}
	}
	return result, nil
}

// cardTagMatch is the condition that the card has a tag with one of the genre
// ids of a JSON array or, for a tag without an id, one of the names of
// another: the shared tag TagNames shows it as. Only a card with such a tag
// has its names read. Ids are positive, so a 0 starts an array element only
// where a tag has none.
const cardTagMatch = `(EXISTS (SELECT 1 FROM json_each(card.genre_ids_json) AS genre WHERE genre.value IN (SELECT value FROM json_each(?)))
	OR ((card.genre_ids_json IS NULL OR instr(card.genre_ids_json, '[0') > 0 OR instr(card.genre_ids_json, ',0') > 0)
		AND EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(card.tags_json) THEN card.tags_json ELSE '[]' END) AS tag
			WHERE LOWER(TRIM(tag.value)) IN (SELECT LOWER(value) FROM json_each(?))
				AND COALESCE(json_extract(card.genre_ids_json, '$[' || tag.key || ']'), 0) = 0)))`

// termCondition is a term's condition, its arguments, and what it reads. A
// term with nothing to match returns "". tags is what termTags found for it.
func termCondition(term Term, tags []any, fallback bool) (string, []any, browseJoins) {
	text := browseJoins{document: true, card: true}
	needle := strings.ToLower(strings.TrimSpace(term.Value))
	folded := searchtext.Fold(term.Value)
	nameMatch := `instr(lower(folder.code), ?) > 0 OR instr(lower(folder.name), ?) > 0`
	switch term.Kind {
	case TermCode:
		if needle == "" {
			return "", nil, browseJoins{}
		}
		return `(` + nameMatch + `)`, []any{needle, needle}, browseJoins{}
	case TermText:
		if needle == "" || folded == "" {
			return "", nil, browseJoins{}
		}
		fallbackColumns := []string{"fallback_title", "fallback_circle", "fallback_voices"}
		target := describedText([]string{"title", "circle", "voice_actor", "tag"}, []string{"search_title", "search_circle", "search_tags", "search_voices"},
			fallbackColumns, fallback)
		text.fallback = fallbackColumns
		condition, args := nameMatch+` OR COALESCE(instr(`+target+`, ?), 0) > 0`, []any{needle, needle, folded}
		if len(tags) > 0 {
			condition, args = condition+` OR `+cardTagMatch, append(args, tags...)
		}
		return `(` + condition + `)`, args, text
	case TermTag, TermCircle, TermVoice:
		if folded == "" {
			return "", nil, browseJoins{}
		}
		cardColumn := map[string]string{TermTag: "search_tags", TermCircle: "search_circle", TermVoice: "search_voices"}[term.Kind]
		workColumn := map[string]string{TermTag: "tag", TermCircle: "circle", TermVoice: "voice_actor"}[term.Kind]
		// A fallback has no tags: a code only it describes matches no tag.
		fallbackColumn := map[string]string{TermTag: "''", TermCircle: "fallback_circle", TermVoice: "fallback_voices"}[term.Kind]
		comparison := "> 0"
		if term.Exclude {
			comparison = "= 0"
		}
		target := describedText([]string{workColumn}, []string{cardColumn}, []string{fallbackColumn}, fallback && term.Kind != TermTag)
		if term.Kind != TermTag {
			text.fallback = []string{fallbackColumn}
		}
		condition, args := `COALESCE(instr(`+target+`, ?), 0) `+comparison, []any{folded}
		switch {
		case len(tags) > 0 && term.Exclude:
			condition, args = `(`+condition+` AND NOT `+cardTagMatch+`)`, append(args, tags...)
		case len(tags) > 0:
			condition, args = `(`+condition+` OR `+cardTagMatch+`)`, append(args, tags...)
		}
		return condition, args, text
	case TermRatingMin:
		return describedValue("rating_average", "rating") + ` >= ?`, []any{term.Number}, browseJoins{described: true, card: true}
	case TermSalesMin:
		return describedValue("sales_count", "sales") + ` >= ?`, []any{term.Number}, browseJoins{described: true, card: true}
	}
	return "", nil, browseJoins{}
}

// orderClause is the ORDER BY of a query and what it reads.
func orderClause(query BrowseQuery, fallback bool) (string, browseJoins) {
	direction := "ASC"
	if query.Descending {
		direction = "DESC"
	}
	value := ""
	switch query.Order {
	case OrderModified:
		return `folder.modified_at ` + direction + `, folder.code ASC`, browseJoins{}
	case OrderRelease:
		value = `NULLIF(` + describedRelease(fallback) + `, '')`
		return `(` + value + ` IS NULL), ` + value + ` ` + direction + `, folder.code ASC`, browseJoins{described: true, card: true, fallback: []string{"fallback_release"}}
	case OrderRating:
		value = describedValue("rating_average", "rating")
	case OrderSales:
		value = describedValue("sales_count", "sales")
	default:
		return `folder.code ` + direction, browseJoins{}
	}
	return `(` + value + ` IS NULL), ` + value + ` ` + direction + `, folder.code ASC`, browseJoins{described: true, card: true}
}

// Browse lists a page of a folder set, matched and ordered by the folders and
// by what describes each code, and how many folders match. It reads the
// cards and the library's descriptions and changes neither. A query whose
// terms read descriptions counts its matches in the same pass that orders
// them; one whose terms read only the folders counts them apart, without the
// descriptions an order reads, which the index answers without reading every
// folder.
func Browse(ctx context.Context, db *sqlutil.DB, set FolderSet, query BrowseQuery) ([]Browsed, int, error) {
	conditions := []string{}
	args := append([]any{}, set.Args...)
	var joins browseJoins
	tags, err := termTags(ctx, db, query.Terms)
	if err != nil {
		return nil, 0, err
	}
	for index, term := range query.Terms {
		condition, termArgs, termJoins := termCondition(term, tags[index], set.Fallback)
		if condition == "" {
			continue
		}
		conditions = append(conditions, condition)
		args = append(args, termArgs...)
		joins.add(termJoins)
	}
	where := ""
	if len(conditions) > 0 {
		where = ` WHERE ` + strings.Join(conditions, ` AND `)
	}
	order, orderJoins := orderClause(query, set.Fallback)
	counted := joins.any()
	countFrom := joins.from(set) + where
	joins.add(orderJoins)
	from := joins.from(set) + where
	count := func() (int, error) {
		var total int
		err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+countFrom, args...).Scan(&total)
		return total, err
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 20
	}
	offset := max(query.Offset, 0)
	columns := `folder.code, folder.name, folder.path, 0`
	if counted {
		columns = `folder.code, folder.name, folder.path, COUNT(*) OVER ()`
	}
	rows, err := db.QueryContext(ctx, `SELECT `+columns+` FROM `+from+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(append([]any{}, args...), limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	folders := []Browsed{}
	total := 0
	for rows.Next() {
		var folder Browsed
		if err := rows.Scan(&folder.Code, &folder.Name, &folder.Path, &total); err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		folders = append(folders, folder)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, 0, err
	}
	// A page past the last match names no count.
	if !counted || (len(folders) == 0 && offset > 0) {
		if total, err = count(); err != nil {
			return nil, 0, err
		}
	}
	return folders, total, nil
}
