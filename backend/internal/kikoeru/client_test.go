package kikoeru

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func TestWorkCodeFallsBackToOriginalWorkID(t *testing.T) {
	work := Work{OriginalWorkID: 42}

	if got, want := WorkCode(work), testfixture.WorkCode(testfixture.PrefixRJ, 42); got != want {
		t.Fatalf("WorkCode() = %q, want %q", got, want)
	}
}

func TestNormalizeWorkCodeUsesSupportedPrefixesAndLength(t *testing.T) {
	for _, prefix := range []testfixture.WorkCodePrefix{
		testfixture.PrefixRJ,
		testfixture.PrefixBJ,
		testfixture.PrefixVJ,
		testfixture.PrefixCC,
	} {
		code := testfixture.WorkCode(prefix, 0)
		if got := normalizeCatalogWorkCode(strings.ToLower(code)); got != code {
			t.Fatalf("normalizeCatalogWorkCode(%q) = %q, want %q", strings.ToLower(code), got, code)
		}
	}
	for _, code := range []string{"RJ0000", "RJ000000000", "ZZ00000000"} {
		if got := normalizeCatalogWorkCode(code); got != "" {
			t.Fatalf("normalizeCatalogWorkCode(%q) = %q, want empty", code, got)
		}
	}
}

func TestWorkDecodesCurrentPrice(t *testing.T) {
	var work Work
	if err := json.Unmarshal([]byte(`{"id":1,"price":0}`), &work); err != nil {
		t.Fatal(err)
	}
	if work.Price == nil || *work.Price != 0 {
		t.Fatalf("Price = %v, want zero", work.Price)
	}
}

func TestListWorksDecodesMixedLanguageEditionShapes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"works":[
				{"source_id":"RJ00000001","language_editions":[{"workno":"RJ00000001","display_order":1}]},
				{"source_id":"RJ00000002","language_editions":{
					"6":{"workno":"RJ00000006","display_order":3,"edition_id":6,"edition_type":"official"},
					"4":{"workno":"RJ00000004","display_order":1,"edition_id":4,"edition_type":"original"},
					"5":{"workno":"RJ00000005","display_order":2,"edition_id":5,"edition_type":"official"}
				}},
				{"source_id":"RJ00000003","language_editions":null}
			],
			"pagination":{"page":1,"pageSize":3,"totalCount":3}
		}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, server.Client()).ListWorks(context.Background(), 1, 3, "")
	if err != nil {
		t.Fatalf("ListWorks() error = %v", err)
	}
	if len(page.Works) != 3 {
		t.Fatalf("len(page.Works) = %d, want 3", len(page.Works))
	}
	if got := page.Works[0].LanguageEditions; len(got) != 1 || got[0].WorkNo != "RJ00000001" {
		t.Fatalf("array language editions = %+v", got)
	}
	sparse := page.Works[1].LanguageEditions
	if len(sparse) != 3 || sparse[0].WorkNo != "RJ00000004" || sparse[1].WorkNo != "RJ00000005" || sparse[2].WorkNo != "RJ00000006" {
		t.Fatalf("sparse language editions = %+v", sparse)
	}
	if got := page.Works[2].LanguageEditions; got != nil {
		t.Fatalf("null language editions = %+v, want nil", got)
	}
}

func TestWorkDecodesConfirmedOtherLanguageEditions(t *testing.T) {
	var work Work
	if err := json.Unmarshal([]byte(`{
		"source_id":"RJ00000000",
		"other_language_editions_in_db":[
			{"id":2,"lang":"CHI_HANS","title":"Simplified title","source_id":"RJ00000001","is_original":false,"source_type":"DLsite"}
		]
	}`), &work); err != nil {
		t.Fatal(err)
	}
	if len(work.OtherLanguageEditions) != 1 {
		t.Fatalf("other language editions = %+v", work.OtherLanguageEditions)
	}
	edition := work.OtherLanguageEditions[0]
	if edition.SourceID != "RJ00000001" || edition.Language != "CHI_HANS" || edition.Title != "Simplified title" || edition.IsOriginal {
		t.Fatalf("other language edition = %+v", edition)
	}
}

func TestTagNameForLanguagesNormalizesI18nKeys(t *testing.T) {
	tag := Tag{
		Name: "Base tag",
		I18n: map[string]LocalizedTag{
			"zh_Hant": {Name: "Traditional tag"},
		},
	}
	if got := TagNameForLanguages(tag, []string{"zh-Hant"}); got != "Traditional tag" {
		t.Fatalf("TagNameForLanguages() = %q, want Traditional tag", got)
	}
}

