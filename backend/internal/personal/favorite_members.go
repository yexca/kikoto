package personal

import (
	"context"
	"database/sql"
	"slices"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Membership belongs to each family's canonical work: the works named here are
// canonical works unless a function says otherwise.

// editableList is a list a user can add works to and remove works from: a user
// list or a smart list.
type editableList struct {
	id    int64
	name  string
	kind  string
	match SmartMatch
}

// loadEditableLists loads the user's user and smart lists in list order, with
// the smart lists' rules compiled.
func loadEditableLists(ctx context.Context, q Querier, userID int64) ([]editableList, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, name, kind FROM favorite_list
		WHERE user_id = ? AND kind IN `+ManualListKindsSQL+`
		ORDER BY sort_order ASC, name ASC, id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	lists := []editableList{}
	smartIDs := []int64{}
	for rows.Next() {
		var list editableList
		if err := rows.Scan(&list.id, &list.name, &list.kind); err != nil {
			_ = rows.Close()
			return nil, err
		}
		lists = append(lists, list)
		if list.kind == ListKindSmart {
			smartIDs = append(smartIDs, list.id)
		}
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return nil, err
	}
	rules, err := LoadSmartRules(ctx, q, smartIDs)
	if err != nil {
		return nil, err
	}
	for index := range lists {
		if lists[index].kind != ListKindSmart {
			continue
		}
		if lists[index].match, err = CompileSmartRule(ctx, q, userID, rules[lists[index].id]); err != nil {
			return nil, err
		}
	}
	return lists, nil
}

func findEditableList(lists []editableList, id int64) (editableList, bool) {
	index := slices.IndexFunc(lists, func(list editableList) bool { return list.id == id })
	if index < 0 {
		return editableList{}, false
	}
	return lists[index], true
}

// contains reports whether the work is in the list as the list shows it.
func (list editableList) contains(ctx context.Context, q Querier, workID int64) (bool, error) {
	if list.kind != ListKindSmart {
		var contains bool
		err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM favorite_list_item WHERE list_id = ? AND work_id = ?)", list.id, workID).Scan(&contains)
		return contains, err
	}
	scope := smartListScope(list.id, list.match)
	works, err := worksAmong(ctx, q, []int64{workID}, scope.Where, scope.Args)
	return len(works) > 0, err
}

func (list editableList) ruleMatches(ctx context.Context, q Querier, workID int64) (bool, error) {
	works, err := worksAmong(ctx, q, []int64{workID}, list.match.Where, list.match.Args)
	return len(works) > 0, err
}

// addTx puts a work in the list. In a smart list, a rule match the owner
// removed earlier returns without becoming a favorite, and any other work is
// added by hand.
func (list editableList) addTx(ctx context.Context, tx *sql.Tx, workID int64) error {
	if list.kind == ListKindSmart {
		if _, err := tx.ExecContext(ctx, "DELETE FROM favorite_list_smart_exclusion WHERE list_id = ? AND work_id = ?", list.id, workID); err != nil {
			return err
		}
		matches, err := list.ruleMatches(ctx, tx, workID)
		if err != nil {
			return err
		}
		if matches {
			_, err = tx.ExecContext(ctx, "INSERT INTO favorite_list_smart_seen (list_id, work_id) VALUES (?, ?) ON CONFLICT DO NOTHING", list.id, workID)
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO favorite_list_item (list_id, work_id) VALUES (?, ?) ON CONFLICT(list_id, work_id) DO NOTHING", list.id, workID)
	return err
}

// removeTx takes a work out of the list. In a smart list, a rule match stays
// out through an exclusion.
func (list editableList) removeTx(ctx context.Context, tx *sql.Tx, workID int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM favorite_list_item WHERE list_id = ? AND work_id = ?", list.id, workID); err != nil {
		return err
	}
	if list.kind != ListKindSmart {
		return nil
	}
	matches, err := list.ruleMatches(ctx, tx, workID)
	if err != nil || !matches {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO favorite_list_smart_exclusion (list_id, work_id) VALUES (?, ?) ON CONFLICT DO NOTHING", list.id, workID)
	return err
}

// setTx makes the list hold the work or not, as the list shows it.
func (list editableList) setTx(ctx context.Context, tx *sql.Tx, workID int64, member bool) error {
	contains, err := list.contains(ctx, tx, workID)
	switch {
	case err != nil || contains == member:
		return err
	case member:
		return list.addTx(ctx, tx, workID)
	default:
		return list.removeTx(ctx, tx, workID)
	}
}

// SetWorkFavoriteLists makes a work belong to exactly the selected user and
// smart lists, and reports whether it is a favorite then. A selected list that
// is not the user's returns ErrInvalidListID.
func (s Store) SetWorkFavoriteLists(ctx context.Context, userID, workID int64, selected map[int64]bool) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	lists, err := loadEditableLists(ctx, tx, userID)
	if err != nil {
		return false, err
	}
	for id := range selected {
		if _, ok := findEditableList(lists, id); !ok {
			return false, ErrInvalidListID
		}
	}
	for _, list := range lists {
		if err := list.setTx(ctx, tx, workID, selected[list.id]); err != nil {
			return false, err
		}
	}
	if err := refreshFavoriteFlagsTx(ctx, tx, favoriteFlagScope{userID: userID, workIDs: []int64{workID}}); err != nil {
		return false, err
	}
	var favorite bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM user_work_state WHERE user_id = ? AND work_id = ? AND favorite = 1)", userID, workID).Scan(&favorite); err != nil {
		return false, err
	}
	return favorite, tx.Commit()
}

