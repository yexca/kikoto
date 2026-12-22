package personal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// The kinds of a favorite list. The marked list holds the works with a
// listening mark; a user list holds the works its owner adds; a smart list
// also holds the works its rule matches.
const (
	ListKindMarked = "marked"
	ListKindUser   = "user"
	ListKindSmart  = "smart"
)

const markedWorkSQL = "COALESCE(user_work_state.listening_status, 'none') <> 'none'"

// ShownWorkSQL selects the works that stand for their family, over the table
// alias "work": a list shows a family once, through its canonical work.
const ShownWorkSQL = `NOT EXISTS (
	SELECT 1
	FROM work_edition AS edition
	INNER JOIN logical_work AS logical ON logical.id = edition.logical_work_id
	WHERE edition.work_id = work.id
		AND logical.canonical_work_id IS NOT NULL
		AND logical.canonical_work_id <> work.id
		AND edition.is_canonical = 0
)`

// FavoriteScope is the membership predicate of one Favorites shelf: the whole
// shelf (ID 0), the marked list, a user list, or a smart list. Where reads the
// table alias "work" and the viewer's user_work_state row. A scope without a
// kind and with an ID is a list the user does not have, and matches no work.
type FavoriteScope struct {
	ID    int64
	Kind  string
	Where string
	Args  []any
	// match is the compiled rule of a smart list.
	match SmartMatch
}

// ShelfScope is every work the user marked or put in one of their own lists.
// Smart list rule matches are not favorites and stay out of it.
func ShelfScope(userID int64) FavoriteScope {
	return FavoriteScope{Where: `(
		` + markedWorkSQL + `
		OR EXISTS (
			SELECT 1
			FROM favorite_list_item AS favorite_item
			INNER JOIN favorite_list AS favorite_list ON favorite_list.id = favorite_item.list_id
			WHERE favorite_item.work_id = work.id
				AND favorite_list.user_id = ?
				AND favorite_list.kind IN ` + ManualListKindsSQL + `
		)
	)`, Args: []any{userID}}
}

// FavoriteScope loads the scope of one of the user's lists, or of the whole
// shelf when listID is zero.
func (s Store) FavoriteScope(ctx context.Context, userID, listID int64) (FavoriteScope, error) {
	return loadFavoriteScope(ctx, s.DB, userID, listID)
}

func loadFavoriteScope(ctx context.Context, q Querier, userID, listID int64) (FavoriteScope, error) {
	if listID <= 0 {
		return ShelfScope(userID), nil
	}
	scope := FavoriteScope{ID: listID}
	err := q.QueryRowContext(ctx, "SELECT kind FROM favorite_list WHERE id = ? AND user_id = ?", listID, userID).Scan(&scope.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		scope.Where = "0"
		return scope, nil
	}
	if err != nil {
		return scope, err
	}
	switch scope.Kind {
	case ListKindMarked:
		scope.Where = markedWorkSQL
	case ListKindSmart:
		rules, err := LoadSmartRules(ctx, q, []int64{listID})
		if err != nil {
			return scope, err
		}
		match, err := CompileSmartRule(ctx, q, userID, rules[listID])
		if err != nil {
			return scope, err
		}
		return smartListScope(listID, match), nil
	default:
		scope.Where = "EXISTS (SELECT 1 FROM favorite_list_item AS selected_item WHERE selected_item.list_id = ? AND selected_item.work_id = work.id)"
		scope.Args = []any{listID}
	}
	return scope, nil
}

// SmartListScopes loads the scope of each of the user's smart lists.
func (s Store) SmartListScopes(ctx context.Context, userID int64) ([]FavoriteScope, error) {
	lists, err := loadEditableLists(ctx, s.DB, userID)
	if err != nil {
		return nil, err
	}
	scopes := []FavoriteScope{}
	for _, list := range lists {
		if list.kind == ListKindSmart {
			scopes = append(scopes, smartListScope(list.id, list.match))
		}
	}
	return scopes, nil
}

// smartListScope is a smart list's membership: the works added by hand, and
// the rule matches that were not removed by hand.
func smartListScope(listID int64, match SmartMatch) FavoriteScope {
	args := append([]any{listID}, match.Args...)
	return FavoriteScope{ID: listID, Kind: ListKindSmart, match: match, Where: `(
		EXISTS (SELECT 1 FROM favorite_list_item AS smart_item WHERE smart_item.list_id = ? AND smart_item.work_id = work.id)
		OR (` + match.Where + ` AND NOT EXISTS (
			SELECT 1 FROM favorite_list_smart_exclusion AS smart_exclusion
			WHERE smart_exclusion.list_id = ? AND smart_exclusion.work_id = work.id
		))
	)`, Args: append(args, listID)}
}

