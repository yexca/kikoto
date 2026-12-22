package personal

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

var (
	// ErrInvalidListID names a list that is not one of the user's own user or
	// smart lists.
	ErrInvalidListID = errors.New("invalid favorite list id")
	ErrMarkedList    = errors.New("the marked list cannot be changed")
	ErrNotSmartList  = errors.New("favorite list is not a smart list")
)

// FavoriteList is one of an account's favorite lists.
type FavoriteList struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	SortOrder   int64  `json:"sortOrder"`
	Kind        string `json:"kind"`
	Selected    bool   `json:"selected,omitempty"`
	// MatchedByRule marks a smart list that shows the work through its rule
	// rather than because the work was added by hand.
	MatchedByRule bool `json:"matchedByRule,omitempty"`
	// MemberOrder is the list's one-based place among the user and smart lists
	// that hold the work, in the order a work card names them. It is set only
	// on such a list in a work's answer.
	MemberOrder int `json:"memberOrder,omitempty"`
	// Rule is set on smart lists by the caller, which knows the viewer's
	// languages.
	Rule *SmartRuleView `json:"rule,omitempty"`
}

// FavoriteLists loads the user's lists, the marked list first. Its row is
// created when the lists are first read.
func (s Store) FavoriteLists(ctx context.Context, userID int64) ([]FavoriteList, error) {
	return s.loadFavoriteLists(ctx, userID, "0")
}

// FavoriteListsOfWork loads the user's lists and says which of them show the
// work.
func (s Store) FavoriteListsOfWork(ctx context.Context, userID, workID int64) ([]FavoriteList, error) {
	lists, err := s.loadFavoriteLists(ctx, userID, `CASE WHEN favorite_list.kind = 'marked' THEN EXISTS (
			SELECT 1
			FROM user_work_state AS marked_state
			WHERE marked_state.user_id = favorite_list.user_id
				AND marked_state.work_id = ?
				AND marked_state.listening_status <> 'none'
		) ELSE EXISTS (
			SELECT 1
			FROM favorite_list_item AS item
			WHERE item.list_id = favorite_list.id
				AND item.work_id = ?
		) END`, workID, workID)
	if err != nil {
		return nil, err
	}
	if err := s.selectSmartLists(ctx, userID, workID, lists); err != nil {
		return nil, err
	}
	members, err := s.WorkFavoriteLists(ctx, userID, []int64{workID})
	if err != nil {
		return nil, err
	}
	order := map[int64]int{}
	for index, list := range members[workID] {
		order[list.ID] = index + 1
	}
	for index := range lists {
		lists[index].MemberOrder = order[lists[index].ID]
	}
	return lists, nil
}

const favoriteListColumnsSQL = `id,
	CASE WHEN kind = 'marked' THEN 'Marked' ELSE name END,
	description,
	CASE WHEN kind = 'marked' THEN '' ELSE icon END,
	sort_order,
	kind`

func (s Store) loadFavoriteLists(ctx context.Context, userID int64, selected string, selectedArgs ...any) ([]FavoriteList, error) {
	if _, err := s.DB.ExecContext(ctx, `
		INSERT OR IGNORE INTO favorite_list (user_id, name, sort_order, kind)
		VALUES (?, '', -1, 'marked')
	`, userID); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+favoriteListColumnsSQL+`, `+selected+`
		FROM favorite_list
		WHERE user_id = ?
		ORDER BY CASE WHEN kind = 'marked' THEN 0 ELSE 1 END, sort_order ASC, name ASC, id ASC
	`, append(selectedArgs, userID)...)
	if err != nil {
		return nil, err
	}
	lists := []FavoriteList{}
	for rows.Next() {
		var list FavoriteList
		if err := rows.Scan(&list.ID, &list.Name, &list.Description, &list.Icon, &list.SortOrder, &list.Kind, &list.Selected); err != nil {
			_ = rows.Close()
			return nil, err
		}
		lists = append(lists, list)
	}
	return lists, sqlutil.CloseRows(rows)
}

// selectSmartLists reports a smart list as selected when it shows the work,
// whether by its rule or because the work was added by hand. On entry,
// Selected says whether the work was added by hand.
func (s Store) selectSmartLists(ctx context.Context, userID, workID int64, lists []FavoriteList) error {
	editable, err := loadEditableLists(ctx, s.DB, userID)
	if err != nil {
		return err
	}
	for index := range lists {
		list, ok := findEditableList(editable, lists[index].ID)
		if !ok || list.kind != ListKindSmart {
			continue
		}
		addedByHand := lists[index].Selected
		if lists[index].Selected, err = list.contains(ctx, s.DB, workID); err != nil {
			return err
		}
		lists[index].MatchedByRule = lists[index].Selected && !addedByHand
	}
	return nil
}

