package httpapi

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/metasync"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func TestMetadataLanguageVariantsNameSharedTagsForViewerAndSelectProjectedSource(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	ctx := context.Background()
	var provider int64
	if err := db.QueryRow("SELECT id FROM metadata_provider WHERE code='dlsite'").Scan(&provider); err != nil {
		t.Fatal(err)
	}
	works := []int64{}
	for ordinal := 0; ordinal < 3; ordinal++ {
		works = append(works, metadataReviewExec(t, db, "INSERT INTO work(primary_code,title) VALUES (?,?)", testfixture.WorkCode(testfixture.PrefixRJ, ordinal), "Synthetic title "+[]string{"Japanese", "Chinese", "English"}[ordinal]))
	}
	logical := metadataReviewExec(t, db, "INSERT INTO logical_work(canonical_work_id,canonical_code) VALUES (?,?)", works[0], testfixture.WorkCode(testfixture.PrefixRJ, 0))
	for ordinal, work := range works {
		code := testfixture.WorkCode(testfixture.PrefixRJ, ordinal)
		language := []string{"JPN", "CHI_HANS", "ENG"}[ordinal]
		locale := []string{"ja-jp", "zh-cn", "en-us"}[ordinal]
		metadataReviewExec(t, db, "INSERT INTO work_edition(work_id,logical_work_id,provider_id,primary_code,metadata_language,is_canonical) VALUES (?,?,?,?,?,?)", work, logical, provider, code, language, ordinal == 0)
		metadataReviewExec(t, db, "INSERT INTO dlsite_metadata_variant(logical_work_id,work_id,provider_id,external_id,edition_language,request_locale,title,tags_json) VALUES (?,?,?,?,?,?,?,'[]')", logical, work, provider, code, language, locale, "Synthetic title "+[]string{"Japanese", "Chinese", "English"}[ordinal])
		metadataReviewExec(t, db, "INSERT INTO work_dlsite_genre(work_id,genre_id) VALUES (?,1)", work)
	}
	metadataReviewExec(t, db, "INSERT INTO dlsite_genre_name(genre_id,language,name) VALUES (1,'ja-jp','Synthetic Japanese tag'),(1,'zh-cn','合成中文标签')")
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	tag, err := metadatatags.EnsureGenreTx(ctx, tx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := metadatatags.SetNameTx(ctx, tx, tag, "en-us", "Synthetic manual English tag", 0); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := metasync.ProjectDLsiteMetadata(ctx, db, metadatatags.StoredLanguages); err != nil {
		t.Fatal(err)
	}
	s := NewServer(db, config.Config{})
	// Every edition honors the viewer's metadata preference and names its
	// fixed tag set in it, independently of the selected display language.
	viewer, viewerCtx := metadataLanguageUser(t, db, "synthetic-tag-language-zh")
	if response := patchMetadataLanguages(t, s, viewer, `{"metadataLanguages":["zh-cn"]}`); response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body.String())
	}
	for _, work := range works {
		view, err := s.loadWorkMetadataPresentation(withMetadataLanguageMemo(viewerCtx), work)
		if err != nil {
			t.Fatal(err)
		}
		if view.DefaultVariantKey != testfixture.WorkCode(testfixture.PrefixRJ, 1) {
			t.Fatalf("work %d default=%s", work, view.DefaultVariantKey)
		}
		for _, variant := range view.Variants {
			if !reflect.DeepEqual(variant.Tags, []string{"合成中文标签"}) {
				t.Fatalf("%s variant tags=%v, want the viewer's name", variant.Language, variant.Tags)
			}
		}
	}
	var title string
	if err := db.QueryRow("SELECT title FROM work WHERE id=?", works[0]).Scan(&title); err != nil {
		t.Fatal(err)
	}
	// The stored projection stays in the original language.
	if title != "Synthetic title Japanese" {
		t.Fatalf("canonical projection title=%q", title)
	}
	tags, err := metadatatags.Read(ctx, db, works[0])
	if err != nil || len(tags) != 1 || tags[0].DisplayName != "Synthetic Japanese tag" {
		t.Fatalf("default projected tags=%v, %v", tags, err)
	}
}