// ChangeFavoriteMembership adds the works, which may be editions, to the lists
// in change that are true and removes them from those that are false; other
// lists keep their membership. A list that is not the user's returns
// ErrInvalidListID and an unknown work ErrNotFound, and nothing changes then.
func (s Store) ChangeFavoriteMembership(ctx context.Context, userID int64, workIDs []int64, change map[int64]bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	lists, err := loadEditableLists(ctx, tx, userID)
	if err != nil {
		return err
	}
	for id := range change {
		if _, ok := findEditableList(lists, id); !ok {
			return ErrInvalidListID
		}
	}
	canonicalIDs := make([]int64, 0, len(workIDs))
	for _, requestedID := range workIDs {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM work WHERE id = ?)", requestedID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		workID, err := CanonicalWorkID(ctx, tx, requestedID)
		if err != nil {
			return err
		}
		canonicalIDs = append(canonicalIDs, workID)
		for _, list := range lists {
			if member, named := change[list.id]; named {
				if err := list.setTx(ctx, tx, workID, member); err != nil {
					return err
				}
			}
		}
	}
	if err := refreshFavoriteFlagsTx(ctx, tx, favoriteFlagScope{userID: userID, workIDs: canonicalIDs}); err != nil {
		return err
	}
	return tx.Commit()
}

// FavoriteMemberCount is how many works of a selection a list shows.
type FavoriteMemberCount struct {
	ListID int64 `json:"listId"`
	Count  int   `json:"count"`
}

// FavoriteMemberCounts counts how many of the works each of the user's user
// and smart lists shows, the user lists first.
func (s Store) FavoriteMemberCounts(ctx context.Context, userID int64, workIDs []int64) ([]FavoriteMemberCount, error) {
	counts := []FavoriteMemberCount{}
	if len(workIDs) == 0 {
		return counts, nil
	}
	query, args := sqlutil.Int64InQuery(`
		SELECT list.id, COUNT(item.work_id)
		FROM favorite_list AS list
		LEFT JOIN favorite_list_item AS item
			ON item.list_id = list.id AND item.work_id IN (%s)
		WHERE list.user_id = ? AND list.kind = 'user'
		GROUP BY list.id
		ORDER BY list.sort_order, list.id
	`, workIDs)
	rows, err := s.DB.QueryContext(ctx, query, append(args, userID)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var count FavoriteMemberCount
		if err := rows.Scan(&count.ListID, &count.Count); err != nil {
			_ = rows.Close()
			return nil, err
		}
		counts = append(counts, count)
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return nil, err
	}
	scopes, err := s.SmartListScopes(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, scope := range scopes {
		shown, err := worksAmong(ctx, s.DB, workIDs, scope.Where, scope.Args)
		if err != nil {
			return nil, err
		}
		counts = append(counts, FavoriteMemberCount{ListID: scope.ID, Count: len(shown)})
	}
	return counts, nil
}

// WorkFavoriteList names one of the user's own lists that holds a work.
type WorkFavoriteList struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// WorkFavoriteLists returns, for each work, the user and smart lists that show
// it: the lists a work card names. The lists the work was added to by hand
// come first, the most recent addition leading. A smart list that holds the
// work only through its rule has no time of addition, so those follow in list
// order.
func (s Store) WorkFavoriteLists(ctx context.Context, userID int64, workIDs []int64) (map[int64][]WorkFavoriteList, error) {
	result := make(map[int64][]WorkFavoriteList, len(workIDs))
	if userID <= 0 || len(workIDs) == 0 {
		return result, nil
	}
	lists, err := loadEditableLists(ctx, s.DB, userID)
	if err != nil || len(lists) == 0 {
		return result, err
	}
	// Hand additions, newest first. Additions within one second fall back to
	// the row id, which grows with every insert.
	query, args := sqlutil.Int64InQuery(`
		SELECT item.list_id, item.work_id
		FROM favorite_list_item AS item
		INNER JOIN favorite_list AS list ON list.id = item.list_id
		WHERE item.work_id IN (%s) AND list.user_id = ? AND list.kind IN `+ManualListKindsSQL+`
		ORDER BY item.created_at DESC, item.id DESC
	`, workIDs)
	rows, err := s.DB.QueryContext(ctx, query, append(args, userID)...)
	if err != nil {
		return nil, err
	}
	type membership struct{ listID, workID int64 }
	addedByHand := map[membership]bool{}
	for rows.Next() {
		var added membership
		if err := rows.Scan(&added.listID, &added.workID); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if list, ok := findEditableList(lists, added.listID); ok {
			addedByHand[added] = true
			result[added.workID] = append(result[added.workID], WorkFavoriteList{ID: list.id, Name: list.name})
		}
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return nil, err
	}
	for _, list := range lists {
		if list.kind != ListKindSmart {
			continue
		}
		scope := smartListScope(list.id, list.match)
		shown, err := worksAmong(ctx, s.DB, workIDs, scope.Where, scope.Args)
		if err != nil {
			return nil, err
		}
		for _, workID := range shown {
			if !addedByHand[membership{list.id, workID}] {
				result[workID] = append(result[workID], WorkFavoriteList{ID: list.id, Name: list.name})
			}
		}
	}
	return result, nil
}