// FavoriteList loads one of the user's lists, or returns ErrNotFound.
func (s Store) FavoriteList(ctx context.Context, userID, listID int64) (FavoriteList, error) {
	var list FavoriteList
	err := s.DB.QueryRowContext(ctx, "SELECT "+favoriteListColumnsSQL+" FROM favorite_list WHERE id = ? AND user_id = ?", listID, userID).
		Scan(&list.ID, &list.Name, &list.Description, &list.Icon, &list.SortOrder, &list.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return list, ErrNotFound
	}
	return list, err
}

// CheckSmartRule normalizes a rule the user wrote and refuses one with a
// condition they cannot use. A condition the stored rule of listID already
// holds stays allowed; listID is zero for a rule of no list.
func (s Store) CheckSmartRule(ctx context.Context, userID, listID int64, rule SmartRule) (SmartRule, error) {
	rule, err := NormalizeSmartRule(rule)
	if err != nil {
		return SmartRule{}, err
	}
	allowed := map[SmartRuleTag]bool{}
	var owned bool
	if err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM favorite_list WHERE id = ? AND user_id = ? AND kind = 'smart')", listID, userID).Scan(&owned); err != nil {
		return SmartRule{}, err
	}
	if owned {
		rules, err := LoadSmartRules(ctx, s.DB, []int64{listID})
		if err != nil {
			return SmartRule{}, err
		}
		for _, tag := range rules[listID].Tags() {
			allowed[tag] = true
		}
	}
	return rule, ValidateSmartRuleTags(ctx, s.DB, userID, rule, allowed)
}