// NewWhere selects the rule matches of a smart list its owner has not seen
// yet. A work added by hand is never new: the owner put it there. Other scopes
// have no new works.
func (scope FavoriteScope) NewWhere() (string, []any) {
	if scope.Kind != ListKindSmart {
		return "0", nil
	}
	args := append([]any{}, scope.match.Args...)
	return `(` + scope.match.Where + `
		AND NOT EXISTS (SELECT 1 FROM favorite_list_smart_exclusion AS smart_exclusion WHERE smart_exclusion.list_id = ? AND smart_exclusion.work_id = work.id)
		AND NOT EXISTS (SELECT 1 FROM favorite_list_item AS smart_item WHERE smart_item.list_id = ? AND smart_item.work_id = work.id)
		AND NOT EXISTS (SELECT 1 FROM favorite_list_smart_seen AS smart_seen WHERE smart_seen.list_id = ? AND smart_seen.work_id = work.id)
	)`, append(args, scope.ID, scope.ID, scope.ID)
}

// NewWorkIDs returns which of the given works are new in the scope's list.
func (s Store) NewWorkIDs(ctx context.Context, scope FavoriteScope, workIDs []int64) ([]int64, error) {
	if scope.Kind != ListKindSmart || len(workIDs) == 0 {
		return []int64{}, nil
	}
	where, args := scope.NewWhere()
	return worksAmong(ctx, s.DB, workIDs, where, args)
}

// worksAmong returns the given works that match a predicate over the table
// alias "work".
func worksAmong(ctx context.Context, q Querier, workIDs []int64, where string, args []any) ([]int64, error) {
	query, queryArgs := sqlutil.Int64InQuery("SELECT work.id FROM work WHERE work.id IN (%s) AND ", workIDs)
	return queryWorkIDs(ctx, q, query+where, append(queryArgs, args...)...)
}

func queryWorkIDs(ctx context.Context, q Querier, query string, args ...any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, sqlutil.CloseRows(rows)
}

// ListedWorkIDs returns the works of a marked or user list, the latest mark or
// addition first.
func (s Store) ListedWorkIDs(ctx context.Context, userID int64, scope FavoriteScope) ([]int64, error) {
	if scope.Kind == ListKindMarked {
		return queryWorkIDs(ctx, s.DB, `
			SELECT state.work_id
			FROM user_work_state AS state
			WHERE state.user_id = ? AND state.listening_status <> 'none'
			ORDER BY state.updated_at DESC, state.work_id DESC
		`, userID)
	}
	return queryWorkIDs(ctx, s.DB, `
		SELECT item.work_id
		FROM favorite_list_item AS item
		INNER JOIN favorite_list AS list ON list.id = item.list_id
		WHERE item.list_id = ? AND list.user_id = ? AND list.kind = 'user'
		ORDER BY item.created_at DESC, item.work_id DESC
	`, scope.ID, userID)
}

// FavoriteListCounts counts the works of the user's marked and user lists.
// eligible is an optional condition over the table alias "work" that a counted
// work meets. The counts of smart lists come from their scopes.
func (s Store) FavoriteListCounts(ctx context.Context, userID int64, eligible string) (map[int64]int, error) {
	const listed = "CASE WHEN list.kind = 'marked' THEN marked_state.work_id ELSE item.work_id END"
	counted, workJoin := listed, ""
	if eligible != "" {
		counted = "CASE WHEN " + eligible + " THEN " + listed + " END"
		workJoin = " LEFT JOIN work ON work.id = " + listed
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT list.id, COUNT(`+counted+`)
		FROM favorite_list AS list
		LEFT JOIN favorite_list_item AS item ON item.list_id = list.id AND list.kind = 'user'
		LEFT JOIN user_work_state AS marked_state
			ON marked_state.user_id = list.user_id
			AND list.kind = 'marked'
			AND marked_state.listening_status <> 'none'
		`+workJoin+`
		WHERE list.user_id = ?
		GROUP BY list.id
	`, userID)
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	for rows.Next() {
		var listID int64
		var count int
		if err := rows.Scan(&listID, &count); err != nil {
			_ = rows.Close()
			return nil, err
		}
		counts[listID] = count
	}
	return counts, sqlutil.CloseRows(rows)
}
