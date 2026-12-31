package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dltree"
)

// DLTree discovery shows what the enabled DLTree sources list beyond the
// library: the newly listed works, every listed work with filters, the listed
// works grouped by circle, and picks drawn from the account's affinity
// profile. A listed code never becomes a work: a code a work, else its code
// card, does not describe is shown from the mirror, and joins the pages' card
// fill (see dltreeWorkItems). A list reads one enabled source's mirror when
// the request names it, else the merged listing of every enabled source.

// dltreeDiscoveryState is what discovery keeps in memory: the card counts of
// DLTree sources' mirrors and of the directed fill, kept as openListCoverages
// keeps an OpenList index's, the circle groups, and the last directed fill.
type dltreeDiscoveryState struct {
	coverages openListCoverageCache
	circles   dltreeCircleCache
	picksFill dltreePicksFillState
}

// handleDLTreeDiscovery registers discovery's routes and a DLTree source's
// card fills.
func (s *Server) handleDLTreeDiscovery(mux routeRegistrar) {
	mux.HandleFunc("GET /api/dltree/summary", s.getDLTreeSummary)
	mux.HandleFunc("POST /api/dltree/new/seen", s.markDLTreeNewSeen)
	mux.HandleFunc("GET /api/dltree/new", s.listDLTreeNew)
	mux.HandleFunc("GET /api/dltree/works", s.listDLTreeWorks)
	mux.HandleFunc("GET /api/dltree/types", s.listDLTreeTypes)
	mux.HandleFunc("GET /api/dltree/circles", s.listDLTreeCircles)
	mux.HandleFunc("GET /api/dltree/picks", s.listDLTreePicks)
	mux.HandleFunc("POST /api/dltree/picks/fill", s.startDLTreePicksFill)
	mux.HandleFunc("GET /api/dltree/picks/fill", s.getDLTreePicksFill)
	mux.HandleFunc("DELETE /api/dltree/picks/fill", s.stopDLTreePicksFill)
	mux.HandleFunc("POST /api/file-sources/{id}/dltree-cards/fills", s.startDLTreeCardFill)
	mux.HandleFunc("DELETE /api/file-sources/{id}/dltree-cards/fills/current", s.stopDLTreeCardFill)
}

// dltreePageSizes are the page sizes a list accepts; the first is the
// default.
var dltreePageSizes = []int{24, 48, 96}

func dltreePage(r *http.Request) (page, pageSize int) {
	page = queryInt(r, "page", 1)
	pageSize = queryInt(r, "pageSize", dltreePageSizes[0])
	if !slices.Contains(dltreePageSizes, pageSize) {
		pageSize = dltreePageSizes[0]
	}
	return page, pageSize
}

// dltreeSourceRef is an enabled DLTree source that lists a code.
type dltreeSourceRef struct {
	SourceID    int64  `json:"sourceId"`
	DisplayName string `json:"displayName"`
}

// dltreeFallback is what a card shows for a listed code no work describes:
// its code card's, else its mirror's.
type dltreeFallback struct {
	Code        string   `json:"code"`
	Title       string   `json:"title"`
	Circle      string   `json:"circle"`
	VoiceActors []string `json:"voiceActors"`
	Tags        []string `json:"tags"`
	SaleDate    string   `json:"saleDate"`
	WorkType    string   `json:"workType"`
	Rating      *float64 `json:"rating"`
	RatingCount *int64   `json:"ratingCount"`
	Sales       *int64   `json:"sales"`
	SizeBytes   *int64   `json:"sizeBytes"`
	CoverURL    string   `json:"coverUrl"`
	DLsiteURL   string   `json:"dlsiteUrl"`
	// Described is card when a described work or a found card describes the
	// code, not_found when DLsite does not list it, and listing while only
	// the mirror does, until the card fill answers.
	Described string `json:"described"`
}

