package dlsite

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func newTestClient(server *httptest.Server) *Client {
	return Endpoints{webBaseURL: server.URL, imageBaseURL: server.URL}.NewClient(server.Client())
}

func TestIsTimeoutRecognizesConfiguredResponseTimeouts(t *testing.T) {
	if !IsTimeout(context.DeadlineExceeded) || !IsTimeout(outbound.ErrResponseReadTimeout) {
		t.Fatal("configured request and response timeouts must be classified as timeout errors")
	}
	if IsTimeout(context.Canceled) {
		t.Fatal("caller cancellation must remain distinct from a timeout")
	}
}

func TestTranslationStatusesAcceptsProviderEmptyArray(t *testing.T) {
	var info TranslationInfo
	if err := json.Unmarshal([]byte(`{"translation_status_for_translator":[]}`), &info); err != nil {
		t.Fatal(err)
	}
	if info.StatusForTranslatorByLang == nil || len(info.StatusForTranslatorByLang) != 0 {
		t.Fatalf("translation statuses = %#v, want an empty map", info.StatusForTranslatorByLang)
	}
}

func TestProductAcceptsNumericKeyedLanguageEditionObjects(t *testing.T) {
	var product Product
	err := json.Unmarshal([]byte(`{
		"workno":"RJ00000000",
		"product_name":"Example",
		"language_editions":{
			"3":{"workno":"RJ00000002","display_order":5,"label":"简体中文","lang":"CHI_HANS"},
			"2":{"workno":"RJ00000000","display_order":1,"label":"日本語","lang":"CHI_HANS,CHI_HANT,JPN"}
		}
	}`), &product)
	if err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if product.ProductName != "Example" || len(product.LanguageEditions) != 2 {
		t.Fatalf("product = %+v", product)
	}
	if got := product.LanguageEditions[0]; got.WorkNo != "RJ00000000" || got.DisplayOrder != 1 {
		t.Fatalf("first edition = %+v", got)
	}
	if got := product.LanguageEditions[0].LanguageTokens(); !reflect.DeepEqual(got, []string{"CHI_HANS", "CHI_HANT", "JPN"}) {
		t.Fatalf("language tokens = %v", got)
	}
	if got := product.LanguageEditions[1]; got.WorkNo != "RJ00000002" {
		t.Fatalf("second edition = %+v", got)
	}
}

func TestProductRejectsNonNumericLanguageEditionObjectKey(t *testing.T) {
	var product Product
	err := json.Unmarshal([]byte(`{"language_editions":{"origin":{"workno":"RJ00000000"}}}`), &product)
	if err == nil || !strings.Contains(err.Error(), "non-numeric key") {
		t.Fatalf("Unmarshal() error = %v, want non-numeric key rejection", err)
	}
}

func TestGenreIDAcceptsPositiveIntegersAndIgnoresOtherValues(t *testing.T) {
	var genres []Genre
	if err := json.Unmarshal([]byte(`[
		{"id":206,"name":"Girl","name_base":"少女"},
		{"id":"7","name":"Comedy"},
		{"id":1.5,"name":"Fractional"},
		{"id":-3,"name":"Negative"},
		{"id":{"value":1},"name":"Object"},
		{"name":"Missing"}
	]`), &genres); err != nil {
		t.Fatalf("Unmarshal() error = %v, want unexpected ids ignored", err)
	}
	got := []GenreID{}
	for _, genre := range genres {
		got = append(got, genre.ID)
	}
	if want := []GenreID{206, 7, 0, 0, 0, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("genre ids = %v, want %v", got, want)
	}
	if genres[0].NameBase != "少女" || genres[5].Name != "Missing" {
		t.Fatalf("genre names = %#v", genres)
	}
}

func TestTranslationStatusesRejectsNonEmptyArray(t *testing.T) {
	var info TranslationInfo
	err := json.Unmarshal([]byte(`{"translation_status_for_translator":[{"lang":"ENG"}]}`), &info)
	if err == nil || !strings.Contains(err.Error(), "object or empty array") {
		t.Fatalf("UnmarshalJSON() error = %v, want non-empty array rejection", err)
	}
}

