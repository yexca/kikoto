package ranking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	ProviderDLsite = "dlsite"
	ProviderRemote = "remote_source"

	DefaultDepth = 100
	minDepth     = 10
	maxDepth     = 100

	firstYear = 2000

	// ReleaseWindow30Days limits a 24-hour, 7-day, or 30-day ranking to works
	// released within 30 days; SortSales orders a ranking by sales.
	ReleaseWindow30Days = "30d"
	SortSales           = "sale"
)

var (
	ErrListNotFound = errors.New("ranking not found")
	ErrListExists   = errors.New("this ranking is already tracked")
	ErrOrderUnknown = errors.New("this ranking has no such order")
)

// List is one tracked ranking with its schedule. A DLsite list is one period,
// and the annual ranking one year; a remote list is one source's popular list.
// Its variants are the orders it is pulled in.
type List struct {
	ID         int64  `json:"id"`
	Provider   string `json:"provider"`
	SourceID   *int64 `json:"sourceId"`
	SourceName string `json:"sourceName"`
	// SourceAvailable is false for a remote list whose source is disabled or
	// no longer compatible; its lists are not pulled until it is enabled.
	SourceAvailable        bool      `json:"sourceAvailable"`
	Period                 string    `json:"period"`
	Year                   int       `json:"year"`
	Depth                  int       `json:"depth"`
	Enabled                bool      `json:"enabled"`
	AutoRefresh            bool      `json:"autoRefresh"`
	RefreshIntervalMinutes int       `json:"refreshIntervalMinutes"`
	NextPullAt             *string   `json:"nextPullAt"`
	PullRequested          bool      `json:"pullRequested"`
	FinalAt                *string   `json:"finalAt"`
	FollowCurrentYear      bool      `json:"followCurrentYear"`
	LastPulledAt           *string   `json:"lastPulledAt"`
	LastStatus             string    `json:"lastStatus"`
	Variants               []Variant `json:"variants"`

	failureCount int
}

// Variant is one order of a list: all works or those released within 30 days,
// by popularity or by sales. Each variant keeps its own snapshots, statistics,
// and seen state.
type Variant struct {
	ID            int64   `json:"id"`
	ReleaseWindow string  `json:"releaseWindow"`
	Sort          string  `json:"sort"`
	LastPulledAt  *string `json:"lastPulledAt"`
	LastChangedAt *string `json:"lastChangedAt"`
	LastStatus    string  `json:"lastStatus"`
	// Unseen is true when the variant's latest snapshot is newer than the one
	// the account last displayed.
	Unseen bool `json:"unseen"`
}

// Order is a release window and sort a list can be pulled in. The zero value
// is every list's default order.
type Order struct {
	ReleaseWindow string
	Sort          string
}

// Known reports whether any list is pulled in the order.
func (order Order) Known() bool {
	return (order.ReleaseWindow == "" || order.ReleaseWindow == ReleaseWindow30Days) && (order.Sort == "" || order.Sort == SortSales)
}

// OrdersFor lists the orders of a kind of list, the default first: DLsite
// offers the 30-day release window on its 24-hour, 7-day, and 30-day rankings
// and the sales order on every voice ranking.
func OrdersFor(provider, period string) []Order {
	if provider == ProviderRemote {
		return []Order{{}}
	}
	if period == "day" || period == "week" || period == "month" {
		return []Order{{}, {ReleaseWindow: ReleaseWindow30Days}, {Sort: SortSales}, {ReleaseWindow: ReleaseWindow30Days, Sort: SortSales}}
	}
	return []Order{{}, {Sort: SortSales}}
}

// VariantFor returns the list's variant of an order, or ErrOrderUnknown when
// the list is not pulled in it.
func (list List) VariantFor(order Order) (Variant, error) {
	for _, variant := range list.Variants {
		if variant.ReleaseWindow == order.ReleaseWindow && variant.Sort == order.Sort {
			return variant, nil
		}
	}
	return Variant{}, ErrOrderUnknown
}

