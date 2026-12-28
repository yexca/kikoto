package httpapi

import (
	"reflect"
	"testing"

	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func TestRemoteDefaultMetadataKeepsCardTagLanguageFallback(t *testing.T) {
	t.Parallel()
	work := kikoeru.Work{SourceID: testfixture.WorkCode(testfixture.PrefixRJ, 0), Title: "Example Work", Tags: []kikoeru.Tag{
		{Name: "Example base A", I18n: map[string]kikoeru.LocalizedTag{"zh-cn": {Name: "Example simplified A"}}},
		{Name: "Example base B", I18n: map[string]kikoeru.LocalizedTag{"ENG": {Name: "Example English B"}}},
	}}
	languages := []string{"zh-cn", "en-us", "ja-jp"}
	card := newRemoteCatalogProjectorWithLanguages(languages).project(1, work)
	if !reflect.DeepEqual(card.Tags, []string{"Example simplified A", "Example English B"}) {
		t.Fatalf("card tags=%v, want normalized language aliases and per-tag fallback", card.Tags)
	}
	view := remoteWorkMetadataPresentation(work, languages)
	if len(view.Variants) != 1 || !reflect.DeepEqual(view.Variants[0].Tags, card.Tags) {
		t.Fatalf("detail=%+v card tags=%v", view, card.Tags)
	}
}

// A remote-only work has one title in every language and tags in the viewer's
// language, so its presentation offers no other language to switch to.
func TestRemoteWorkMetadataPresentationOffersOnlyItsDefaultLanguage(t *testing.T) {
	t.Parallel()
	work := kikoeru.Work{
		SourceID: "RJ00000040",
		Title:    "Source title",
		LanguageEditions: kikoeru.LanguageEditionList{
			{WorkNo: "RJ00000040", Language: "JPN", DisplayOrder: 1},
		},
		Tags: []kikoeru.Tag{{
			Name: "Base tag",
			I18n: map[string]kikoeru.LocalizedTag{
				"JPN": {Name: "Japanese tag"},
				"ENG": {Name: "English tag"},
			},
		}},
	}
	for _, tc := range []struct {
		languages     []string
		language, tag string
		origin        bool
	}{
		{[]string{"zh-TW"}, "zh-tw", "Base tag", false},
		{[]string{"en-us", "ja-jp"}, "en-us", "English tag", false},
		{[]string{"zh-tw", "ja-jp"}, "ja-jp", "Japanese tag", true},
	} {
		want := workMetadataPresentation{DefaultVariantKey: tc.language, Variants: []workMetadataVariant{
			{Key: tc.language, Language: tc.language, Title: "Source title", Tags: []string{tc.tag}, Origin: tc.origin},
		}}
		if got := remoteWorkMetadataPresentation(work, tc.languages); !reflect.DeepEqual(got, want) {
			t.Fatalf("%v presentation = %+v, want %+v", tc.languages, got, want)
		}
	}
}

func TestRemoteCatalogProjectorPreservesCustomRequestLanguage(t *testing.T) {
	t.Parallel()
	work := kikoeru.Work{
		SourceID: "RJ00000041",
		Tags: []kikoeru.Tag{{
			Name: "Base tag",
			I18n: map[string]kikoeru.LocalizedTag{
				"zh_Hant": {Name: "Traditional tag"},
			},
		}},
	}
	projected := newRemoteCatalogProjectorWithLanguages([]string{"zh-Hant"}).project(1, work)
	if len(projected.Tags) != 1 || projected.Tags[0] != "Traditional tag" {
		t.Fatalf("projected tags = %v", projected.Tags)
	}
}
