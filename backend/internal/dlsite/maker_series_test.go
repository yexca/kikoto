package dlsite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const seriesLoadingPlaceholder = `<div id="search_result_list" class="loading_display" style="display: none;"><div class="n_worklist"></div></div>`

type makerRoundTripper func(*http.Request) (int, string)

func (fn makerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	status, body := fn(request)
	return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
}

// makerSeriesClient serves a circle profile that declares the given number of
// works per series, in order, and answers each series page through page.
func makerSeriesClient(declared []int, page func(titleID string, page int) (int, string)) *Client {
	return DefaultEndpoints().NewClient(&http.Client{Transport: makerRoundTripper(func(request *http.Request) (int, string) {
		_, series, isSeries := strings.Cut(request.URL.Path, "/fsr/=/title_id/")
		if isSeries {
			number := 1
			if _, suffix, paged := strings.Cut(series, "/page/"); paged {
				_, _ = fmt.Sscan(suffix, &number)
			}
			return page(strings.SplitN(series, "/", 2)[0], number)
		}
		var body strings.Builder
		body.WriteString(`<title>Example Circle | DLsite</title>` + seriesWorkList(1) + `<div class="prof_work_series">`)
		for index, count := range declared {
			_, _ = fmt.Fprintf(&body, `<a href="/maniax/fsr/=/title_id/SRI000000000%d/order/release_d">「Example Series %d」シリーズ （%d作品）</a>`, index+1, index+1, count)
		}
		return http.StatusOK, body.String() + `</div>`
	})})
}

// seriesNoWorks is what a series page shows in place of its works when none
// matches, as for a series DLsite no longer lists.
const seriesNoWorks = `<div id="search_result_list" class="loading_display_open"><div class="work_not_found"><p class="lead">No work matches</p><div class="work_not_found_guide"></div></div></div>`

func seriesWorkList(numbers ...int) string {
	body := `<div id="search_result_list" class="loading_display_open"><ul class="n_worklist">`
	for _, number := range numbers {
		body += fmt.Sprintf(`<li><a href="/maniax/work/=/product_id/RJ%08d.html">Example Work</a></li>`, number)
	}
	return body + `</ul></div>`
}

func TestMakerCatalogReadsEveryPageOfASeries(t *testing.T) {
	requests := map[string]int{}
	client := makerSeriesClient([]int{3, 3, 3, 3, 0, 3}, func(titleID string, page int) (int, string) {
		requests[titleID]++
		switch {
		case titleID == "SRI0000000003":
			return http.StatusOK, seriesLoadingPlaceholder + seriesWorkList()
		case titleID == "SRI0000000005":
			return http.StatusOK, seriesLoadingPlaceholder
		case titleID == "SRI0000000006":
			return http.StatusOK, seriesLoadingPlaceholder + seriesNoWorks
		case page == 1:
			return http.StatusOK, seriesLoadingPlaceholder + seriesWorkList(1, 2)
		case titleID == "SRI0000000001":
			return http.StatusOK, seriesLoadingPlaceholder + seriesWorkList(2, 3)
		case titleID == "SRI0000000002":
			return http.StatusNotFound, ""
		default:
			return http.StatusInternalServerError, ""
		}
	})
	profile, err := client.FetchMakerCatalog(context.Background(), "RG00001", MakerCatalogOptions{Mode: "full"})
	if err != nil {
		t.Fatal(err)
	}
	for index, want := range []struct {
		name     string
		codes    []string
		failed   bool
		requests int
	}{
		{"stops at the declared count", []string{"RJ00000001", "RJ00000002", "RJ00000003"}, false, 2},
		{"ends at a missing page", []string{"RJ00000001", "RJ00000002"}, false, 2},
		{"declares works but lists none", nil, true, 1},
		{"drops the pages before a failed one", nil, true, 2},
		{"declares and lists none", []string{}, false, 1},
		{"declares works but states there are none", []string{}, false, 1},
	} {
		t.Run(want.name, func(t *testing.T) {
			got := profile.Series[index]
			if !reflect.DeepEqual(got.WorkCodes, want.codes) || (got.FetchErr != nil) != want.failed || requests[got.TitleID] != want.requests {
				t.Fatalf("series = %+v after %d requests, want codes %v, failed %v after %d", got, requests[got.TitleID], want.codes, want.failed, want.requests)
			}
		})
	}
	if failed := profile.FailedSeries(); len(failed) != 2 {
		t.Fatalf("failed series = %+v, want 2", failed)
	}
}

func TestMakerCatalogStopsReadingSeriesOnceRefused(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusForbidden} {
		requests := 0
		client := makerSeriesClient([]int{1, 1, 1}, func(titleID string, _ int) (int, string) {
			requests++
			if titleID == "SRI0000000001" {
				return http.StatusOK, seriesWorkList(1)
			}
			return status, ""
		})
		profile, err := client.FetchMakerCatalog(context.Background(), "RG00001", MakerCatalogOptions{Mode: "full"})
		if err != nil {
			t.Fatal(err)
		}
		if requests != 2 || profile.Series[0].FetchErr != nil || len(profile.FailedSeries()) != 2 {
			t.Fatalf("status %d: requests = %d, series = %+v", status, requests, profile.Series)
		}
	}
}

func TestMakerCatalogWaitsBeforeEachSeriesRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const delay = 3 * time.Second
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := time.Now()
		var at []time.Duration
		client := makerSeriesClient([]int{2, 1, 1}, func(titleID string, page int) (int, string) {
			at = append(at, time.Since(started))
			if titleID == "SRI0000000002" {
				cancel()
			}
			return http.StatusOK, seriesWorkList(page)
		})
		_, err := client.FetchMakerCatalog(ctx, "RG00001", MakerCatalogOptions{Mode: "full", MaxPages: 1, Delay: delay})
		// The profile's own second page is the first wait.
		if want := []time.Duration{2 * delay, 3 * delay, 4 * delay}; !reflect.DeepEqual(at, want) {
			t.Fatalf("series requests at %v, want %v", at, want)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want the pull to stop with its context", err)
		}
	})
}
