package httpapi

import (
	"hash/fnv"
	"math/rand/v2"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/kikoeru"
)

// The simulated Kikoeru source answers list, search, and sort requests the
// way a Kikoeru server would, over the catalog demoRemoteCatalog reads.

func writeDemoRemotePage(w http.ResponseWriter, works []kikoeru.Work, page int, pageSize int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > demoRemotePageSizeMax {
		pageSize = demoRemotePageSizeMax
	}
	start := min((page-1)*pageSize, len(works))
	end := min(start+pageSize, len(works))
	writeJSON(w, http.StatusOK, kikoeru.WorksPage{
		Works:      works[start:end],
		Pagination: kikoeru.Pagination{CurrentPage: page, PageSize: pageSize, TotalCount: len(works)},
	})
}

var demoRemoteFilterPattern = regexp.MustCompile(`\$(-?)([a-z]+):([^$]*)\$`)

// filterDemoRemoteWorks applies the search filters a Kikoeru server would.
// Filters it does not model match every work.
func filterDemoRemoteWorks(catalog []kikoeru.Work, keyword string) []kikoeru.Work {
	filters := demoRemoteFilterPattern.FindAllStringSubmatch(keyword, -1)
	terms := strings.Fields(strings.ToLower(demoRemoteFilterPattern.ReplaceAllString(keyword, " ")))
	works := make([]kikoeru.Work, 0, len(catalog))
	for _, work := range catalog {
		matched := true
		for _, filter := range filters {
			if demoRemoteFilterMatches(work, filter[2], strings.ToLower(strings.TrimSpace(filter[3]))) == (filter[1] == "-") {
				matched = false
				break
			}
		}
		for _, term := range terms {
			if !matched {
				break
			}
			matched = demoRemoteTextMatches(work, term)
		}
		if matched {
			works = append(works, work)
		}
	}
	return works
}

func demoRemoteFilterMatches(work kikoeru.Work, name string, value string) bool {
	contains := func(candidate string) bool { return strings.Contains(strings.ToLower(candidate), value) }
	atLeast := func(actual *float64) bool {
		limit, err := strconv.ParseFloat(value, 64)
		return err != nil || actual != nil && *actual >= limit
	}
	switch name {
	case "circle":
		return work.Circle != nil && contains(work.Circle.Name)
	case "va":
		for _, voice := range work.VAs {
			if contains(voice.Name) {
				return true
			}
		}
		return false
	case "tag":
		for _, tag := range work.Tags {
			if contains(tag.Name) {
				return true
			}
		}
		return false
	case "age":
		return strings.EqualFold(strings.TrimSpace(work.AgeCategoryString), value)
	case "rate":
		return atLeast(work.RateAverage2DP)
	case "sell":
		var sales *float64
		if work.DLCount != nil {
			value := float64(*work.DLCount)
			sales = &value
		}
		return atLeast(sales)
	default:
		return true
	}
}

func demoRemoteTextMatches(work kikoeru.Work, term string) bool {
	values := []string{work.SourceID, work.Title}
	if work.Circle != nil {
		values = append(values, work.Circle.Name)
	}
	for _, tag := range work.Tags {
		values = append(values, tag.Name)
	}
	for _, voice := range work.VAs {
		values = append(values, voice.Name)
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), term) {
			return true
		}
	}
	return false
}

func sortDemoRemoteWorks(works []kikoeru.Work, order string, direction string, seed string) {
	if order == "random" {
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(seed))
		random := rand.New(rand.NewPCG(hash.Sum64(), 0))
		sort.Slice(works, func(i, j int) bool { return works[i].ID < works[j].ID })
		random.Shuffle(len(works), func(i, j int) { works[i], works[j] = works[j], works[i] })
		return
	}
	float := func(value *float64) float64 {
		if value == nil {
			return -1
		}
		return *value
	}
	count := func(value *int64) int64 {
		if value == nil {
			return -1
		}
		return *value
	}
	compare := func(left, right kikoeru.Work) int {
		switch order {
		case "release", "create_date":
			return strings.Compare(left.Release, right.Release)
		case "rate_average_2dp":
			return compareOrdered(float(left.RateAverage2DP), float(right.RateAverage2DP))
		case "dl_count":
			return compareOrdered(count(left.DLCount), count(right.DLCount))
		default:
			return strings.Compare(left.SourceID, right.SourceID)
		}
	}
	descending := !strings.EqualFold(direction, "asc")
	sort.SliceStable(works, func(i, j int) bool {
		result := compare(works[i], works[j])
		if result == 0 {
			result = compareOrdered(works[i].ID, works[j].ID)
		}
		if descending {
			return result > 0
		}
		return result < 0
	})
}

func compareOrdered[T int64 | float64](left, right T) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}
