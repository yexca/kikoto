package codecard

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage/storagetest"
)

// seedCardGenres teaches three genres their Japanese names and the first two
// their Chinese ones, and merges the third's tag into the second's.
func seedCardGenres(t *testing.T, db *sqlutil.DB) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO dlsite_genre_name (genre_id, language, name) VALUES
		(1, 'ja-jp', '合成日本語タグ'), (1, 'zh-cn', '合成中文标签'), (2, 'ja-jp', '統合先タグ'), (2, 'zh-cn', '合并目标标签'), (3, 'ja-jp', '統合元タグ')`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, genre := range []int64{1, 2, 3} {
		if _, err := metadatatags.EnsureGenreTx(ctx, tx, genre); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(`UPDATE metadata_tag SET merged_into_tag_id = (SELECT tag_id FROM metadata_tag WHERE dlsite_genre_id = 2) WHERE dlsite_genre_id = 3`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func storedTagNames(t *testing.T, db *sqlutil.DB, code string, languages ...string) string {
	t.Helper()
	cards, err := Lookup(context.Background(), db, []string{code})
	if err != nil {
		t.Fatal(err)
	}
	names, err := TagNames(context.Background(), db, cards, languages)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(names[code], ",")
}

// A stored card names its tags for each viewer as library works do, and a
// search finds it by a tag's name in any language, not only the one DLsite
// answered in.
func TestCardTagsFollowTheViewerAndAreFoundInAnyLanguage(t *testing.T) {
	db := storagetest.Open(t)
	seedCardGenres(t, db)
	genre := func(id int64, name string) metadatatags.SourceTag {
		return metadatatags.SourceTag{ProviderTag: metadatatags.ProviderTag{Name: name}, GenreID: id}
	}
	for _, card := range []Card{
		{Code: "RJ01000001", Status: StatusFound, Title: "One", Tags: []metadatatags.SourceTag{genre(1, "合成日本語タグ"), genre(9, "未知タグ")}},
		{Code: "RJ01000002", Status: StatusFound, Title: "Two", Tags: []metadatatags.SourceTag{genre(3, "統合元タグ"), genre(2, "統合先タグ")}},
		// DLsite named the genre otherwise when it answered.
		{Code: "RJ01000003", Status: StatusFound, Title: "Three", Tags: []metadatatags.SourceTag{genre(1, "以前の表記")}},
	} {
		if err := Save(context.Background(), db, card, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ code, language, want string }{
		{"RJ01000001", "origin", "合成日本語タグ,未知タグ"},
		{"RJ01000001", "zh-cn", "合成中文标签,未知タグ"},
		{"RJ01000002", "origin", "統合先タグ"},
		{"RJ01000002", "zh-cn", "合并目标标签"},
		{"RJ01000003", "origin", "合成日本語タグ"},
		{"RJ01000003", "zh-cn", "合成中文标签"},
	} {
		if got := storedTagNames(t, db, test.code, test.language); got != test.want {
			t.Errorf("%s tags of %s = %s, want %s", test.language, test.code, got, test.want)
		}
	}
	for name, test := range map[string]struct {
		term Term
		want string
	}{
		"the stored name":           {Term{Kind: TermTag, Value: "以前の表記"}, "RJ01000003"},
		"another language":          {Term{Kind: TermTag, Value: "合成中文标签"}, "RJ01000001,RJ01000003"},
		"another language, as text": {Term{Kind: TermText, Value: "合成中文"}, "RJ01000001,RJ01000003"},
		"the merge target's name":   {Term{Kind: TermTag, Value: "合并目标标签"}, "RJ01000002"},
		"excluding a language":      {Term{Kind: TermTag, Value: "合成中文标签", Exclude: true}, "RJ01000002,RJ01000004"},
		"a name no genre has":       {Term{Kind: TermTag, Value: "別のタグ"}, ""},
	} {
		if got := strings.Join(browseCodes(t, db, BrowseQuery{Terms: []Term{test.term}}), ","); got != test.want {
			t.Errorf("%s: codes %s, want %s", name, got, test.want)
		}
	}
}

// A card stored before cards kept genre ids gets them from its tag names in
// the background, so it needs no new answer from DLsite.
func TestFoldPendingLinksTheTagsOfACardStoredBeforeGenreIDs(t *testing.T) {
	db := storagetest.Open(t)
	seedCardGenres(t, db)
	if _, err := db.Exec(`INSERT INTO code_card (primary_code, status, title, tags_json, fetched_at)
		VALUES ('RJ01000001', 'found', 'One', '["未知タグ","合成日本語タグ"]', '2026-01-02T03:04:05Z')`); err != nil {
		t.Fatal(err)
	}
	if folded, err := FoldPending(context.Background(), db); err != nil || folded != 1 {
		t.Fatalf("folded %d, %v", folded, err)
	}
	if got := browseCodes(t, db, BrowseQuery{Terms: []Term{{Kind: TermTag, Value: "合成中文标签"}}}); !slices.Equal(got, []string{"RJ01000001"}) {
		t.Fatalf("codes by the Chinese name = %v", got)
	}
	if got := storedTagNames(t, db, "RJ01000001", "zh-cn"); got != "未知タグ,合成中文标签" {
		t.Fatalf("tags = %s", got)
	}
}

// A tag without a genre id is found by the name shown for it, also when the
// library learns that name after the card was folded, and when the shared tag
// is no DLsite genre. It is not found by the names of a tag it is not shown as.
func TestATagWithoutAGenreIDIsFoundByTheNameShown(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t)
	if _, err := db.Exec(`INSERT INTO code_card (primary_code, status, title, tags_json, fetched_at) VALUES
		('RJ01000001', 'found', 'One', '["合成日本語タグ"]', '2026-01-02T03:04:05Z'),
		('RJ01000002', 'found', 'Two', '["Custom Tag"]', '2026-01-02T03:04:05Z'),
		('RJ01000003', 'found', 'Three', 'not json', '2026-01-02T03:04:05Z')`); err != nil {
		t.Fatal(err)
	}
	if folded, err := FoldPending(ctx, db); err != nil || folded != 3 {
		t.Fatalf("folded %d, %v", folded, err)
	}
	seedCardGenres(t, db)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// The later tag shares a name with the earlier one, which keeps it.
	for _, tag := range []struct{ name, chinese string }{{"CUSTOM tag", "自定义标签"}, {"Later Tag", "后来的标签"}} {
		id, err := metadatatags.CreateTx(ctx, tx, tag.name, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := metadatatags.SetNameTx(ctx, tx, id, "zh-cn", tag.chinese, 0); err != nil {
			t.Fatal(err)
		}
		if err := metadatatags.SetNameTx(ctx, tx, id, "en-us", "Custom Tag", 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	// One card's first name is another genre's now, and one is not folded yet.
	if _, err := db.Exec(`UPDATE code_card SET tags_json = '["合成日本語タグ","Other"]', genre_ids_json = '[2,0]' WHERE primary_code = 'RJ01000003';
		INSERT INTO code_card (primary_code, status, title, tags_json, fetched_at) VALUES ('RJ01000004', 'found', 'Four', 'not json', '2026-01-02T03:04:05Z')`); err != nil {
		t.Fatal(err)
	}
	if got := browseCodes(t, db, BrowseQuery{Terms: []Term{{Kind: TermTag, Value: "后来的标签"}}}); len(got) != 0 {
		t.Errorf("codes by a tag none is shown as = %v", got)
	}
	for code, name := range map[string]string{"RJ01000001": "合成中文标签", "RJ01000002": "自定义标签"} {
		if got := storedTagNames(t, db, code, "zh-cn"); got != name {
			t.Fatalf("tags of %s = %s, want %s", code, got, name)
		}
		if got := browseCodes(t, db, BrowseQuery{Terms: []Term{{Kind: TermTag, Value: name}}}); !slices.Equal(got, []string{code}) {
			t.Errorf("codes by %s = %v, want %s", name, got, code)
		}
		if got := browseCodes(t, db, BrowseQuery{Terms: []Term{{Kind: TermTag, Value: name, Exclude: true}}}); slices.Contains(got, code) || len(got) != 3 {
			t.Errorf("codes without %s = %v", name, got)
		}
	}
}

// A card refreshed after a fold read it keeps its new text and genre ids.
func TestFoldPendingLeavesACardRefreshedMeanwhile(t *testing.T) {
	db := storagetest.Open(t)
	for _, statement := range []string{
		`INSERT INTO code_card (primary_code, status, title, tags_json, fetched_at) VALUES
			('RJ01000001', 'found', 'One', '[]', '2026-01-02T03:04:05Z'),
			('RJ01000002', 'found', 'Old', '["Old Tag"]', '2026-01-02T03:04:05Z')`,
		// The first card's update stands for the refresh of the second.
		`CREATE TRIGGER refresh_meanwhile AFTER UPDATE OF search_title ON code_card WHEN NEW.primary_code = 'RJ01000001' BEGIN
			UPDATE code_card SET title = 'New', tags_json = '["New Tag"]', genre_ids_json = '[7]', search_title = 'new', search_tags = 'new tag'
			WHERE primary_code = 'RJ01000002';
		END`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := FoldPending(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.QueryRow(`SELECT search_title || '|' || search_tags || '|' || genre_ids_json FROM code_card WHERE primary_code = 'RJ01000002'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "new|new tag|[7]" {
		t.Fatalf("refreshed card = %s", stored)
	}
}

