package personal

import (
	"context"
	"errors"
	"testing"
)

// The favorite flag follows the lists through every change to them: it is set
// for exactly the works an account put in a user or smart list by hand, and a
// change by one account leaves the other's flags alone.
func TestFavoriteFlagFollowsEveryListChange(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	ctx := context.Background()
	const reader, other = 101, 102
	execFixture(t, store.DB, `INSERT INTO user_account (id, username, display_name, role) VALUES
		(101, 'favorite-reader', 'Favorite Reader', 'user'), (102, 'favorite-other', 'Favorite Other', 'user')`)
	execFixture(t, store.DB, `INSERT INTO work (id, primary_code, title) VALUES
		(201, 'RJ00000201', 'Example Work 1'), (202, 'RJ00000202', 'Example Work 2'), (203, 'RJ00000203', 'Example Work 3')`)
	execFixture(t, store.DB, `INSERT INTO user_tag (id, user_id, name) VALUES (301, 101, 'Example Tag')`)
	execFixture(t, store.DB, `INSERT INTO user_work_tag (user_id, work_id, user_tag_id) VALUES (101, 203, 301)`)
	flagged := func(user int64) string {
		t.Helper()
		var works string
		if err := store.DB.QueryRow(`SELECT COALESCE(group_concat(work_id, ','), '') FROM (
			SELECT work_id FROM user_work_state WHERE user_id = ? AND favorite = 1 ORDER BY work_id)`, user).Scan(&works); err != nil {
			t.Fatal(err)
		}
		return works
	}
	expect := func(step, want string) {
		t.Helper()
		if got := flagged(reader); got != want {
			t.Fatalf("%s: favorites = %q, want %q", step, got, want)
		}
		if got := flagged(other); got != "201" {
			t.Fatalf("%s: the other account's favorites = %q", step, got)
		}
	}
	add := func(user int64, name string, rule *SmartRule) int64 {
		t.Helper()
		id, err := store.AddFavoriteList(ctx, user, FavoriteList{Name: name}, rule)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	otherList := add(other, "Study", nil)
	if err := store.ChangeFavoriteMembership(ctx, other, []int64{201}, map[int64]bool{otherList: true}); err != nil {
		t.Fatal(err)
	}
	study, sleep := add(reader, "Study", nil), add(reader, "Sleep", nil)
	smart := add(reader, "Tagged", &SmartRule{Require: []SmartRuleTag{{Kind: SmartTagUser, ID: 301}}})
	expect("a rule match alone", "")

	if err := store.ChangeFavoriteMembership(ctx, reader, []int64{201, 202}, map[int64]bool{study: true, sleep: true}); err != nil {
		t.Fatal(err)
	}
	expect("adding two works", "201,202")
	if favorite, err := store.SetWorkFavoriteLists(ctx, reader, 202, map[int64]bool{sleep: true}); err != nil || !favorite {
		t.Fatalf("leaving one of two lists: favorite=%v %v", favorite, err)
	}
	if err := store.DeleteFavoriteList(ctx, reader, sleep); err != nil {
		t.Fatal(err)
	}
	expect("deleting the only list of a work", "201")
	if err := store.ConvertSmartList(ctx, reader, smart); err != nil {
		t.Fatal(err)
	}
	expect("converting the smart list", "201,203")
	if favorite, err := store.SetWorkFavoriteLists(ctx, reader, 201, nil); err != nil || favorite {
		t.Fatalf("leaving every list: favorite=%v %v", favorite, err)
	}
	expect("leaving every list", "203")

	// A refused change leaves the lists and the flags as they were.
	if err := store.ChangeFavoriteMembership(ctx, reader, []int64{202, 999}, map[int64]bool{study: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown work = %v", err)
	}
	if err := store.ChangeFavoriteMembership(ctx, reader, []int64{202}, map[int64]bool{otherList: true}); !errors.Is(err, ErrInvalidListID) {
		t.Fatalf("another account's list = %v", err)
	}
	expect("refused changes", "203")
}