// dltreeWorkItem is one listed code.
type dltreeWorkItem struct {
	Code string              `json:"code"`
	Work *libraryWorkSummary `json:"work"`
	// InLibrary is true when the code's work has files.
	InLibrary bool `json:"inLibrary"`
	// Ownership is local, remote, or none (see dltree.OwnedLocal).
	Ownership string `json:"ownership"`
	// Watched is stated only to accounts that may see the Availability Watch
	// pool.
	Watched bool `json:"watched"`
	// AddedAt is when a sync added the code, or null when a source lists it
	// since its mirror was built.
	AddedAt  *string           `json:"addedAt"`
	Sources  []dltreeSourceRef `json:"sources"`
	Fallback dltreeFallback    `json:"fallback"`
}

const (
	dltreeDescribedCard     = "card"
	dltreeDescribedNotFound = "not_found"
	dltreeDescribedListing  = "listing"
)

// dltreeView is the listed codes a request reads.
type dltreeView struct {
	user    currentUser
	sources []dltree.EnabledSource
	listed  dltree.Listed
}

// dltreeViewOf reads the enabled sources and the source and ownership a
// request names. A request that names no source reads every enabled one.
func (s *Server) dltreeViewOf(w http.ResponseWriter, r *http.Request) (dltreeView, bool) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return dltreeView{}, false
	}
	sources, err := s.dltree.EnabledSources(r.Context())
	if err != nil {
		writeError(w, err)
		return dltreeView{}, false
	}
	view := dltreeView{user: user, sources: sources, listed: dltree.Listed{Ownership: dltree.NormalizeOwnership(r.URL.Query().Get("ownership"))}}
	if raw := strings.TrimSpace(r.URL.Query().Get("source")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || !slices.ContainsFunc(sources, func(source dltree.EnabledSource) bool { return source.SourceID == id }) {
			writeAPIError(w, http.StatusNotFound, "not_found", "source not found", false)
			return dltreeView{}, false
		}
		view.listed.SourceID = id
	}
	return view, true
}

// dltreeWorkItems describes listed codes for the account, in their order.
// The codes only the mirror describes join the pages' card fill.
func (s *Server) dltreeWorkItems(ctx context.Context, user currentUser, codes []string) ([]dltreeWorkItem, error) {
	items := make([]dltreeWorkItem, 0, len(codes))
	if len(codes) == 0 {
		return items, nil
	}
	details, err := s.dltree.Details(ctx, codes)
	if err != nil {
		return nil, err
	}
	owned, err := s.dltree.Ownerships(ctx, codes)
	if err != nil {
		return nil, err
	}
	works, err := s.rankingWorkSummaries(ctx, user.ID, codes)
	if err != nil {
		return nil, err
	}
	workIDs := make([]int64, 0, len(works))
	for _, work := range works {
		workIDs = append(workIDs, work.ID)
	}
	described, err := codecard.DescribedWorks(ctx, s.db, workIDs)
	if err != nil {
		return nil, err
	}
	cards, err := codecard.Lookup(ctx, s.db, codes)
	if err != nil {
		return nil, err
	}
	cardTags, err := codecard.TagNames(ctx, s.db, cards, s.viewerMetadataLanguages(ctx))
	if err != nil {
		return nil, err
	}
	watched := map[string]bool{}
	if userHasPermission(user, "workflows:run") {
		if watched, err = s.activeAvailabilityWatchCodes(ctx, codes); err != nil {
			return nil, err
		}
	}
	uncarded := []string{}
	for _, code := range codes {
		item := dltreeWorkItem{
			Code: code, Ownership: dltree.OwnedNone, Watched: watched[code], Sources: []dltreeSourceRef{},
			Fallback: dltreeFallback{Code: code, VoiceActors: []string{}, Tags: []string{}, CoverURL: s.coverURL(code), DLsiteURL: s.dlsiteURL(code)},
		}
		if kind, ok := owned[code]; ok {
			item.Ownership = kind
		}
		if detail := details[code]; detail != nil {
			item.AddedAt = detail.AddedAt
			for _, source := range detail.Sources {
				item.Sources = append(item.Sources, dltreeSourceRef{SourceID: source.SourceID, DisplayName: source.DisplayName})
			}
			item.Fallback.Title, item.Fallback.Circle = detail.Title, detail.Circle
			item.Fallback.VoiceActors = nonNilStrings(detail.VoiceActors)
			item.Fallback.SaleDate, item.Fallback.WorkType, item.Fallback.SizeBytes = detail.SaleDate, detail.WorkType, detail.SizeBytes
		}
		workDescribed := false
		if work, ok := works[code]; ok {
			item.Work = &work
			item.InLibrary = workHasFiles(work.Availability)
			workDescribed = described[work.ID]
		}
		card, carded := cards[code]
		switch {
		case carded && card.Status == codecard.StatusFound:
			item.Fallback.Described = dltreeDescribedCard
			item.Fallback.Title = firstNonBlankTrimmed(card.Title, item.Fallback.Title)
			item.Fallback.Circle = firstNonBlankTrimmed(card.Circle, item.Fallback.Circle)
			if len(card.VoiceActors) > 0 {
				item.Fallback.VoiceActors = card.VoiceActors
			}
			item.Fallback.Tags = nonNilStrings(cardTags[code])
			item.Fallback.SaleDate = firstNonBlankTrimmed(normalizeGraphReleaseDate(card.ReleaseDate), item.Fallback.SaleDate)
			item.Fallback.Rating, item.Fallback.RatingCount, item.Fallback.Sales = card.Rating, card.RatingCount, card.Sales
		case workDescribed:
			item.Fallback.Described = dltreeDescribedCard
		case carded:
			item.Fallback.Described = dltreeDescribedNotFound
		default:
			item.Fallback.Described = dltreeDescribedListing
			uncarded = append(uncarded, code)
		}
		items = append(items, item)
	}
	if len(uncarded) > 0 && !s.cfg.IsDemo() {
		s.codeCards.Enqueue(uncarded)
	}
	return items, nil
}