// Folding a card again keeps the genre ids DLsite gave, and a fold goes on
// past its first batch.
func TestFoldPendingKeepsGenreIDsAndFoldsEveryBatch(t *testing.T) {
	db := storagetest.Open(t)
	seedCardGenres(t, db)
	if _, err := db.Exec(`WITH RECURSIVE card(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM card WHERE n <= ?)
		INSERT INTO code_card (primary_code, status, title, tags_json, genre_ids_json, fetched_at)
		SELECT printf('RJ%08d', 1000000 + n), 'found', 'Card', '["合成日本語タグ"]', '[2]', '2026-01-02T03:04:05Z' FROM card`, foldBatch); err != nil {
		t.Fatal(err)
	}
	if folded, err := FoldPending(context.Background(), db); err != nil || folded != foldBatch+1 {
		t.Fatalf("folded %d of %d, %v", folded, foldBatch+1, err)
	}
	var folded int
	if err := db.QueryRow("SELECT COUNT(*) FROM code_card WHERE search_title = 'card' AND genre_ids_json = '[2]'").Scan(&folded); err != nil || folded != foldBatch+1 {
		t.Fatalf("%d cards are folded with their own ids, %v", folded, err)
	}
}

// A code only a voice actor's catalog describes names its tags from the
// source's own localized names, not from the names an earlier crawl stored.
func TestCatalogCardTagsFollowTheViewer(t *testing.T) {
	db := storagetest.Open(t)
	for _, statement := range []string{
		`INSERT INTO person (id, display_name) VALUES (1, 'Example Voice')`,
		`INSERT INTO voice_catalog_item (id, person_id, primary_code, title, tags_json) VALUES (1, 1, 'RJ01000001', 'One', '["来源标签"]')`,
		`INSERT INTO voice_catalog_source (catalog_item_id, provider_id, remote_code, raw_json) VALUES (1, 2, 'RJ01000001',
			'{"tags":[{"id":1,"name":"来源标签","i18n":{"ja-jp":{"name":"日本語名"},"zh-cn":{"name":"中文名"}}}]}')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	cards, err := CatalogCards(context.Background(), db, []string{"RJ01000001"})
	if err != nil {
		t.Fatal(err)
	}
	for language, want := range map[string]string{"origin": "日本語名", "zh-cn": "中文名"} {
		names, err := TagNames(context.Background(), db, cards, []string{language})
		if err != nil || !slices.Equal(names["RJ01000001"], []string{want}) {
			t.Errorf("%s tags = %v, %v; want %s", language, names, err, want)
		}
	}
}
