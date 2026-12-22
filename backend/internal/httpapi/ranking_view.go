package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/ranking"
)

// A ranking page shows a view of a list's history (ranking.View) with the
// works it ranks: a code with a work shows that work, others show the
// ranking's own title and circle.

type rankingFallback struct {
	Code      string `json:"code"`
	Title     string `json:"title"`
	Circle    string `json:"circle"`
	CoverURL  string `json:"coverUrl"`
	DLsiteURL string `json:"dlsiteUrl"`
}

// rankingCard is how a ranked or dropped code is shown.
type rankingCard struct {
	Work *libraryWorkSummary `json:"work"`
	// InLibrary is true when the work has files: available local, cached, or
	// tracked remote locations. A work known only by its metadata is not.
	InLibrary bool `json:"inLibrary"`
	// Watched is true when the Availability Watch pool watches the code or
	// another edition of its family. It is stated only to accounts that may
	// see the pool.
	Watched  bool            `json:"watched"`
	Fallback rankingFallback `json:"fallback"`
}

type rankingItem struct {
	ranking.Item
	rankingCard
}

type rankingDroppedItem struct {
	ranking.DroppedItem
	rankingCard
}

type rankingCounts struct {
	ranking.ChangeCounts
	// NotInLibrary counts items whose code has no work with files.
	NotInLibrary int `json:"notInLibrary"`
}

// rankingHistoryBounds tells the history view what it can show: the first
// retained snapshot and the time from which every changed snapshot is kept.
// Earlier days keep only the order in effect at the end of each day.
type rankingHistoryBounds struct {
	FirstPulledAt *string `json:"firstPulledAt"`
	FullFrom      string  `json:"fullFrom"`
}

type rankingPage struct {
	ranking.View
	Counts  rankingCounts        `json:"counts"`
	Items   []rankingItem        `json:"items"`
	Dropped []rankingDroppedItem `json:"dropped"`
	History rankingHistoryBounds `json:"history"`
	Demo    bool                 `json:"demo"`
}

// newRankingPage lays out a view whose cards are still empty.
func newRankingPage(view ranking.View, contents ranking.Contents, fullFrom string) rankingPage {
	page := rankingPage{
		View: view, Counts: rankingCounts{ChangeCounts: contents.Counts},
		Items: make([]rankingItem, 0, len(contents.Items)), Dropped: make([]rankingDroppedItem, 0, len(contents.Dropped)),
		History: rankingHistoryBounds{FirstPulledAt: view.FirstPulledAt, FullFrom: fullFrom},
	}
	for _, item := range contents.Items {
		page.Items = append(page.Items, rankingItem{Item: item})
	}
	for _, item := range contents.Dropped {
		page.Dropped = append(page.Dropped, rankingDroppedItem{DroppedItem: item})
	}
	return page
}

// cards maps each shown code, ranked or dropped, to its card. A ranking holds
// a code once.
func (page *rankingPage) cards() map[string]*rankingCard {
	cards := make(map[string]*rankingCard, len(page.Items)+len(page.Dropped))
	for index := range page.Items {
		cards[page.Items[index].Code] = &page.Items[index].rankingCard
	}
	for index := range page.Dropped {
		cards[page.Dropped[index].Code] = &page.Dropped[index].rankingCard
	}
	return cards
}

// codes lists the shown codes, ranked before dropped.
func (page *rankingPage) codes() []string {
	codes := make([]string, 0, len(page.Items)+len(page.Dropped))
	for _, item := range page.Items {
		codes = append(codes, item.Code)
	}
	for _, item := range page.Dropped {
		codes = append(codes, item.Code)
	}
	return codes
}

var errRankingTimeInvalid = errors.New("the time must be an RFC 3339 timestamp")

var rankingSnapshotIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

// parseRankingTime reads a requested time as UTC.
func parseRankingTime(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Truncate(time.Second), nil
		}
	}
	return time.Time{}, errRankingTimeInvalid
}

// parseRankingOrder reads the order a request names: release is 30d for works
// released within 30 days, and sort is sale for the sales order. Omitted, they
// name the list's default order.
func parseRankingOrder(r *http.Request) (ranking.Order, error) {
	order := ranking.Order{
		ReleaseWindow: strings.TrimSpace(r.URL.Query().Get("release")),
		Sort:          strings.TrimSpace(r.URL.Query().Get("sort")),
	}
	if !order.Known() {
		return order, ranking.ErrOrderUnknown
	}
	return order, nil
}