func TestWorkRejectsNonNumericLanguageEditionObject(t *testing.T) {
	var work Work
	err := json.Unmarshal([]byte(`{"language_editions":{"origin":{"workno":"RJ00000001"}}}`), &work)
	if err == nil {
		t.Fatal("json.Unmarshal() accepted a non-numeric language_editions object key")
	}
}

func TestAcceptLanguageIsSentAsHint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept-Language"); got != "zh-TW, zh-Hant;q=0.9" {
			t.Fatalf("Accept-Language = %q, want zh-TW, zh-Hant;q=0.9", got)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"works":[],"pagination":{}}`))
			return
		}
		_, _ = w.Write([]byte(`{"works":[],"pagination":{}}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, server.Client()).WithAcceptLanguage("zh-TW, zh-Hant;q=0.9")
	if _, err := client.ListWorks(context.Background(), 1, 10, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PopularWorks(context.Background(), 1, 10); err != nil {
		t.Fatal(err)
	}
}

func TestReadLimitedJSONBodyRejectsOversizedResponse(t *testing.T) {
	if _, err := readLimitedJSONBody(endlessTestReader{}, maxKikoeruJSONBytes); err == nil {
		t.Fatal("readLimitedJSONBody() accepted an oversized response")
	}
}

type endlessTestReader struct{}

func (endlessTestReader) Read(buffer []byte) (int, error) {
	for index := range buffer {
		buffer[index] = 'x'
	}
	return len(buffer), nil
}

func TestDefaultClientAllowsOnlyItsConfiguredPrivateOrigin(t *testing.T) {
	var escaped atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		escaped.Store(true)
		_ = json.NewEncoder(w).Encode("unexpected")
	}))
	defer other.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/health" {
			http.Redirect(w, request, other.URL+"/escaped", http.StatusFound)
			return
		}
		http.NotFound(w, request)
	}))
	defer origin.Close()

	if err := NewClient(origin.URL, nil).Health(context.Background()); err == nil {
		t.Fatal("default client followed a redirect outside the configured origin")
	}
	if escaped.Load() {
		t.Fatal("default client reached the unconfigured origin")
	}
}