// A work without an edition in the viewer's language shows the same tag names
// in detail as on its card, whatever language its title is in.
func TestDetailTagsMatchCardWithoutEditionInViewerLanguage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, edition, locale, viewer, setup, defaultLanguage, tag string
	}{
		{name: "original title", edition: "JPN", locale: "ja-jp", viewer: `["zh-cn"]`, defaultLanguage: "ja-jp", tag: "合成中文标签"},
		{name: "manual title", edition: "JPN", locale: "ja-jp", viewer: `["zh-cn"]`, defaultLanguage: "zh-cn", tag: "合成中文标签",
			setup: `INSERT INTO work_manual_override(work_id,field_name,language,value_json) VALUES (?1,'title','zh-cn','"Synthetic manual title"')`},
		{name: "accepted translation", edition: "JPN", locale: "ja-jp", viewer: `["zh-cn"]`, defaultLanguage: "zh-cn", tag: "合成中文标签",
			setup: `INSERT INTO work_llm_translation(work_id,language,field_name,value_text,source_hash,source_text,source_work_id) VALUES (?1,'zh-cn','title','Synthetic translated title','synthetic-hash','Synthetic original title',?1)`},
		{name: "no preference", edition: "KO_KR", locale: "ko-kr", defaultLanguage: "ko-kr", tag: "合成日本語タグ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openMigratedTestDB(t)
			ctx := context.Background()
			var provider int64
			if err := db.QueryRow("SELECT id FROM metadata_provider WHERE code='dlsite'").Scan(&provider); err != nil {
				t.Fatal(err)
			}
			code := testfixture.WorkCode(testfixture.PrefixRJ, 0)
			work := metadataReviewExec(t, db, "INSERT INTO work(primary_code,title) VALUES (?,'Synthetic original title')", code)
			logical := metadataReviewExec(t, db, "INSERT INTO logical_work(canonical_work_id,canonical_code) VALUES (?,?)", work, code)
			metadataReviewExec(t, db, "INSERT INTO work_edition(work_id,logical_work_id,provider_id,primary_code,metadata_language,is_canonical) VALUES (?,?,?,?,?,1)", work, logical, provider, code, tc.edition)
			metadataReviewExec(t, db, "INSERT INTO dlsite_metadata_variant(logical_work_id,work_id,provider_id,external_id,edition_language,request_locale,title,tags_json) VALUES (?,?,?,?,?,?,'Synthetic original title','[]')", logical, work, provider, code, tc.edition, tc.locale)
			metadataReviewExec(t, db, "INSERT INTO work_dlsite_genre(work_id,genre_id) VALUES (?,1)", work)
			metadataReviewExec(t, db, "INSERT INTO dlsite_genre_name(genre_id,language,name) VALUES (1,'ja-jp','合成日本語タグ'),(1,'zh-cn','合成中文标签'),(1,'ko-kr','합성 태그')")
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := metadatatags.EnsureGenreTx(ctx, tx, 1); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			if err := metasync.ProjectDLsiteMetadata(ctx, db, metadatatags.StoredLanguages); err != nil {
				t.Fatal(err)
			}
			if tc.setup != "" {
				metadataReviewExec(t, db, tc.setup, work)
			}
			s := NewServer(db, config.Config{})
			viewer, viewerCtx := metadataLanguageUser(t, db, "synthetic-tag-language")
			if tc.viewer != "" {
				setUserMetadataLanguages(t, db, viewer, tc.viewer)
			}
			cards, err := s.loadProjectedDLsiteTagsBatch(viewerCtx, []int64{work}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cards[work], []string{tc.tag}) {
				t.Fatalf("card tags=%v, want %s", cards[work], tc.tag)
			}
			view, err := s.loadWorkMetadataPresentation(viewerCtx, work)
			if err != nil {
				t.Fatal(err)
			}
			for _, variant := range view.Variants {
				if variant.Key == view.DefaultVariantKey && variant.Language != tc.defaultLanguage {
					t.Fatalf("default language=%s, want %s", variant.Language, tc.defaultLanguage)
				}
				if !reflect.DeepEqual(variant.Tags, cards[work]) {
					t.Fatalf("%s detail tags=%v, card tags=%v", variant.Key, variant.Tags, cards[work])
				}
			}
		})
	}
}