// parseRankingPageRequest reads what a page shows: at selects a history page,
// and compare is seen, previous, a snapshot id, or a time.
func parseRankingPageRequest(r *http.Request) (ranking.ViewRequest, error) {
	order, err := parseRankingOrder(r)
	if err != nil {
		return ranking.ViewRequest{}, err
	}
	request := ranking.ViewRequest{Order: order}
	if raw := strings.TrimSpace(r.URL.Query().Get("at")); raw != "" {
		at, err := parseRankingTime(raw)
		if err != nil {
			return request, err
		}
		request.At = &at
	}
	switch compare := strings.TrimSpace(r.URL.Query().Get("compare")); {
	case compare == "", compare == ranking.BaselineSeen, compare == ranking.BaselinePrevious:
		request.Baseline = compare
	case rankingSnapshotIDPattern.MatchString(compare):
		request.Baseline = ranking.BaselineSnapshot
		if request.SnapshotID, err = strconv.ParseInt(compare, 10, 64); err != nil {
			return request, ranking.ErrSnapshotNotFound
		}
	default:
		at, err := parseRankingTime(compare)
		if err != nil {
			return request, ranking.ErrSnapshotNotFound
		}
		request.Baseline, request.BaselineAt = ranking.BaselineSnapshot, &at
	}
	return request, nil
}

func (s *Server) getRanking(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid ranking id", false)
		return
	}
	request, err := parseRankingPageRequest(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if s.cfg.IsDemo() {
		page, err := demoRankingPage(id, request)
		if err != nil {
			writeRankingViewError(w, err)
			return
		}
		s.writeRankingPage(w, r, page)
		return
	}
	list, err := s.loadVisibleRankingList(r.Context(), user, id)
	if err != nil {
		writeRankingError(w, err)
		return
	}
	page, err := s.loadRankingPage(r.Context(), user.ID, list, request)
	if err != nil {
		writeRankingViewError(w, err)
		return
	}
	if userHasPermission(user, "workflows:run") {
		if err := s.markRankingWatched(r.Context(), &page); err != nil {
			writeError(w, err)
			return
		}
	}
	s.writeRankingPage(w, r, page)
}

// writeRankingViewError also answers an order or a baseline the list does not
// have with 400.
func writeRankingViewError(w http.ResponseWriter, err error) {
	if errors.Is(err, ranking.ErrSnapshotNotFound) || errors.Is(err, ranking.ErrOrderUnknown) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	writeRankingError(w, err)
}

// loadVisibleRankingList hides a switched-off list from accounts that cannot
// configure rankings.
func (s *Server) loadVisibleRankingList(ctx context.Context, user currentUser, id int64) (ranking.List, error) {
	list, err := s.rankings.LoadList(ctx, user.ID, id)
	if err == nil && !list.Enabled && !userHasPermission(user, "metadata:sync") {
		return ranking.List{}, ranking.ErrListNotFound
	}
	return list, err
}

func (s *Server) loadRankingPage(ctx context.Context, userID int64, list ranking.List, request ranking.ViewRequest) (rankingPage, error) {
	view, contents, err := s.rankings.LoadView(ctx, userID, list, request)
	if err != nil {
		return rankingPage{}, err
	}
	page := newRankingPage(view, contents, formatWorkflowTimestamp(s.rankingRetention(ctx).FullHistoryFrom(time.Now())))
	if err := s.attachRankingWorks(ctx, userID, contents.Entries, &page); err != nil {
		return page, err
	}
	for _, item := range page.Items {
		if !item.InLibrary {
			page.Counts.NotInLibrary++
		}
	}
	return page, nil
}

// attachRankingWorks shows each code through its work when one exists, and
// gives every code a text card from the ranking and the catalogs.
func (s *Server) attachRankingWorks(ctx context.Context, userID int64, entries map[string]ranking.Entry, page *rankingPage) error {
	works, err := s.rankingWorkSummaries(ctx, userID, page.codes())
	if err != nil {
		return err
	}
	for code, card := range page.cards() {
		if work, ok := works[code]; ok {
			card.Work = &work
			card.InLibrary = workHasFiles(work.Availability)
		}
		card.Fallback = s.rankingFallback(ctx, page.List, code, entries[code])
	}
	return nil
}

// workHasFiles reports whether a work's availability names a location that
// plays: local, cached, or a tracked remote work's stream or download.
func workHasFiles(availability []string) bool {
	for _, kind := range availability {
		switch kind {
		case "local", "cache", "remote":
			return true
		}
	}
	return false
}

// markRankingWatched states which shown codes the Availability Watch pool
// watches.
func (s *Server) markRankingWatched(ctx context.Context, page *rankingPage) error {
	watched, err := s.activeAvailabilityWatchCodes(ctx, page.codes())
	if err != nil {
		return err
	}
	for code, card := range page.cards() {
		card.Watched = watched[code]
	}
	return nil
}