// ensureVariants adds the orders a list lacks.
func ensureVariants(ctx context.Context, tx *sql.Tx, listID int64, provider, period string) error {
	for _, order := range OrdersFor(provider, period) {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO ranking_variant (ranking_list_id, release_window, sort) VALUES (?, ?, ?) ON CONFLICT DO NOTHING
		`, listID, order.ReleaseWindow, order.Sort); err != nil {
			return err
		}
	}
	return nil
}

// catalogSourceTypesSQL lists the remote source types that rank works.
const catalogSourceTypesSQL = `'` + filesource.TypeKikoeruCompatible + `', '` + filesource.TypeKikoeruCompatible178 + `'`

// listSelectSQL reads lists with their source, and listOrderSQL puts them in
// the fixed order of the Rankings chips: DLsite 24 hours, 7 days, 30 days, the
// annual years newest first, and all time, then each remote source in its
// configured order.
const listSelectSQL = `
	SELECT list.id, list.provider, list.file_source_id, COALESCE(source.display_name, ''),
		COALESCE(source.enabled = 1 AND source.source_type IN (` + catalogSourceTypesSQL + `), 0),
		list.period, list.year, list.depth, list.enabled,
		list.auto_refresh, list.refresh_interval_minutes, list.next_pull_at, list.pull_requested_at IS NOT NULL,
		list.final_at, list.follow_current_year, list.failure_count,
		list.last_pulled_at, list.last_status
	FROM ranking_list AS list
	LEFT JOIN file_source AS source ON source.id = list.file_source_id
`

const listOrderSQL = `
	ORDER BY list.provider = 'remote_source',
		CASE list.period WHEN 'day' THEN 0 WHEN 'week' THEN 1 WHEN 'month' THEN 2 WHEN 'year' THEN 3 WHEN 'total' THEN 4 ELSE 5 END,
		list.year DESC, COALESCE(source.priority, 0), list.file_source_id, list.id
`

// LoadLists returns the tracked lists with the account's seen state, or only
// those switched on.
func (s *Store) LoadLists(ctx context.Context, userID int64, enabledOnly bool) ([]List, error) {
	where := ""
	if enabledOnly {
		where = "list.enabled = 1"
	}
	return loadLists(ctx, s.db, userID, where)
}

// LoadList returns one tracked list, or ErrListNotFound.
func (s *Store) LoadList(ctx context.Context, userID, id int64) (List, error) {
	lists, err := loadLists(ctx, s.db, userID, "list.id = ?", id)
	if err != nil {
		return List{}, err
	}
	if len(lists) == 0 {
		return List{}, ErrListNotFound
	}
	return lists[0], nil
}

func loadListsByID(ctx context.Context, db querier, ids []int64) ([]List, error) {
	if len(ids) == 0 {
		return []List{}, nil
	}
	where, args := sqlutil.Int64InQuery("list.id IN (%s)", ids)
	return loadLists(ctx, db, 0, where, args...)
}

func loadLists(ctx context.Context, db querier, userID int64, where string, args ...any) ([]List, error) {
	query := listSelectSQL
	if where != "" {
		query += " WHERE " + where
	}
	rows, err := db.QueryContext(ctx, query+listOrderSQL, args...)
	if err != nil {
		return nil, err
	}
	lists := []List{}
	index := map[int64]int{}
	for rows.Next() {
		list, err := scanList(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		index[list.ID] = len(lists)
		lists = append(lists, list)
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return nil, err
	}
	if len(lists) == 0 {
		return lists, nil
	}
	return lists, loadVariants(ctx, db, userID, lists, index)
}

func scanList(rows *sql.Rows) (List, error) {
	list := List{Variants: []Variant{}}
	var sourceID sql.NullInt64
	var nextPullAt, finalAt, lastPulledAt sql.NullString
	if err := rows.Scan(&list.ID, &list.Provider, &sourceID, &list.SourceName, &list.SourceAvailable,
		&list.Period, &list.Year, &list.Depth, &list.Enabled,
		&list.AutoRefresh, &list.RefreshIntervalMinutes, &nextPullAt, &list.PullRequested,
		&finalAt, &list.FollowCurrentYear, &list.failureCount,
		&lastPulledAt, &list.LastStatus); err != nil {
		return List{}, err
	}
	list.SourceID = sqlutil.Int64(sourceID)
	if !sourceID.Valid {
		list.SourceAvailable = true
	}
	list.FinalAt = sqlutil.String(finalAt)
	if !finalAt.Valid {
		list.NextPullAt = sqlutil.String(nextPullAt)
	}
	list.LastPulledAt = sqlutil.String(lastPulledAt)
	return list, nil
}

// loadVariants adds each list's orders with what the account has seen of them;
// index maps a list id to its place in lists.
func loadVariants(ctx context.Context, db querier, userID int64, lists []List, index map[int64]int) error {
	args := make([]any, 0, len(lists)+1)
	args = append(args, userID)
	for _, list := range lists {
		args = append(args, list.ID)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT variant.id, variant.ranking_list_id, variant.release_window, variant.sort,
			variant.last_pulled_at, variant.last_status,
			COALESCE(latest.id, 0), latest.pulled_at, COALESCE(state.seen_snapshot_id, 0)
		FROM ranking_variant AS variant
		LEFT JOIN ranking_snapshot AS latest ON latest.id = (
			SELECT snapshot.id FROM ranking_snapshot AS snapshot
			WHERE snapshot.ranking_variant_id = variant.id
			ORDER BY snapshot.pulled_at DESC, snapshot.id DESC
			LIMIT 1
		)
		LEFT JOIN user_ranking_state AS state ON state.ranking_variant_id = variant.id AND state.user_id = ?
		WHERE variant.ranking_list_id IN (`+sqlutil.Placeholders(len(lists))+`)
		ORDER BY variant.ranking_list_id, variant.sort, variant.release_window
	`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var variant Variant
		var listID, latestSnapshotID, seenSnapshotID int64
		var lastPulledAt, latestAt sql.NullString
		if err := rows.Scan(&variant.ID, &listID, &variant.ReleaseWindow, &variant.Sort,
			&lastPulledAt, &variant.LastStatus, &latestSnapshotID, &latestAt, &seenSnapshotID); err != nil {
			return err
		}
		variant.LastPulledAt = sqlutil.String(lastPulledAt)
		variant.LastChangedAt = sqlutil.String(latestAt)
		variant.Unseen = latestSnapshotID > seenSnapshotID
		list := &lists[index[listID]]
		list.Variants = append(list.Variants, variant)
	}
	return rows.Err()
}