func TestListWorksFallsBackToLocalFilterWhenSearchFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/RJ00000002":
			http.Error(w, "search unavailable", http.StatusInternalServerError)
		case "/api/works":
			writeTestJSON(t, w, WorksPage{
				Works: []Work{
					{Title: "first", SourceID: "RJ00000001"},
					{Title: "second", OriginalWorkID: 2},
				},
				Pagination: Pagination{Page: 1, PageSize: 20, TotalCount: 2},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewNumber178Client(server.URL, server.Client())
	page, err := client.ListWorks(context.Background(), 1, 20, "RJ00000002")
	if err != nil {
		t.Fatalf("ListWorks() error = %v", err)
	}
	if len(page.Works) != 1 {
		t.Fatalf("len(page.Works) = %d, want 1", len(page.Works))
	}
	if got := WorkCode(page.Works[0]); got != "RJ00000002" {
		t.Fatalf("filtered work code = %q, want RJ00000002", got)
	}
}

func TestFindWorkByCodeTrustsCompleteSearchWithoutReadingPages(t *testing.T) {
	worksRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/RJ00000002":
			writeTestJSON(t, w, WorksPage{
				Works:      []Work{{Title: "other", SourceID: "RJ00000001"}},
				Pagination: Pagination{Page: 1, PageSize: 20, TotalCount: 1},
			})
		case "/api/works":
			worksRequested = true
			writeTestJSON(t, w, WorksPage{Works: []Work{{SourceID: "RJ00000001"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	_, _, err := NewNumber178Client(server.URL, server.Client()).FindWorkByCode(context.Background(), "RJ00000002")
	if !errors.Is(err, ErrWorkNotFound) {
		t.Fatalf("FindWorkByCode() error = %v, want ErrWorkNotFound", err)
	}
	if worksRequested {
		t.Fatal("FindWorkByCode() read the catalog pages after a complete search")
	}
}

func TestFindWorkByCodeReadsPagesWhenSearchDoesNotShowEveryMatch(t *testing.T) {
	cases := map[string]WorksPage{
		// A source that caps its search pages below the 20 asked for.
		"capped page": {
			Works:      []Work{{SourceID: "RJ00000001"}},
			Pagination: Pagination{Page: 1, PageSize: 12, TotalCount: 15},
		},
		// A source whose search matches no codes and reports nothing.
		"empty without pagination": {Works: []Work{}},
		// A short page with no total proves nothing either.
		"short page without total": {Works: []Work{{SourceID: "RJ00000001"}}},
	}
	for name, searchPage := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/search/RJ00000002":
					writeTestJSON(t, w, searchPage)
				case "/api/works":
					writeTestJSON(t, w, WorksPage{
						Works:      []Work{{SourceID: "RJ00000001"}, {SourceID: "RJ00000002"}},
						Pagination: Pagination{Page: 1, PageSize: 100, TotalCount: 2},
					})
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			work, _, err := NewNumber178Client(server.URL, server.Client()).FindWorkByCode(context.Background(), "RJ00000002")
			if err != nil {
				t.Fatalf("FindWorkByCode() error = %v, want the work found by the page scan", err)
			}
			if got := WorkCode(work); got != "RJ00000002" {
				t.Fatalf("found work code = %q, want RJ00000002", got)
			}
		})
	}
}

func TestFindWorkByCodeReadsPagesWhenSearchFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/RJ00000002":
			http.Error(w, "search unavailable", http.StatusInternalServerError)
		case "/api/works":
			writeTestJSON(t, w, WorksPage{
				Works:      []Work{{SourceID: "RJ00000001"}, {SourceID: "RJ00000002"}},
				Pagination: Pagination{Page: 1, PageSize: 100, TotalCount: 2},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	work, _, err := NewNumber178Client(server.URL, server.Client()).FindWorkByCode(context.Background(), "RJ00000002")
	if err != nil {
		t.Fatalf("FindWorkByCode() error = %v", err)
	}
	if got := WorkCode(work); got != "RJ00000002" {
		t.Fatalf("found work code = %q, want RJ00000002", got)
	}
}

func TestSearchWorksDoesNotFallbackWhenSearchFails(t *testing.T) {
	worksRequested := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/$age:general$ $-price:1$":
			http.Error(w, "search unavailable", http.StatusInternalServerError)
		case "/api/works":
			worksRequested = true
			writeTestJSON(t, w, WorksPage{Works: []Work{{SourceID: "RJ00000001"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewNumber178Client(server.URL, server.Client())
	if _, err := client.SearchWorksSortedSeeded(context.Background(), 1, 20, "$age:general$ $-price:1$", "id", "asc", ""); err == nil {
		t.Fatal("SearchWorksSortedSeeded() error = nil, want error")
	}
	if worksRequested {
		t.Fatal("SearchWorksSortedSeeded() requested unfiltered works fallback")
	}
}

func TestListWorksDoesNotFallbackWithoutCompatibilityMode(t *testing.T) {
	server := newSortRejectingWorksServer(t)
	defer server.Close()

	client := NewClient(server.URL, server.Client())
	if _, err := client.ListWorks(context.Background(), 1, 12, ""); err == nil {
		t.Fatal("ListWorks() error = nil, want error")
	}
}

func TestListWorksFallsBackWithoutSortParamsForNumber178(t *testing.T) {
	server := newSortRejectingWorksServer(t)
	defer server.Close()

	client := NewNumber178Client(server.URL, server.Client())
	page, err := client.ListWorks(context.Background(), 1, 12, "")
	if err != nil {
		t.Fatalf("ListWorks() error = %v", err)
	}
	if len(page.Works) != 1 {
		t.Fatalf("len(page.Works) = %d, want 1", len(page.Works))
	}
}

func TestListWorksSortedForwardsOrderAndDirection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("order"); got != "dl_count" {
			t.Fatalf("order = %q, want dl_count", got)
		}
		if got := r.URL.Query().Get("sort"); got != "asc" {
			t.Fatalf("sort = %q, want asc", got)
		}
		writeTestJSON(t, w, WorksPage{Works: []Work{{SourceID: "RJ00000001"}}})
	}))
	defer server.Close()

	client := NewClient(server.URL, server.Client())
	if _, err := client.ListWorksSorted(context.Background(), 1, 12, "", "dl_count", "asc"); err != nil {
		t.Fatalf("ListWorksSorted() error = %v", err)
	}
}

func TestListWorksSortedForwardsCompoundSearch(t *testing.T) {
	const query = `$tag:耳かき$ $-tag:男性向け$ $va:Example Voice$`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Path; got != "/api/search/"+query {
			t.Fatalf("path = %q, want %q", got, "/api/search/"+query)
		}
		if got := r.URL.Query().Get("includeTranslationWorks"); got != "true" {
			t.Fatalf("includeTranslationWorks = %q, want true", got)
		}
		writeTestJSON(t, w, WorksPage{})
	}))
	defer server.Close()

	client := NewClient(server.URL, server.Client())
	if _, err := client.ListWorksSorted(context.Background(), 1, 12, query, "create_date", "desc"); err != nil {
		t.Fatalf("ListWorksSorted() error = %v", err)
	}
}