func TestCandidateSitesUsesWorkCodePrefix(t *testing.T) {
	tests := []struct {
		prefix testfixture.WorkCodePrefix
		want   string
	}{
		{prefix: testfixture.PrefixRJ, want: "maniax,pro"},
		{prefix: testfixture.PrefixBJ, want: "maniax,pro"},
		{prefix: testfixture.PrefixVJ, want: "pro,maniax"},
	}
	for _, test := range tests {
		code := testfixture.WorkCode(test.prefix, 0)
		if got := strings.Join(candidateSites(code), ","); got != test.want {
			t.Fatalf("candidateSites(%q) = %q, want %q", code, got, test.want)
		}
	}
}

// A rate limit on one candidate is what the fetch reports, and it asks no
// other candidate, so a bulk run stops instead of skipping the work and the
// provider that asked Kikoto to slow down is not asked again at once.
func TestFetchProductStopsAtARateLimit(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if strings.HasPrefix(r.URL.Path, "/maniax/") {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	_, err := newTestClient(server).FetchProductWithOptions(context.Background(), "RJ00000001", ProductOptions{Languages: []string{"ja-jp", "en-us"}})
	if !IsRateLimited(err) {
		t.Fatalf("FetchProduct() error = %v, want the rate limit", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want only the one that was refused", got)
	}
}

// A refusal of the client's network, like a rate limit, is what the fetch
// reports, and it asks no other candidate, which would be refused the same.
func TestFetchProductStopsAtARefusal(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	_, err := newTestClient(server).FetchProductWithOptions(context.Background(), "RJ00000001", ProductOptions{Languages: []string{"ja-jp", "en-us"}})
	if !IsRefused(err) || errors.Is(err, ErrNoProduct) {
		t.Fatalf("FetchProduct() error = %v, want the refusal", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want only the one that was refused", got)
	}
}

type countingTransport struct {
	next  http.RoundTripper
	calls atomic.Int32
}

func (transport *countingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.calls.Add(1)
	return transport.next.RoundTrip(request)
}

// A request that gets no response, such as one whose connection is refused,
// is reported as unreachable, and no other candidate is asked.
func TestFetchProductStopsWhenDLsiteCannotBeReached(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	httpClient := server.Client()
	transport := &countingTransport{next: httpClient.Transport}
	httpClient.Transport = transport
	client := Endpoints{webBaseURL: server.URL, imageBaseURL: server.URL}.NewClient(httpClient)
	server.Close()

	_, err := client.FetchProductWithOptions(context.Background(), "RJ00000001", ProductOptions{Languages: []string{"ja-jp", "en-us"}})
	if !IsUnreachable(err) || IsTimeout(err) || errors.Is(err, ErrNoProduct) {
		t.Fatalf("FetchProduct() error = %v, want it unreachable", err)
	}
	if got := transport.calls.Load(); got != 1 {
		t.Fatalf("requests = %d, want only the first", got)
	}

	// A cancelled request is the caller's, not a provider that cannot be
	// reached.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.FetchProduct(ctx, "RJ00000001"); IsUnreachable(err) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled FetchProduct() error = %v", err)
	}
}

// A code DLsite does not list is asked of every candidate site in every
// language, and each request after the first waits for the caller's pace.
func TestFetchProductPacesEveryCandidateAfterTheFirst(t *testing.T) {
	var requests, paced atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if requests.Load()-1 != paced.Load() {
			t.Errorf("request %d was not paced (paced %d)", requests.Load(), paced.Load())
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()

	_, err := newTestClient(server).FetchProductWithOptions(context.Background(), "RJ00000001", ProductOptions{
		Languages: []string{"ja-jp", "en-us", ""},
		Pace:      func(context.Context) error { paced.Add(1); return nil },
	})
	if !errors.Is(err, ErrNoProduct) {
		t.Fatalf("err = %v, want ErrNoProduct", err)
	}
	// Two candidate sites in three languages.
	if requests.Load() != 6 || paced.Load() != 5 {
		t.Fatalf("requests = %d, paced = %d; want 6 requests and 5 waits", requests.Load(), paced.Load())
	}
}

func TestFetchVoiceRankingBuildsOptionsAndParsesOrderedWorks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/maniax/ranking/day" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("category") != "voice" || query.Get("sub") != "SOU" || query.Get("date") != "30d" || query.Get("sort") != "sale" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `<dl class="work_1col"><dt class="work_name"><span class="period_date">Date</span><div class="icon_wrap"></div><a href="/maniax/work/=/product_id/RJ00000000.html">One</a></dt></dl>
			<a href="/maniax/work/=/product_id/RJ00000004.html">Outside ranking</a>
			<dl class="work_1col"><dt class="work_name"><a href="/maniax/work/=/product_id/RJ00000003.html">Two</a></dt></dl>
			<dl class="work_1col"><dt class="work_name"><a href="/maniax/work/=/product_id/RJ00000000.html">Duplicate</a></dt></dl>`)
	}))
	defer server.Close()

	client := newTestClient(server)
	result, err := client.FetchVoiceRanking(context.Background(), RankingOptions{Period: "day", ReleaseWindow: "30d", Sort: "sale"})
	if err != nil {
		t.Fatalf("FetchVoiceRanking() error = %v", err)
	}
	if got, want := strings.Join(result.WorkCodes, ","), "RJ00000000,RJ00000003"; got != want {
		t.Fatalf("work codes = %s, want %s", got, want)
	}
}

func TestRankingItemsCarryTitleAndCircleFromEachEntry(t *testing.T) {
	longTitle := strings.Repeat("あ", maxRankingTitleRunes+20)
	items := parseRankingItems(`
		<dl class="work_1col"><dt class="work_name"><span class="period_date">Date</span>
			<a href="https://www.example.com/maniax/work/=/product_id/RJ00000001.html">Example &amp; <b>Work</b>  One</a></dt>
			<dd class="maker_name"><a href="https://www.example.com/maniax/circle/profile/=/maker_id/RG00001.html">Example Circle</a>
			<span class="separator">/</span><span class="author"><a href="https://www.example.com/fsr">Example Voice</a></span></dd>
			<dd class="search_tag"><a href="https://www.example.com/genre">Example tag</a></dd></dl>
		<dl class="work_1col"><dt class="work_name"><a href="https://www.example.com/maniax/work/=/product_id/RJ00000002.html">` + longTitle + `</a></dt>
			<dd class="search_tag"><a href="https://www.example.com/genre">Not a circle</a></dd></dl>`)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0] != (RankingItem{Code: "RJ00000001", Title: "Example & Work One", Maker: "Example Circle"}) {
		t.Fatalf("first item = %+v", items[0])
	}
	if items[1].Maker != "" || len([]rune(items[1].Title)) != maxRankingTitleRunes {
		t.Fatalf("second item maker = %q, title runes = %d", items[1].Maker, len([]rune(items[1].Title)))
	}
}

func TestFetchVoiceRankingAnnualUsesYearAndDropsReleaseWindow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/maniax/ranking/year" || r.URL.Query().Get("year") != "2025" {
			t.Fatalf("request = %s", r.URL.String())
		}
		if r.URL.Query().Has("date") {
			t.Fatalf("annual ranking kept date: %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `<div class="work_1col"><a href="/maniax/work/=/product_id/RJ00000000.html">One</a></div>`)
	}))
	defer server.Close()

	client := newTestClient(server)
	result, err := client.FetchVoiceRanking(context.Background(), RankingOptions{Period: "year", ReleaseWindow: "30d", Year: 2025})
	if err != nil {
		t.Fatalf("FetchVoiceRanking() error = %v", err)
	}
	if result.ReleaseWindow != "" || result.Year != 2025 {
		t.Fatalf("result = %+v", result)
	}
}

func TestFetchProductUsesCandidateSiteAndParsesProduct(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/maniax/api/=/product.json":
			if r.URL.Query().Get("workno") != "RJ00000001" {
				t.Fatalf("workno = %s", r.URL.Query().Get("workno"))
			}
			_, _ = w.Write([]byte(`[{"workno":"RJ00000001","product_name":"Example","work_name_kana":"エグザンプル","intro_s":"Short","regist_date":"2024-01-02","age_category_string":"adult","translation_info":{"translation_status_for_translator":{"CHI_HANT":{"applied_count":1,"on_sale_count":0}}}}]`))
		case "/maniax-touch/product/info/ajax":
			if r.URL.Query().Get("product_id") != "RJ00000001" {
				t.Fatalf("product_id = %s", r.URL.Query().Get("product_id"))
			}
			_, _ = w.Write([]byte(`{"RJ00000001":{"rate_average_2dp":4.89,"dl_count":1234,"official_price":1100,"price":550,"discount_rate":50,"is_discount":true,"is_sale":true,"is_free":false}}`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)

	product, err := client.FetchProduct(context.Background(), "rj00000001")
	if err != nil {
		t.Fatal(err)
	}
	if product.WorkNo != "RJ00000001" {
		t.Fatalf("WorkNo = %s", product.WorkNo)
	}
	if product.ProductName != "Example" {
		t.Fatalf("ProductName = %s", product.ProductName)
	}
	if len(product.Raw) == 0 {
		t.Fatal("expected raw product snapshot")
	}
	if product.RateAverage2DP == nil || *product.RateAverage2DP != 4.89 {
		t.Fatalf("RateAverage2DP = %v", product.RateAverage2DP)
	}
	if product.SalesCount == nil || *product.SalesCount != 1234 || product.RegularPrice == nil || *product.RegularPrice != 1100 || product.CurrentPrice == nil || *product.CurrentPrice != 550 {
		t.Fatalf("commercial metadata = sales %v regular %v current %v", product.SalesCount, product.RegularPrice, product.CurrentPrice)
	}
	if permanentlyFree := product.IsPermanentlyFree(); permanentlyFree == nil || *permanentlyFree {
		t.Fatalf("IsPermanentlyFree() = %v, want false", permanentlyFree)
	}
	status, ok := product.TranslationInfo.StatusForTranslatorByLang["CHI_HANT"]
	if !ok || status.AppliedCount != 1 || status.OnSaleCount == nil || *status.OnSaleCount != 0 {
		t.Fatalf("translation status = %+v, present = %t", status, ok)
	}
}

func TestProductPermanentFreeRequiresZeroRegularPriceWithoutDiscount(t *testing.T) {
	zero := int64(0)
	positive := int64(100)
	falseValue := false
	trueValue := true

	permanent := Product{RegularPrice: &zero, CurrentPrice: &zero, IsDiscount: &falseValue}
	if got := permanent.IsPermanentlyFree(); got == nil || !*got {
		t.Fatalf("permanent free = %v, want true", got)
	}

	limited := Product{RegularPrice: &positive, CurrentPrice: &zero, IsDiscount: &trueValue}
	if got := limited.IsPermanentlyFree(); got == nil || *got {
		t.Fatalf("limited free = %v, want false", got)
	}

	if got := (Product{}).IsPermanentlyFree(); got != nil {
		t.Fatalf("unknown price = %v, want nil", got)
	}
}

func TestReadLimitedBodyRejectsOversizedResponse(t *testing.T) {
	if _, err := readLimitedBody(endlessTestReader{}, 16); err == nil {
		t.Fatal("readLimitedBody() accepted an oversized response")
	}
}

type endlessTestReader struct{}

func (endlessTestReader) Read(buffer []byte) (int, error) {
	for index := range buffer {
		buffer[index] = 'x'
	}
	return len(buffer), nil
}

func TestFetchProductAcceptsEmptyCreatorsArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/maniax/api/=/product.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"workno":"RJ00000001","product_name":"Bonus","creaters":[]}]`))
		case "/maniax-touch/product/info/ajax":
			_, _ = w.Write([]byte(`{"RJ00000001":{}}`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)

	product, err := client.FetchProduct(context.Background(), "RJ00000001")
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Creators) != 0 {
		t.Fatalf("Creators = %#v", product.Creators)
	}
}