// ListRequest names a list to track.
type ListRequest struct {
	Provider               string `json:"provider"`
	SourceID               int64  `json:"sourceId"`
	Period                 string `json:"period"`
	Year                   int    `json:"year"`
	Depth                  int    `json:"depth"`
	AutoRefresh            *bool  `json:"autoRefresh"`
	RefreshIntervalMinutes int    `json:"refreshIntervalMinutes"`
	// FollowCurrentYear is set by NormalizeListRequest: only the annual list
	// of the year in progress continues with the next year.
	FollowCurrentYear bool `json:"-"`
}

// NormalizeListRequest validates what a new list names and fills in what it
// leaves out. A DLsite list takes a period, or an annual year from 2000 to the
// year in progress in Japan. A past year is pulled once, not scheduled, and
// not continued with the next year. A remote list takes only its source, which
// the caller checks.
func NormalizeListRequest(request ListRequest, now time.Time) (ListRequest, error) {
	request.Provider = strings.TrimSpace(request.Provider)
	request.Period = strings.ToLower(strings.TrimSpace(request.Period))
	if request.Depth == 0 {
		request.Depth = DefaultDepth
	}
	if err := validateDepth(request.Depth); err != nil {
		return request, err
	}
	switch request.Provider {
	case ProviderDLsite:
		request.SourceID = 0
		switch request.Period {
		case "day", "week", "month", "total":
			request.Year = 0
		case "year":
			if current := dlsite.CurrentRankingYear(now); request.Year < firstYear || request.Year > current {
				return request, fmt.Errorf("year must be between %d and %d", firstYear, current)
			}
		default:
			return request, fmt.Errorf("period must be day, week, month, year, or total")
		}
	case ProviderRemote:
		if request.Period != "" || request.Year != 0 {
			return request, fmt.Errorf("a remote source ranking takes no period or year")
		}
	default:
		return request, fmt.Errorf("provider must be dlsite or remote_source")
	}
	limits := intervalRangeFor(request.Provider, request.Period)
	if request.RefreshIntervalMinutes == 0 {
		request.RefreshIntervalMinutes = limits.standard
	}
	if err := limits.validate(request.RefreshIntervalMinutes); err != nil {
		return request, err
	}
	pastYear := request.Period == "year" && request.Year != dlsite.CurrentRankingYear(now)
	autoRefresh := !pastYear
	if request.AutoRefresh != nil && autoRefresh {
		autoRefresh = *request.AutoRefresh
	}
	request.AutoRefresh = &autoRefresh
	request.FollowCurrentYear = !pastYear
	return request, nil
}

func validateDepth(depth int) error {
	if depth < minDepth || depth > maxDepth {
		return fmt.Errorf("depth must be between %d and %d", minDepth, maxDepth)
	}
	return nil
}