func TestListWorksSortedDoesNotRequestTranslationsWithoutKeyword(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("includeTranslationWorks"); got != "" {
			t.Fatalf("includeTranslationWorks = %q, want empty", got)
		}
		writeTestJSON(t, w, WorksPage{})
	}))
	defer server.Close()

	client := NewClient(server.URL, server.Client())
	if _, err := client.ListWorksSorted(context.Background(), 1, 12, "", "create_date", "desc"); err != nil {
		t.Fatalf("ListWorksSorted() error = %v", err)
	}
}

func TestListWorksSortedSeededForwardsGenericRandomParameters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("order"); got != "random" {
			t.Fatalf("order = %q, want random", got)
		}
		if got := r.URL.Query().Get("seed"); got != "2468" {
			t.Fatalf("seed = %q, want 2468", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"works":[],"pagination":{"totalCount":0}}`))
	}))
	defer server.Close()
	client := NewClient(server.URL, server.Client())
	if _, err := client.ListWorksSortedSeeded(context.Background(), 1, 12, "", "random", "desc", "2468"); err != nil {
		t.Fatalf("ListWorksSortedSeeded() error = %v", err)
	}
}

func TestTagNamePrefersRequestedLocalization(t *testing.T) {
	tag := Tag{
		Name: "中文",
		I18n: map[string]LocalizedTag{
			"ja-jp": {Name: "日本語"},
		},
	}
	if got := TagName(tag, "ja_JP"); got != "日本語" {
		t.Fatalf("TagName() = %q, want 日本語", got)
	}
	if got := TagName(tag, "fr-fr"); got != "中文" {
		t.Fatalf("TagName() fallback = %q, want 中文", got)
	}
}

func TestTagNameForLanguagesUsesTheFirstAvailableLocalization(t *testing.T) {
	tag := Tag{
		Name: "Base name",
		I18n: map[string]LocalizedTag{
			"en-us": {Name: "English"},
			"ja-jp": {Name: "Japanese"},
		},
	}
	if got := TagNameForLanguages(tag, []string{"zh-cn", "en-us", "ja-jp"}); got != "English" {
		t.Fatalf("TagNameForLanguages() = %q, want English", got)
	}
}

func TestPopularWorksPostsRecommenderRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/recommender/popular" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Page     int `json:"page"`
			PageSize int `json:"pageSize"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload.Page != 1 || payload.PageSize != 100 {
			t.Fatalf("payload = %+v, want page 1 pageSize 100", payload)
		}
		writeTestJSON(t, w, WorksPage{
			Works:      []Work{{Title: "popular", SourceID: "RJ00000001"}},
			Pagination: Pagination{Page: 1, PageSize: 100, TotalCount: 100},
		})
	}))
	defer server.Close()

	client := NewClient(server.URL, server.Client())
	page, err := client.PopularWorks(context.Background(), 1, 100)
	if err != nil {
		t.Fatalf("PopularWorks() error = %v", err)
	}
	if len(page.Works) != 1 || WorkCode(page.Works[0]) != "RJ00000001" {
		t.Fatalf("works = %+v", page.Works)
	}
}

func newSortRejectingWorksServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/works" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("order") != "" || r.URL.Query().Get("sort") != "" {
			http.Error(w, "invalid sort", http.StatusBadRequest)
			return
		}
		writeTestJSON(t, w, WorksPage{
			Works:      []Work{{Title: "second", OriginalWorkID: 2}},
			Pagination: Pagination{Page: 1, PageSize: 12, TotalCount: 1},
		})
	}))
	return server
}

func TestTracksNormalizesRelativeURLs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tracks/10" || r.URL.Query().Get("v") != "2" {
			http.NotFound(w, r)
			return
		}
		writeTestJSON(t, w, []Track{
			{
				Title:          "root",
				MediaStreamURL: "/media/root.mp3",
				Children: []Track{
					{Title: "child", MediaDownloadURL: "download/child.mp3"},
				},
			},
		})
	}))
	defer server.Close()

	client := NewClient(server.URL, server.Client())
	tracks, _, err := client.Tracks(context.Background(), 10)
	if err != nil {
		t.Fatalf("Tracks() error = %v", err)
	}
	if got := tracks[0].MediaStreamURL; got != server.URL+"/media/root.mp3" {
		t.Fatalf("root stream URL = %q, want absolute URL", got)
	}
	if got := tracks[0].Children[0].MediaDownloadURL; got != server.URL+"/download/child.mp3" {
		t.Fatalf("child download URL = %q, want absolute URL", got)
	}
}

func writeTestJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}