// A failed dynamic request still returns the product, marked so the store
// keeps the rating, sales, and prices it already has.
func TestFetchProductMarksAFailedDynamicRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/maniax/api/=/product.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"workno":"RJ00000001","product_name":"Example Work"}]`))
		case "/maniax-touch/product/info/ajax":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	product, err := newTestClient(server).FetchProduct(context.Background(), "RJ00000001")
	if err != nil {
		t.Fatal(err)
	}
	if !product.DynamicUnavailable || product.RateAverage2DP != nil || product.CurrentPrice != nil {
		t.Fatalf("product = unavailable %t, rating %v, price %v; want a marked product without dynamic fields",
			product.DynamicUnavailable, product.RateAverage2DP, product.CurrentPrice)
	}
}

func TestFetchProductReturnsNoProductSentinel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()

	client := newTestClient(server)

	_, err := client.FetchProduct(context.Background(), "RJ00000001")
	if !errors.Is(err, ErrNoProduct) {
		t.Fatalf("err = %v, want ErrNoProduct", err)
	}
}

// A transient home-site failure while the fallback site reports an empty list
// stays a transient failure instead of becoming a permanent "not found", which
// would make routine refreshes skip the work indefinitely.
func TestFetchProductKeepsTransientFailureOverFallbackAbsence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/maniax/api/=/product.json":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/pro/api/=/product.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	_, err := newTestClient(server).FetchProduct(context.Background(), "RJ00000001")
	if errors.Is(err, ErrNoProduct) {
		t.Fatalf("err = %v, want the transient failure instead of ErrNoProduct", err)
	}
	if !IsRetryableHTTPError(err) {
		t.Fatalf("err = %v, want a retryable 503 status", err)
	}
}

func TestFetchProductWithOptionsSendsLanguage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/maniax/api/=/product.json":
			if r.URL.Query().Get("locale") != "en-us" {
				t.Fatalf("locale = %s", r.URL.Query().Get("locale"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"workno":"RJ00000001","product_name":"Localized title"}]`))
		case "/maniax-touch/product/info/ajax":
			_, _ = w.Write([]byte(`{"RJ00000001":{"rate_average_2dp":4.5}}`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)

	product, err := client.FetchProductWithOptions(context.Background(), "RJ00000001", ProductOptions{Languages: []string{"en-us"}})
	if err != nil {
		t.Fatal(err)
	}
	if product.Language != "en-us" {
		t.Fatalf("Language = %s", product.Language)
	}
}