// dltreeSummary is whether discovery shows and what the switcher marks.
type dltreeSummary struct {
	Enabled bool                  `json:"enabled"`
	Sources []dltreeSummarySource `json:"sources"`
	Fields  []string              `json:"fields"`
	// Coverage counts the cards of every code the enabled sources list;
	// null when they cannot be counted.
	Coverage  *codecard.Coverage `json:"coverage"`
	NewSeenAt *string            `json:"newSeenAt"`
	NewUnseen int                `json:"newUnseen"`
}

// dltreeSummarySource is an enabled DLTree source with the cards of the codes
// it lists.
type dltreeSummarySource struct {
	dltree.EnabledSource
	Coverage *codecard.Coverage `json:"coverage"`
}

func (s *Server) dltreeSummaryOf(ctx context.Context, view dltreeView) (dltreeSummary, error) {
	summary := dltreeSummary{Enabled: len(view.sources) > 0, Sources: []dltreeSummarySource{}, Fields: []string{}}
	sourceStamps, stamps := []string{}, []string{}
	for _, source := range view.sources {
		state, err := s.dltree.State(ctx, source.SourceID)
		if err != nil {
			return summary, err
		}
		sourceStamps = append(sourceStamps, dltreeSyncStamp(state))
		stamps = append(stamps, strconv.FormatInt(source.SourceID, 10)+"="+dltreeSyncStamp(state))
	}
	// With several sources, every source's count and the merged one are read
	// in one pass over the merged listing, the first time one is not kept.
	var counted []codecard.Coverage
	count := func(index int, set codecard.CodeSet) func() (codecard.Coverage, bool, error) {
		return func() (codecard.Coverage, bool, error) {
			if len(view.sources) < 2 {
				coverage, err := codecard.CoverageOf(ctx, s.db, set, time.Now())
				return coverage, err == nil, err
			}
			if counted == nil {
				parts := make([]codecard.Part, len(view.sources))
				for position, source := range view.sources {
					parts[position] = codecard.Part{
						Condition: `EXISTS (SELECT 1 FROM dltree_entry AS own WHERE own.file_source_id = ? AND own.code = codes.code)`,
						Args:      []any{source.SourceID},
					}
				}
				coverages, err := codecard.CoveragesOf(ctx, s.db, dltree.Listed{Ownership: dltree.OwnershipAll}.CodeSet(), parts, time.Now())
				if err != nil {
					return codecard.Coverage{}, false, err
				}
				counted = coverages
			}
			return counted[index], true, nil
		}
	}
	for position, source := range view.sources {
		for _, field := range source.Fields {
			if !slices.Contains(summary.Fields, field) {
				summary.Fields = append(summary.Fields, field)
			}
		}
		item := dltreeSummarySource{EnabledSource: source}
		set := dltree.Listed{SourceID: source.SourceID, AnyState: true, Ownership: dltree.OwnershipAll}.CodeSet()
		if coverage, err := s.dltreeCoverageWith(dltreeCardScope(source.SourceID, "source"), sourceStamps[position], count(position+1, set)); err == nil {
			item.Coverage = &coverage
		} else {
			slog.Warn("dltree card coverage could not be read", "source_id", source.SourceID, "error", err)
		}
		summary.Sources = append(summary.Sources, item)
	}
	switch len(summary.Sources) {
	case 0:
	case 1:
		summary.Coverage = summary.Sources[0].Coverage
	default:
		if coverage, err := s.dltreeCoverageWith(dltreeCardScope(0, "all"), strings.Join(stamps, "\x00"), count(0, codecard.CodeSet{})); err == nil {
			summary.Coverage = &coverage
		} else {
			slog.Warn("dltree card coverage could not be read", "error", err)
		}
	}
	seen, err := s.dltree.NewSeenAt(ctx, view.user.ID)
	if err != nil {
		return summary, err
	}
	summary.NewSeenAt = seen
	if !summary.Enabled {
		return summary, nil
	}
	after := ""
	if seen != nil {
		after = *seen
	}
	view.listed.Ownership = dltree.OwnershipUnowned
	summary.NewUnseen, err = s.dltree.CountAddedAfter(ctx, view.listed, after)
	return summary, err
}

