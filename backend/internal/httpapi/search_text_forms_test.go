package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/yexca/kikoto/backend/internal/library"
)

// The creator lists, their suggestions, and the filter over a remote page
// match a name in any script, as the Library search does.
func TestCreatorSearchesMatchHanAndKanaForms(t *testing.T) {
	circles := []circleSummary{{DisplayName: "桜のサークル"}, {DisplayName: "Other", Aliases: []string{"龍宮"}}}
	voices := []voiceSummary{{DisplayName: "例澤愛"}, {DisplayName: "Other"}}
	remote := []remoteWorkSummary{{Title: "黒猫", VoiceActors: []string{"例澤愛"}}}
	for _, query := range []string{"樱の", "櫻のさーくる", "ｻｰｸﾙ"} {
		if got := filterCircleSummaries(circles, query, ""); len(got) != 1 || got[0].DisplayName != "桜のサークル" {
			t.Errorf("circles for %q = %+v, want the first", query, got)
		}
	}
	if got := filterCircleSummaries(circles, "龙宫", ""); len(got) != 1 || got[0].DisplayName != "Other" {
		t.Errorf("circles by alias = %+v, want the second", got)
	}
	if got := filterVoiceSummaries(voices, "例泽爱", "", ""); len(got) != 1 {
		t.Errorf("voices = %+v, want one", got)
	}
	for _, query := range []string{"黑猫", "va:例沢愛"} {
		if got := filterRemoteWorkSummaries(remote, library.ParseSearchClauses(query)); len(got) != 1 {
			t.Errorf("remote works for %q = %+v, want one", query, got)
		}
	}
}

func TestMetadataSuggestionsMatchHanForms(t *testing.T) {
	t.Parallel()
	fixture := newMetadataSuggestionFixture(t)
	if _, err := fixture.server.db.Exec("INSERT INTO person (display_name) VALUES ('例澤愛')"); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	fixture.server.suggestVoices(response, metadataSuggestionRequest("/api/metadata-suggestions/voices?q="+url.QueryEscape("泽爱"), &fixture.actor))
	var got metadataSuggestionResponse[voiceSuggestion]
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "例澤愛" {
		t.Fatalf("suggestions = %+v, want the one voice actor", got.Items)
	}
}