// AddList starts tracking the list of a normalized request, asks for its first
// pull, and returns its id, or ErrListExists.
func (s *Store) AddList(ctx context.Context, request ListRequest, now time.Time) (int64, error) {
	var sourceID any
	if request.Provider == ProviderRemote {
		sourceID = request.SourceID
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO ranking_list (provider, file_source_id, period, year, depth, auto_refresh, refresh_interval_minutes,
			follow_current_year, pull_requested_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING
	`, request.Provider, sourceID, request.Period, request.Year, request.Depth,
		*request.AutoRefresh, request.RefreshIntervalMinutes, request.FollowCurrentYear, sqlutil.Timestamp(now))
	if err != nil {
		return 0, err
	}
	if inserted, _ := result.RowsAffected(); inserted == 0 {
		return 0, ErrListExists
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := ensureVariants(ctx, tx, id, request.Provider, request.Period); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// ListUpdate changes a list's settings; a nil field stays as it is.
type ListUpdate struct {
	Enabled                *bool `json:"enabled"`
	AutoRefresh            *bool `json:"autoRefresh"`
	RefreshIntervalMinutes *int  `json:"refreshIntervalMinutes"`
	FollowCurrentYear      *bool `json:"followCurrentYear"`
	Depth                  *int  `json:"depth"`
}

// Updated returns the list with a settings change, or why it takes none. A
// finalized annual list keeps no schedule, so only whether it is shown and its
// depth change.
func (list List) Updated(update ListUpdate, now time.Time) (List, error) {
	if update.Enabled != nil {
		list.Enabled = *update.Enabled
	}
	if update.Depth != nil {
		list.Depth = *update.Depth
	}
	if err := validateDepth(list.Depth); err != nil {
		return list, err
	}
	if list.FinalAt != nil && (update.AutoRefresh != nil || update.RefreshIntervalMinutes != nil || update.FollowCurrentYear != nil) {
		return list, fmt.Errorf("a finished annual ranking has no schedule")
	}
	if update.AutoRefresh != nil {
		list.AutoRefresh = *update.AutoRefresh
	}
	if update.RefreshIntervalMinutes != nil {
		if err := intervalRangeFor(list.Provider, list.Period).validate(*update.RefreshIntervalMinutes); err != nil {
			return list, err
		}
		list.RefreshIntervalMinutes = *update.RefreshIntervalMinutes
	}
	if update.FollowCurrentYear != nil {
		if list.Period != "year" {
			return list, fmt.Errorf("only an annual ranking follows the current year")
		}
		if *update.FollowCurrentYear && !list.FollowCurrentYear && list.Year != dlsite.CurrentRankingYear(now) {
			return list, fmt.Errorf("only the annual ranking of the year in progress continues with the next year")
		}
		list.FollowCurrentYear = *update.FollowCurrentYear
	}
	return list, nil
}

// SaveList stores a list's settings and plans its next pull from its last one
// when its schedule changed. Otherwise the next pull stays as stored, so a
// pull that finished after current was read keeps the schedule it wrote.
func (s *Store) SaveList(ctx context.Context, current, next List, now time.Time) error {
	replan := next.FinalAt == nil && (current.AutoRefresh != next.AutoRefresh || current.RefreshIntervalMinutes != next.RefreshIntervalMinutes || current.Enabled != next.Enabled)
	nextPullAt := any(nil)
	if replan {
		from := now
		if next.LastPulledAt != nil {
			if last, ok := sqlutil.ParseTimestamp(*next.LastPulledAt); ok {
				from = last
			}
		}
		nextPullAt = sqlutil.OptionalTimestamp(nextPullAfter(next, from))
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE ranking_list
		SET enabled = ?, depth = ?, auto_refresh = ?, refresh_interval_minutes = ?, follow_current_year = ?,
			next_pull_at = CASE WHEN ? THEN ? ELSE next_pull_at END
		WHERE id = ?
	`, next.Enabled, next.Depth, next.AutoRefresh, next.RefreshIntervalMinutes, next.FollowCurrentYear, replan, nextPullAt, next.ID)
	return err
}

// DeleteList stops tracking a list and removes its history, or returns
// ErrListNotFound.
func (s *Store) DeleteList(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM ranking_list WHERE id = ?", id)
	if err != nil {
		return err
	}
	if removed, _ := result.RowsAffected(); removed == 0 {
		return ErrListNotFound
	}
	return nil
}