func (s *Server) getDLTreeSummary(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	summary, err := s.dltreeSummaryOf(r.Context(), view)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// markDLTreeNewSeen records that the account saw the newly listed works now.
func (s *Server) markDLTreeNewSeen(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	if err := s.dltree.MarkNewSeen(r.Context(), view.user.ID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		writeError(w, err)
		return
	}
	summary, err := s.dltreeSummaryOf(r.Context(), view)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

type dltreeWorksPage struct {
	Items    []dltreeWorkItem `json:"items"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

type dltreeNewPage struct {
	Batches []dltree.Batch `json:"batches"`
	Batch   *string        `json:"batch"`
	dltreeWorksPage
}

// browseDLTree reads one page of the listed codes in a selection and
// describes them.
func (s *Server) browseDLTree(ctx context.Context, user currentUser, listed dltree.Listed, query codecard.BrowseQuery, page, pageSize int) (dltreeWorksPage, error) {
	query.Offset, query.Limit = (page-1)*pageSize, pageSize
	browsed, total, err := codecard.Browse(ctx, s.db, listed.FolderSet(), query)
	if err != nil {
		return dltreeWorksPage{}, err
	}
	codes := make([]string, 0, len(browsed))
	for _, entry := range browsed {
		codes = append(codes, entry.Code)
	}
	items, err := s.dltreeWorkItems(ctx, user, codes)
	if err != nil {
		return dltreeWorksPage{}, err
	}
	return dltreeWorksPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// listDLTreeNew lists one batch of newly listed codes, the latest by default,
// newest code first.
func (s *Server) listDLTreeNew(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	page, pageSize := dltreePage(r)
	response := dltreeNewPage{Batches: []dltree.Batch{}, dltreeWorksPage: dltreeWorksPage{Items: []dltreeWorkItem{}, Page: page, PageSize: pageSize}}
	if len(view.sources) == 0 {
		writeJSON(w, http.StatusOK, response)
		return
	}
	batches, err := s.dltree.NewBatches(r.Context(), view.listed)
	if err != nil {
		writeError(w, err)
		return
	}
	response.Batches = batches
	key := strings.TrimSpace(r.URL.Query().Get("batch"))
	if key == "" && len(batches) > 0 {
		key = batches[0].Key
	}
	if key == "" {
		writeJSON(w, http.StatusOK, response)
		return
	}
	listed, valid, err := s.dltree.InBatch(r.Context(), view.listed, key)
	if err != nil {
		writeError(w, err)
		return
	}
	if !valid {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid batch", false)
		return
	}
	response.Batch = &key
	response.dltreeWorksPage, err = s.browseDLTree(r.Context(), view.user, listed, codecard.BrowseQuery{Order: codecard.OrderCode, Descending: true}, page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// dltreeOrders maps an order a request names to the browse's.
var dltreeOrders = map[string]string{
	"code": codecard.OrderCode, "added": codecard.OrderModified, "release": codecard.OrderRelease,
	"rating": codecard.OrderRating, "sales": codecard.OrderSales,
}

// dltreeBrowseTerms reads a browse's terms: q as text, and each tag, circle,
// and voice, excluded by a leading "-".
func dltreeBrowseTerms(r *http.Request) []codecard.Term {
	values := r.URL.Query()
	terms := []codecard.Term{}
	if q := strings.TrimSpace(values.Get("q")); q != "" {
		terms = append(terms, codecard.Term{Kind: codecard.TermText, Value: q})
	}
	for param, kind := range map[string]string{"tag": codecard.TermTag, "circle": codecard.TermCircle, "voice": codecard.TermVoice} {
		for _, raw := range values[param] {
			value, exclude := strings.TrimSpace(raw), false
			if rest, ok := strings.CutPrefix(value, "-"); ok {
				value, exclude = strings.TrimSpace(rest), true
			}
			if value != "" {
				terms = append(terms, codecard.Term{Kind: kind, Value: value, Exclude: exclude})
			}
		}
	}
	if rating, err := strconv.ParseFloat(strings.TrimSpace(values.Get("ratingMin")), 64); err == nil && rating > 0 {
		terms = append(terms, codecard.Term{Kind: codecard.TermRatingMin, Number: rating})
	}
	if sales, err := strconv.ParseFloat(strings.TrimSpace(values.Get("salesMin")), 64); err == nil && sales > 0 {
		terms = append(terms, codecard.Term{Kind: codecard.TermSalesMin, Number: sales})
	}
	// The order is fixed, so the same request reads the same statement.
	sort.SliceStable(terms, func(i, j int) bool { return terms[i].Kind < terms[j].Kind })
	return terms
}

// dltreeTypes reads the work types a request names, which only the sources
// that declare workType filter by.
func dltreeTypes(r *http.Request) []string {
	types := []string{}
	for _, raw := range r.URL.Query()["type"] {
		if value := strings.TrimSpace(raw); value != "" && !slices.Contains(types, value) {
			types = append(types, value)
		}
	}
	return types
}

// listDLTreeWorks lists every listed code with filters.
func (s *Server) listDLTreeWorks(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	page, pageSize := dltreePage(r)
	order, known := dltreeOrders[r.URL.Query().Get("order")]
	if !known {
		order = codecard.OrderCode
	}
	descending := r.URL.Query().Get("desc") != "false"
	listed := view.listed
	listed.Types = dltreeTypes(r)
	response, err := s.browseDLTree(r.Context(), view.user, listed, codecard.BrowseQuery{Terms: dltreeBrowseTerms(r), Order: order, Descending: descending}, page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// listDLTreeTypes counts the listed codes by work type.
func (s *Server) listDLTreeTypes(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	types := []dltree.TypeCount{}
	if len(view.sources) > 0 {
		var err error
		if types, err = s.dltree.Types(r.Context(), view.listed); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": types})
}