func TestNormalizeLanguagesRetainsAnExplicitDefaultFallback(t *testing.T) {
	if got := NormalizeRequestLanguages([]string{"zh-cn", "", "zh-cn"}); len(got) != 2 || got[0] != "zh-cn" || got[1] != "" {
		t.Fatalf("NormalizeRequestLanguages() = %#v, want [zh-cn \"\"]", got)
	}
}

func TestMetadataLanguageLocaleMapping(t *testing.T) {
	tests := []struct {
		edition  string
		language string
		locale   string
	}{
		{edition: "JPN", language: "ja-jp", locale: "ja-jp"},
		{edition: "CHI_HANS", language: "zh-cn", locale: "zh-cn"},
		{edition: "CHI_HANT", language: "zh-tw", locale: "zh-tw"},
		{edition: "ENG", language: "en-us", locale: "en-us"},
		{edition: "KO_KR", language: "ko-kr", locale: "ko-kr"},
	}
	for _, test := range tests {
		if got := EditionMetadataLanguage(test.edition); got != test.language {
			t.Errorf("EditionMetadataLanguage(%q) = %q, want %q", test.edition, got, test.language)
		}
		if got := LocaleForMetadataLanguage(test.edition); got != test.locale {
			t.Errorf("LocaleForMetadataLanguage(%q) = %q, want %q", test.edition, got, test.locale)
		}
	}
	if got := EditionMetadataLanguage("IND"); got != "" {
		t.Fatalf("unknown edition language = %q, want empty priority token", got)
	}
}