// AddFavoriteList adds a user list, or a smart list when rule is set, after
// the user's other lists and returns its id. A name the user already has
// returns ErrConflict, and a smart list above MaxSmartListsPerUser ErrLimit.
func (s Store) AddFavoriteList(ctx context.Context, userID int64, list FavoriteList, rule *SmartRule) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	list.Kind = ListKindUser
	if rule != nil {
		list.Kind = ListKindSmart
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM favorite_list WHERE user_id = ? AND kind = 'smart'", userID).Scan(&count); err != nil {
			return 0, err
		}
		if count >= MaxSmartListsPerUser {
			return 0, ErrLimit
		}
	}
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(sort_order), -1) + 1 FROM favorite_list WHERE user_id = ?", userID).Scan(&list.SortOrder); err != nil {
		return 0, err
	}
	id, err := insertFavoriteList(ctx, tx, userID, list)
	if err != nil {
		return 0, favoriteListWriteError(err)
	}
	if rule != nil {
		if err := saveListRuleTx(ctx, tx, userID, id, *rule); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func insertFavoriteList(ctx context.Context, tx *sql.Tx, userID int64, list FavoriteList) (int64, error) {
	return sqlutil.InsertID(ctx, tx, `
		INSERT INTO favorite_list (user_id, name, description, icon, sort_order, kind)
		VALUES (?, ?, ?, ?, ?, ?)
	`, userID, list.Name, list.Description, list.Icon, list.SortOrder, list.Kind)
}

func favoriteListWriteError(err error) error {
	if strings.Contains(strings.ToLower(err.Error()), "unique") {
		return ErrConflict
	}
	return err
}

// SaveFavoriteList writes a list's name, description, icon, and place, and its
// rule when one is given. A name another list has returns ErrConflict.
func (s Store) SaveFavoriteList(ctx context.Context, userID int64, list FavoriteList, rule *SmartRule) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		UPDATE favorite_list
		SET name = ?, description = ?, icon = ?, sort_order = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND user_id = ?
	`, list.Name, list.Description, list.Icon, list.SortOrder, list.ID, userID); err != nil {
		return favoriteListWriteError(err)
	}
	if rule != nil {
		if err := saveListRuleTx(ctx, tx, userID, list.ID, *rule); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// saveListRuleTx stores a list's rule and records its current matches as seen,
// so a rule its owner just wrote shows no new works.
func saveListRuleTx(ctx context.Context, tx *sql.Tx, userID, listID int64, rule SmartRule) error {
	if err := SaveSmartRuleTx(ctx, tx, listID, rule); err != nil {
		return err
	}
	match, err := CompileSmartRule(ctx, tx, userID, rule)
	if err != nil {
		return err
	}
	return markListSeenTx(ctx, tx, listID, match)
}

// markListSeenTx records the current rule matches as seen and forgets works
// that no longer match, so the seen set stays as large as the list.
func markListSeenTx(ctx context.Context, tx *sql.Tx, listID int64, match SmartMatch) error {
	args := append([]any{listID}, match.Args...)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO favorite_list_smart_seen (list_id, work_id)
		SELECT ?, work.id FROM work WHERE `+match.Where+`
		ON CONFLICT(list_id, work_id) DO NOTHING
	`, args...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		DELETE FROM favorite_list_smart_seen
		WHERE list_id = ? AND work_id NOT IN (SELECT work.id FROM work WHERE `+match.Where+`)
	`, args...)
	return err
}

// DeleteFavoriteList deletes one of the user's lists; its works stop being
// favorites unless another list holds them.
func (s Store) DeleteFavoriteList(ctx context.Context, userID, listID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var kind string
	if err := tx.QueryRowContext(ctx, "SELECT kind FROM favorite_list WHERE id = ? AND user_id = ?", listID, userID).Scan(&kind); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if kind == ListKindMarked {
		return ErrMarkedList
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM favorite_list WHERE id = ? AND user_id = ?", listID, userID); err != nil {
		return err
	}
	if err := refreshFavoriteFlagsTx(ctx, tx, favoriteFlagScope{userID: userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// smartListTx loads the scope of one of the user's smart lists for a write.
func smartListTx(ctx context.Context, tx *sql.Tx, userID, listID int64) (FavoriteScope, error) {
	if listID <= 0 {
		return FavoriteScope{}, ErrNotFound
	}
	scope, err := loadFavoriteScope(ctx, tx, userID, listID)
	switch {
	case err != nil:
		return scope, err
	case scope.Kind == "":
		return scope, ErrNotFound
	case scope.Kind != ListKindSmart:
		return scope, ErrNotSmartList
	}
	return scope, nil
}

// MarkSmartListSeen acknowledges every new work of a smart list.
func (s Store) MarkSmartListSeen(ctx context.Context, userID, listID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	scope, err := smartListTx(ctx, tx, userID, listID)
	if err != nil {
		return err
	}
	if err := markListSeenTx(ctx, tx, listID, scope.match); err != nil {
		return err
	}
	return tx.Commit()
}

// ConvertSmartList turns a smart list into a user list that holds exactly the
// works the smart list shows now. Every one of them becomes a favorite.
func (s Store) ConvertSmartList(ctx context.Context, userID, listID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	scope, err := smartListTx(ctx, tx, userID, listID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO favorite_list_item (list_id, work_id)
		SELECT ?, work.id FROM work
		WHERE `+scope.Where+` AND `+ShownWorkSQL+`
		ON CONFLICT(list_id, work_id) DO NOTHING
	`, append([]any{listID}, scope.Args...)...); err != nil {
		return err
	}
	for _, statement := range []string{
		"DELETE FROM favorite_list_smart_tag WHERE list_id = ?",
		"DELETE FROM favorite_list_smart_exclusion WHERE list_id = ?",
		"DELETE FROM favorite_list_smart_seen WHERE list_id = ?",
		"UPDATE favorite_list SET kind = 'user', updated_at = CURRENT_TIMESTAMP WHERE id = ?",
	} {
		if _, err := tx.ExecContext(ctx, statement, listID); err != nil {
			return err
		}
	}
	if err := refreshFavoriteFlagsTx(ctx, tx, favoriteFlagScope{userID: userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// FilledList is a user list written together with its works.
type FilledList struct {
	Name    string
	Icon    string
	WorkIDs []int64
}

// ReplaceFavoriteListsTx gives the user exactly these user lists, in order, in
// place of their user and smart lists.
func ReplaceFavoriteListsTx(ctx context.Context, tx *sql.Tx, userID int64, lists []FilledList) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM favorite_list WHERE user_id = ? AND kind IN "+ManualListKindsSQL, userID); err != nil {
		return err
	}
	for index, list := range lists {
		id, err := insertFavoriteList(ctx, tx, userID, FavoriteList{Name: list.Name, Icon: list.Icon, SortOrder: int64(index), Kind: ListKindUser})
		if err != nil {
			return err
		}
		for position, workID := range list.WorkIDs {
			if _, err := tx.ExecContext(ctx, "INSERT INTO favorite_list_item (list_id, work_id, sort_order) VALUES (?, ?, ?)", id, workID, position); err != nil {
				return err
			}
		}
	}
	return refreshFavoriteFlagsTx(ctx, tx, favoriteFlagScope{userID: userID})
}
