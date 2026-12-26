package dlsite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type MakerProfile struct {
	MakerID      string        `json:"maker_id"`
	MakerName    string        `json:"maker_name"`
	SiteID       string        `json:"site_id"`
	URL          string        `json:"url"`
	WorkCodes    []string      `json:"work_codes"`
	Series       []MakerSeries `json:"series"`
	RawHTML      string        `json:"raw_html"`
	PagesFetched int           `json:"pages_fetched"`
	ReachedEnd   bool          `json:"reached_end"`
	TotalWorks   int           `json:"total_works"`
}

// FailedSeries returns the series whose works could not be fetched.
func (p MakerProfile) FailedSeries() []MakerSeries {
	failed := []MakerSeries{}
	for _, series := range p.Series {
		if series.FetchErr != nil {
			failed = append(failed, series)
		}
	}
	return failed
}

type MakerSeries struct {
	TitleID   string   `json:"title_id"`
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	WorkCount int      `json:"work_count"`
	WorkCodes []string `json:"work_codes"`
	// FetchErr is why WorkCodes is not the series' list of works. Stored works
	// of such a series must be kept.
	FetchErr error `json:"-"`
}

const (
	// makerSeriesPageSize is the largest page a series listing offers.
	makerSeriesPageSize = 100
	makerSeriesMaxPages = 50
)

type MakerCatalogOptions struct {
	Mode           string
	MaxPages       int
	KnownWorkCodes map[string]bool
	// Delay is the wait before each request after the first, series included.
	Delay     time.Duration
	Languages []string
	// StopBelowCode ends paging after the first page listing a work code with
	// the same prefix and a lower number. Profile pages list newer works
	// first, so the codes around StopBelowCode have been seen by then.
	StopBelowCode string
	// SkipSeries leaves the maker's series catalogs unrequested.
	SkipSeries bool
}

func (c *Client) FetchMakerProfile(ctx context.Context, makerID string) (MakerProfile, error) {
	return c.FetchMakerCatalog(ctx, makerID, MakerCatalogOptions{Mode: "incremental"})
}