func TestFetchProductWithLocaleUsesExactLocale(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/maniax/api/=/product.json" {
			if got := r.URL.Query().Get("locale"); got != "zh-tw" {
				t.Fatalf("locale = %q, want zh-tw", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[{"workno":"RJ00000002","product_name":"Traditional"}]`)
			return
		}
		if r.URL.Path == "/maniax-touch/product/info/ajax" {
			_, _ = io.WriteString(w, `{"RJ00000002":{}}`)
			return
		}
		t.Fatalf("path = %s", r.URL.Path)
	}))
	defer server.Close()
	client := newTestClient(server)
	product, err := client.FetchProductWithLocale(context.Background(), "RJ00000002", "zh_TW")
	if err != nil {
		t.Fatal(err)
	}
	if product.Language != "zh-tw" || product.RequestLocale != "zh-tw" {
		t.Fatalf("product locale = %q/%q, want zh-tw/zh-tw", product.Language, product.RequestLocale)
	}
}

func TestFetchMakerCatalogUsesAllLanguageOptions(t *testing.T) {
	var requestedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.Path
		if !strings.Contains(requestedPath, "/options[0]/JPN/") {
			t.Fatalf("missing JPN option in %s", requestedPath)
		}
		if !strings.Contains(requestedPath, "/options[2]/CHI_HANS/") {
			t.Fatalf("missing CHI_HANS option in %s", requestedPath)
		}
		if !strings.Contains(requestedPath, "/options[15]/NM") {
			t.Fatalf("missing NM option in %s", requestedPath)
		}
		_, _ = w.Write([]byte(`
			<html>
				<head><title>Example Circle | DLsite</title></head>
				<body>
					<div class="page_total">1 件中 1～1 件目</div>
					<div id="search_result_list">
						<div class="n_worklist">
							<a href="/maniax/work/=/product_id/RJ00000002.html">Work</a>
						</div>
					</div>
				</body>
			</html>
		`))
	}))
	defer server.Close()

	client := newTestClient(server)

	profile, err := client.FetchMakerCatalog(context.Background(), "RG09999999", MakerCatalogOptions{Mode: "incremental"})
	if err != nil {
		t.Fatal(err)
	}
	if len(profile.WorkCodes) != 1 || profile.WorkCodes[0] != "RJ00000002" {
		t.Fatalf("WorkCodes = %#v", profile.WorkCodes)
	}
}

func TestParseWorkCodesPrefersSearchResultList(t *testing.T) {
	raw := `
		<html>
			<body>
				<div id="search_result_list">
					<div class="n_worklist">
						<a href="/maniax/work/=/product_id/RJ00000000.html">Catalog work</a>
					</div>
				</div>
				<div class="recommend">
					<a href="/maniax/work/=/product_id/RJ00000004.html">Recommended work</a>
				</div>
			</body>
		</html>
	`
	codes := parseWorkCodes(raw)
	if len(codes) != 1 || codes[0] != "RJ00000000" {
		t.Fatalf("codes = %#v", codes)
	}
}

func TestParseWorkCodesKeepsNestedSearchResults(t *testing.T) {
	raw := `
		<html>
			<body>
				<div id="search_result_list">
					<div class="n_worklist">
						<div><a href="/maniax/work/=/product_id/RJ00000000.html">Catalog work 1</a></div>
						<div><a href="/maniax/work/=/product_id/RJ00000003.html">Catalog work 2</a></div>
					</div>
				</div>
				<div class="recommend">
					<a href="/maniax/work/=/product_id/RJ00000004.html">Recommended work</a>
				</div>
			</body>
		</html>
	`
	codes := parseWorkCodes(raw)
	if len(codes) != 2 || codes[0] != "RJ00000000" || codes[1] != "RJ00000003" {
		t.Fatalf("codes = %#v", codes)
	}
}

func TestParseMakerNameReadsTheProfileName(t *testing.T) {
	title := `<title>Example &amp; Circle / Example Label（エグザンプル） ブランドプロフィール | 作品一覧「DLsite」</title>`
	for _, test := range []struct{ name, raw, want string }{
		{"profile name", title + `<strong class="prof_maker_name">Example &amp; Circle / Example Label</strong>`, "Example & Circle / Example Label"},
		{"title without a profile name", `<title>Example Circle サークルプロフィール | 作品一覧「DLsite 同人 - R18」</title>`, "Example Circle"},
	} {
		if got := parseMakerName(test.raw); got != test.want {
			t.Errorf("%s: maker name = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestParseMakerSeries(t *testing.T) {
	raw := `
		<div class="prof_work_series">
			<ul>
				<li><p class="work_series"><a href="https://www.dlsite.com/maniax/fsr/=/title_id/SRI0999999999/order/release_d/from/maker_profile.series">「Example Series」シリーズ （4作品）</a></p></li>
			</ul>
		</div>
	`
	series := parseMakerSeries(raw, DefaultEndpoints())
	if len(series) != 1 {
		t.Fatalf("series = %#v", series)
	}
	if series[0].TitleID != "SRI0999999999" || series[0].Name != "Example Series" || series[0].WorkCount != 4 {
		t.Fatalf("series[0] = %#v", series[0])
	}
}

func TestFetchMakerCatalogLoadsSeriesWorksWithLanguageOptions(t *testing.T) {
	var seriesPath string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/circle/profile/=/maker_id/"):
			_, _ = w.Write([]byte(`
				<html>
					<head><title>Example Circle | DLsite</title></head>
					<body>
						<div id="search_result_list"><a href="/maniax/work/=/product_id/RJ00000000.html">Work</a></div>
						<div class="prof_work_series">
							<a href="` + server.URL + `/maniax/fsr/=/title_id/SRI0999999999/order/release_d/from/maker_profile.series">「Example Series」シリーズ （2作品）</a>
						</div>
					</body>
				</html>
			`))
		case strings.Contains(r.URL.Path, "/fsr/=/title_id/SRI0999999999/"):
			seriesPath = r.URL.Path
			_, _ = w.Write([]byte(`
				<html><body>
					<div id="search_result_list">
						<a href="/maniax/work/=/product_id/RJ00000003.html">Series work</a>
					</div>
				</body></html>
			`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)

	profile, err := client.FetchMakerCatalog(context.Background(), "RG09999999", MakerCatalogOptions{Languages: []string{"JPN", "CHI_HANS", "NM"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(profile.Series) != 1 || len(profile.Series[0].WorkCodes) != 1 || profile.Series[0].WorkCodes[0] != "RJ00000003" {
		t.Fatalf("Series = %#v", profile.Series)
	}
	if !strings.Contains(seriesPath, "/options[1]/CHI_HANS/") {
		t.Fatalf("seriesPath = %s", seriesPath)
	}
}

func TestMakerProfileURLsIncludeLanguageOptionsForPages(t *testing.T) {
	urls := makerProfileURLs("https://example.test", "maniax", "RG09999999", 2, []string{"JPN", "CHI_HANS", "NM"})
	if len(urls) != 1 {
		t.Fatalf("urls = %#v", urls)
	}
	got := urls[0]
	wantParts := []string{
		"/maniax/circle/profile/=/page/2/maker_id/RG09999999.html",
		"/options[0]/JPN",
		"/options[1]/CHI_HANS",
		"/options[2]/NM",
	}
	for _, part := range wantParts {
		if !strings.Contains(got, part) {
			t.Fatalf("url %q missing %q", got, part)
		}
	}
}

func TestAnnualRankingYearFollowsJapanTime(t *testing.T) {
	// 00:30 on 1 January in Japan is still 31 December in UTC.
	newYearInJapan := time.Date(2026, time.December, 31, 15, 30, 0, 0, time.UTC)
	if got := CurrentRankingYear(newYearInJapan); got != 2027 {
		t.Fatalf("CurrentRankingYear() = %d, want 2027", got)
	}
	if _, err := normalizeRankingQuery(RankingOptions{Period: "year", Year: 2027}, newYearInJapan); err != nil {
		t.Fatalf("the new year in Japan was rejected: %v", err)
	}
	if _, err := normalizeRankingQuery(RankingOptions{Period: "year", Year: 2028}, newYearInJapan); err == nil {
		t.Fatal("a future year was accepted")
	}
}

func TestFetchVoiceRankingAllTimeTakesOnlyTheOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/maniax/ranking/total" || query.Get("sub") != "SOU" || query.Get("sort") != "sale" || query.Has("date") || query.Has("year") {
			t.Fatalf("request = %s", r.URL.String())
		}
		_, _ = io.WriteString(w, `<div class="work_1col"><a href="/maniax/work/=/product_id/RJ00000001.html">One</a></div>`)
	}))
	defer server.Close()

	client := newTestClient(server)
	result, err := client.FetchVoiceRanking(context.Background(), RankingOptions{Period: "total", ReleaseWindow: "30d", Sort: "sale"})
	if err != nil {
		t.Fatalf("FetchVoiceRanking() error = %v", err)
	}
	if result.ReleaseWindow != "" || result.Sort != "sale" || strings.Join(result.WorkCodes, ",") != "RJ00000001" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := client.FetchVoiceRanking(context.Background(), RankingOptions{Period: "total", Sort: "price"}); err == nil {
		t.Fatal("an unsupported order was accepted")
	}
}

// A cover DLsite answers it does not have is told apart from a failed
// download, which a retry may still get.
func TestDownloadCoverMarksAMissingImage(t *testing.T) {
	status := http.StatusNotFound
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	defer server.Close()
	product := Product{WorkNo: "RJ00000001", ImageMain: Image{URL: server.URL + "/cover.jpg"}}
	for code, missing := range map[int]bool{http.StatusNotFound: true, http.StatusGone: true, http.StatusForbidden: false, http.StatusServiceUnavailable: false} {
		status = code
		_, err := newTestClient(server).DownloadCover(context.Background(), product, t.TempDir())
		var statusErr HTTPStatusError
		if !errors.As(err, &statusErr) || statusErr.StatusCode != code || errors.Is(err, ErrNoCover) != missing {
			t.Fatalf("status %d: DownloadCover() error = %v, want missing = %t", code, err, missing)
		}
	}
}
