package metadatatags_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
)

// Reading several tags at once keeps each tag's names, merged sources and
// visibility its own.
func TestReadingSeveralTagsKeepsEachTagsOwnDetails(t *testing.T) {
	db := openTagDB(t)
	ctx := context.Background()
	var first, hidden, merged int64
	tagTx(t, db, func(tx *sql.Tx) error {
		var err error
		if first, err = metadatatags.CreateTx(ctx, tx, "Example first tag", 0); err != nil {
			return err
		}
		if hidden, err = metadatatags.CreateTx(ctx, tx, "Example hidden tag", 0); err != nil {
			return err
		}
		if merged, err = metadatatags.CreateTx(ctx, tx, "Example merged tag", 0); err != nil {
			return err
		}
		if err = metadatatags.SetNameTx(ctx, tx, first, "en-us", "Example first name", 0); err != nil {
			return err
		}
		return metadatatags.MergeTx(ctx, tx, merged, hidden)
	})
	execTag(t, db, "UPDATE metadata_tag SET hidden=1 WHERE tag_id=?", hidden)

	ids := []int64{first, hidden, merged, 1 << 40}
	tags, err := metadatatags.LoadMany(ctx, db, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 {
		t.Fatalf("loaded %d tags, want 3", len(tags))
	}
	names := func(values []metadatatags.Name) []string {
		result := []string{}
		for _, value := range values {
			result = append(result, value.Name)
		}
		slices.Sort(result)
		return result
	}
	if got := names(tags[first].Names); !slices.Equal(got, []string{"Example first name", "Example first tag"}) {
		t.Fatalf("first tag names = %v", got)
	}
	if got := names(tags[hidden].Names); !slices.Equal(got, []string{"Example hidden tag"}) {
		t.Fatalf("hidden tag names = %v", got)
	}
	if len(tags[first].MergedFrom) != 0 || !slices.Equal(tags[hidden].MergedFrom, []int64{merged}) {
		t.Fatalf("merged sources = %v and %v", tags[first].MergedFrom, tags[hidden].MergedFrom)
	}
	if tags[first].ResolvedHidden || !tags[hidden].ResolvedHidden || !tags[merged].ResolvedHidden {
		t.Fatalf("resolved hidden = %v, %v, %v", tags[first].ResolvedHidden, tags[hidden].ResolvedHidden, tags[merged].ResolvedHidden)
	}

	searchNames, err := metadatatags.SearchNamesMany(ctx, db, []int64{first, hidden, 1 << 40})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(searchNames[first]); slices.Contains(got, "Example merged tag") || !slices.Contains(got, "Example first name") {
		t.Fatalf("first tag search names = %v", got)
	}
	if got := names(searchNames[hidden]); !slices.Contains(got, "Example merged tag") || slices.Contains(got, "Example first name") {
		t.Fatalf("merge target search names = %v", got)
	}
	if empty, ok := searchNames[1<<40]; !ok || empty == nil || len(empty) != 0 {
		t.Fatalf("unknown tag search names = %#v", empty)
	}
}