func (s *Server) rankingWorkSummaries(ctx context.Context, userID int64, codes []string) (map[string]libraryWorkSummary, error) {
	result := map[string]libraryWorkSummary{}
	if len(codes) == 0 {
		return result, nil
	}
	args := make([]any, 0, len(codes))
	for _, code := range codes {
		args = append(args, code)
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf("SELECT id, UPPER(primary_code) FROM work WHERE UPPER(primary_code) IN (%s)", sqlPlaceholders(len(codes))), args...)
	if err != nil {
		return nil, err
	}
	codeByID := map[int64]string{}
	ids := []any{}
	for rows.Next() {
		var id int64
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if _, seen := codeByID[id]; !seen {
			codeByID[id] = code
			ids = append(ids, id)
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// The Library list reads at most 100 works at a time.
	for start := 0; start < len(ids); start += 100 {
		chunk := ids[start:min(start+100, len(ids))]
		raw, err := s.libraryStore.ListMatching(ctx, userID, fmt.Sprintf("work.id IN (%s)", sqlPlaceholders(len(chunk))), chunk, 1, len(chunk), false)
		if err != nil {
			return nil, err
		}
		summaries, err := s.scanLibraryWorkRows(ctx, userID, raw, true)
		if err != nil {
			return nil, err
		}
		for _, summary := range summaries {
			if code, ok := codeByID[summary.ID]; ok {
				result[code] = summary
			}
		}
	}
	return result, nil
}

// rankingFallback describes a code from the ranking's own text, then the
// circle and voice actor catalogs. A remote list's cover goes through the
// image proxy, never as the source's address.
func (s *Server) rankingFallback(ctx context.Context, list ranking.List, code string, entry ranking.Entry) rankingFallback {
	fallback := rankingFallback{Code: code, Title: entry.Title, Circle: entry.Maker, CoverURL: s.coverURL(code), DLsiteURL: s.dlsiteURL(code)}
	if fallback.Title == "" {
		catalog := s.releaseFeedFallback(ctx, code)
		fallback.Title = catalog.Title
		fallback.Circle = firstNonBlankTrimmed(fallback.Circle, catalog.Circle)
	}
	if fallback.CoverURL == "" && entry.CoverURL != "" && list.SourceID != nil {
		fallback.CoverURL = s.remoteImageProxyURL(*list.SourceID, entry.CoverURL)
	}
	return fallback
}

const (
	rankingTimelineDefaultLimit = 100
	rankingTimelineMaxLimit     = 500
)

type rankingTimeline struct {
	ranking.Timeline
	Demo bool `json:"demo"`
}

func parseRankingTimelineRequest(r *http.Request) (ranking.TimelineRequest, error) {
	query := r.URL.Query()
	request := ranking.TimelineRequest{Limit: rankingTimelineDefaultLimit}
	order, err := parseRankingOrder(r)
	if err != nil {
		return request, err
	}
	request.Order = order
	for _, bound := range []struct {
		key    string
		target **time.Time
	}{{"from", &request.From}, {"to", &request.To}} {
		if raw := strings.TrimSpace(query.Get(bound.key)); raw != "" {
			parsed, err := parseRankingTime(raw)
			if err != nil {
				return request, err
			}
			*bound.target = &parsed
		}
	}
	if raw := strings.TrimSpace(query.Get("afterId")); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value <= 0 {
			return request, fmt.Errorf("afterId must be a snapshot id")
		}
		request.AfterID = value
	}
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > rankingTimelineMaxLimit {
			return request, fmt.Errorf("limit must be between 1 and %d", rankingTimelineMaxLimit)
		}
		request.Limit = value
	}
	return request, nil
}

func (s *Server) listRankingSnapshots(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid ranking id", false)
		return
	}
	request, err := parseRankingTimelineRequest(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if s.cfg.IsDemo() {
		timeline, err := demoRankingTimeline(id, request)
		if err != nil {
			writeRankingViewError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, timeline)
		return
	}
	list, err := s.loadVisibleRankingList(r.Context(), user, id)
	if err != nil {
		writeRankingError(w, err)
		return
	}
	variant, err := list.VariantFor(request.Order)
	if err != nil {
		writeRankingViewError(w, err)
		return
	}
	timeline, err := s.rankings.LoadTimeline(r.Context(), variant.ID, request)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rankingTimeline{Timeline: timeline})
}

func (s *Server) markRankingSeen(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	if s.cfg.IsDemo() {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid ranking id", false)
		return
	}
	var payload struct {
		SnapshotID int64 `json:"snapshotId"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload); err != nil || payload.SnapshotID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "snapshotId is required", false)
		return
	}
	if err := s.rankings.MarkSeen(r.Context(), user.ID, id, payload.SnapshotID); errors.Is(err, ranking.ErrSnapshotNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", err.Error(), false)
		return
	} else if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