// FetchMakerCatalog reads the maker's catalog pages. It returns an error when a
// page cannot be read, so a partial list never passes for the whole catalog.
func (c *Client) FetchMakerCatalog(ctx context.Context, makerID string, options MakerCatalogOptions) (MakerProfile, error) {
	makerID = strings.ToUpper(strings.TrimSpace(makerID))
	if makerID == "" {
		return MakerProfile{}, fmt.Errorf("empty maker id")
	}
	if options.MaxPages <= 0 {
		options.MaxPages = 1
	}
	if strings.ToLower(strings.TrimSpace(options.Mode)) == "full" && options.MaxPages < 1000 {
		options.MaxPages = 100
	}
	var lastErr error
	for _, site := range candidateMakerSites(makerID) {
		profile, err := c.fetchMakerCatalogFromSite(ctx, site, makerID, options)
		if err == nil {
			return profile, nil
		}
		lastErr = err
		// The other site redirects every page of a maker it does not own to the
		// maker's first page, which would pass for a complete catalog.
		if !isMissingPage(err) {
			break
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no candidate sites for %s", makerID)
	}
	return MakerProfile{}, lastErr
}

func (c *Client) fetchMakerCatalogFromSite(ctx context.Context, site string, makerID string, options MakerCatalogOptions) (MakerProfile, error) {
	state := makerCatalogPageState{allCodes: []string{}, seenCodes: map[string]bool{}}
	knownCodes := normalizeCodeSet(options.KnownWorkCodes)
	mode := strings.ToLower(strings.TrimSpace(options.Mode))
	if mode == "" {
		mode = "incremental"
	}
	maxPages := options.MaxPages
	languages := normalizeMakerCatalogLanguages(options.Languages)
	for page := 1; page <= maxPages; page++ {
		if page > 1 {
			if err := waitMakerCatalogDelay(ctx, options.Delay); err != nil {
				return MakerProfile{}, err
			}
		}
		profile, err := c.fetchMakerProfilePageCandidates(ctx, site, makerID, page, languages)
		if err != nil {
			if page > 1 && isMissingPage(err) {
				state.reachedEnd = true
				break
			}
			return MakerProfile{}, err
		}
		if page == 1 {
			state.firstProfile = profile
			state.firstRaw = profile.RawHTML
			if mode == "full" {
				maxPages = makerCatalogPageLimit(profile, maxPages)
			}
		}
		state.pagesFetched++
		pageNew := state.appendPageCodes(profile.WorkCodes, knownCodes, mode)
		if len(profile.WorkCodes) == 0 || pageNew == 0 {
			state.reachedEnd = true
			break
		}
		if state.reachedEnd || pageListsCodeBelow(profile.WorkCodes, options.StopBelowCode) {
			break
		}
	}
	if state.pagesFetched == 0 {
		return MakerProfile{}, fmt.Errorf("dlsite maker returned no pages")
	}
	state.firstProfile.WorkCodes = state.allCodes
	state.firstProfile.RawHTML = state.firstRaw
	state.firstProfile.PagesFetched = state.pagesFetched
	state.firstProfile.ReachedEnd = state.reachedEnd
	if !options.SkipSeries {
		if err := c.fetchMakerSeriesCatalogs(ctx, state.firstProfile.Series, languages, options.Delay); err != nil {
			return MakerProfile{}, err
		}
	}
	return state.firstProfile, nil
}

// isMissingPage reports a 404, the only answer that says a listing has no such
// page. Any other failure leaves the page unread.
func isMissingPage(err error) bool {
	var statusErr HTTPStatusError
	return errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusNotFound
}

type makerCatalogPageState struct {
	allCodes     []string
	seenCodes    map[string]bool
	firstProfile MakerProfile
	firstRaw     string
	pagesFetched int
	reachedEnd   bool
}

func waitMakerCatalogDelay(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func makerCatalogPageLimit(profile MakerProfile, currentLimit int) int {
	pageTotal := PagesFromTotal(profile.TotalWorks, 50)
	pageNoTotal := parsePageNoMax(profile.RawHTML)
	if pageNoTotal > pageTotal {
		pageTotal = pageNoTotal
	}
	if pageTotal > 0 && pageTotal < currentLimit {
		return pageTotal
	}
	return currentLimit
}

func (state *makerCatalogPageState) appendPageCodes(codes []string, knownCodes map[string]bool, mode string) int {
	pageNew := 0
	for _, code := range codes {
		// Read the whole page: a known work can precede a new one even when
		// the requested order is newest release first.
		if state.seenCodes[code] || (mode != "full" && knownCodes[code]) {
			continue
		}
		state.seenCodes[code] = true
		state.allCodes = append(state.allCodes, code)
		pageNew++
	}
	return pageNew
}

func (c *Client) fetchMakerProfilePageCandidates(ctx context.Context, site string, makerID string, page int, languages []string) (MakerProfile, error) {
	var lastErr error
	for _, endpoint := range makerProfileURLs(c.endpoints.webURL(), site, makerID, page, languages) {
		profile, err := c.fetchMakerProfilePage(ctx, site, makerID, endpoint)
		if err == nil {
			return profile, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no maker profile URL candidates")
	}
	return MakerProfile{}, lastErr
}

func (c *Client) fetchMakerProfilePage(ctx context.Context, site string, makerID string, endpoint string) (MakerProfile, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return MakerProfile{}, err
	}
	request.Header.Set("Accept", "text/html")
	request.Header.Set("User-Agent", c.userAgent)

	response, err := c.httpClient.Do(request)
	if err != nil {
		return MakerProfile{}, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return MakerProfile{}, HTTPStatusError{Operation: "dlsite maker " + site, Status: response.Status, StatusCode: response.StatusCode, RetryAfter: response.Header.Get("Retry-After")}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024))
	if err != nil {
		return MakerProfile{}, err
	}
	rawHTML := string(body)
	return MakerProfile{
		MakerID:      makerID,
		MakerName:    parseMakerName(rawHTML),
		SiteID:       site,
		URL:          endpoint,
		WorkCodes:    parseWorkCodes(rawHTML),
		Series:       parseMakerSeries(rawHTML, c.endpoints),
		RawHTML:      rawHTML,
		PagesFetched: 1,
		TotalWorks:   parsePageTotal(rawHTML),
	}, nil
}

func candidateMakerSites(makerID string) []string {
	switch {
	case strings.HasPrefix(makerID, "VG"):
		return []string{"pro", "maniax"}
	default:
		return []string{"maniax", "pro"}
	}
}

// makerWorkListSearchSpace returns the markup of the element that lists the
// page's works, or "" when none does. A series page repeats the result list's
// id on a hidden loading placeholder, so the list is the first such element
// that links a work.
func makerWorkListSearchSpace(rawHTML string) string {
	document, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return ""
	}
	var lists []*html.Node
	var workList *html.Node
	for node := range document.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		for _, attribute := range node.Attr {
			if attribute.Key == "id" && attribute.Val == "search_result_list" {
				lists = append(lists, node)
			}
			if attribute.Key == "class" && workList == nil && slices.Contains(strings.Fields(attribute.Val), "n_worklist") {
				workList = node
			}
		}
	}
	if len(lists) == 0 && workList != nil {
		lists = append(lists, workList)
	}
	for _, list := range lists {
		var markup strings.Builder
		if err := html.Render(&markup, list); err == nil && workLinkPattern.MatchString(markup.String()) {
			return markup.String()
		}
	}
	return ""
}

// fetchMakerSeriesCatalogs fills in each series' works, or its FetchErr. It
// returns an error only when ctx ends.
func (c *Client) fetchMakerSeriesCatalogs(ctx context.Context, series []MakerSeries, languages []string, delay time.Duration) error {
	var refusal error
	for index := range series {
		if refusal != nil {
			series[index].FetchErr = refusal
			continue
		}
		codes, err := c.fetchMakerSeriesCatalog(ctx, series[index], languages, delay)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		series[index].WorkCodes, series[index].FetchErr = codes, err
		// The remaining series would get the same answer.
		if IsRateLimited(err) || IsRefused(err) {
			refusal = err
		}
	}
	return nil
}

// fetchMakerSeriesCatalog reads every page of a series. It returns no codes
// with an error, so a partial list never passes for the whole series.
func (c *Client) fetchMakerSeriesCatalog(ctx context.Context, series MakerSeries, languages []string, delay time.Duration) ([]string, error) {
	if series.URL == "" {
		return nil, fmt.Errorf("empty series URL")
	}
	endpoint := fmt.Sprintf("%s%s/per_page/%d", series.URL, makerLanguageOptionsPath(languages), makerSeriesPageSize)
	codes := []string{}
	seen := map[string]bool{}
	listsNone := false
	for page := 1; page <= makerSeriesMaxPages; page++ {
		if err := waitMakerCatalogDelay(ctx, delay); err != nil {
			return nil, err
		}
		pageURL := endpoint
		if page > 1 {
			pageURL = fmt.Sprintf("%s/page/%d", endpoint, page)
		}
		pageCodes, statesNone, err := c.fetchMakerSeriesPage(ctx, series.TitleID, pageURL)
		if err != nil {
			if page > 1 && isMissingPage(err) {
				break
			}
			return nil, err
		}
		listsNone = listsNone || statesNone
		added := 0
		for _, code := range pageCodes {
			if !seen[code] {
				seen[code] = true
				codes = append(codes, code)
				added++
			}
		}
		// The page renders its total in the browser, so the count the maker
		// profile declares is the only one known here.
		if added == 0 || series.WorkCount > 0 && len(codes) >= series.WorkCount {
			break
		}
	}
	// A page that names no work and does not say so is one this parser cannot
	// read. One that says so is DLsite's answer, whatever the profile counts.
	if len(codes) == 0 && series.WorkCount > 0 && !listsNone {
		return nil, fmt.Errorf("dlsite series %s declares %d works but its page lists none", series.TitleID, series.WorkCount)
	}
	return codes, nil
}

// fetchMakerSeriesPage returns the works a series page lists, and whether the
// page states that no work matches.
func (c *Client) fetchMakerSeriesPage(ctx context.Context, titleID string, endpoint string) ([]string, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, err
	}
	request.Header.Set("Accept", "text/html")
	request.Header.Set("User-Agent", c.userAgent)
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, false, HTTPStatusError{Operation: "dlsite series " + titleID, Status: response.Status, StatusCode: response.StatusCode, RetryAfter: response.Header.Get("Retry-After")}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024))
	if err != nil {
		return nil, false, err
	}
	rawHTML := string(body)
	return parseWorkCodes(rawHTML), noWorksPattern.MatchString(rawHTML), nil
}

func makerProfileURLs(baseURL string, site string, makerID string, page int, languages []string) []string {
	optionsPath := makerLanguageOptionsPath(languages) + "/order/release_d"
	endpoint := fmt.Sprintf("%s/%s/circle/profile/=/maker_id/%s.html%s", strings.TrimRight(baseURL, "/"), site, url.PathEscape(makerID), optionsPath)
	if page <= 1 {
		return []string{endpoint}
	}
	return []string{
		fmt.Sprintf("%s/%s/circle/profile/=/page/%d/maker_id/%s.html%s", strings.TrimRight(baseURL, "/"), site, page, url.PathEscape(makerID), optionsPath),
	}
}

func normalizeMakerCatalogLanguages(values []string) []string {
	if len(values) == 0 {
		return append([]string{}, defaultMakerLanguages...)
	}
	seen := map[string]bool{}
	languages := []string{}
	for _, value := range values {
		value = strings.ToUpper(strings.TrimSpace(value))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		languages = append(languages, value)
	}
	if len(languages) == 0 {
		return append([]string{}, defaultMakerLanguages...)
	}
	return languages
}

func makerLanguageOptionsPath(languages []string) string {
	languages = normalizeMakerCatalogLanguages(languages)
	var builder strings.Builder
	for index, language := range languages {
		builder.WriteString("/options[")
		builder.WriteString(strconv.Itoa(index))
		builder.WriteString("]/")
		builder.WriteString(url.PathEscape(language))
	}
	return builder.String()
}

func normalizeCodeSet(codes map[string]bool) map[string]bool {
	result := map[string]bool{}
	for code, enabled := range codes {
		if !enabled {
			continue
		}
		code = strings.ToUpper(strings.TrimSpace(code))
		if code != "" {
			result[code] = true
		}
	}
	return result
}

func pageListsCodeBelow(codes []string, limit string) bool {
	limitPrefix, limitNumber, ok := SplitWorkCode(limit)
	if !ok {
		return false
	}
	for _, code := range codes {
		prefix, number, ok := SplitWorkCode(code)
		if ok && prefix == limitPrefix && number < limitNumber {
			return true
		}
	}
	return false
}

// PagesFromTotal returns how many pages of perPage entries hold total entries,
// or 0 when either is unknown.
func PagesFromTotal(total int, perPage int) int {
	if total <= 0 || perPage <= 0 {
		return 0
	}
	return (total + perPage - 1) / perPage
}
