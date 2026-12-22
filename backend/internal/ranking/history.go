package ranking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// A view shows one snapshot of one order of a list compared with a baseline of
// the same order. The latest view compares the latest snapshot with the one
// the account last looked at, the previous snapshot, or one the account picks.
// A history view shows the snapshot in effect at a requested time, compared
// with the one before it by default, and says whether a pull confirmed that
// order at the time.

var (
	ErrSnapshotNotFound = errors.New("the snapshot to compare with is not available")
	// ErrOrderNotRecorded marks a snapshot that is not one of the list's.
	ErrOrderNotRecorded = errors.New("the ranking order is not recorded")
)

type SnapshotRef struct {
	ID             int64  `json:"id"`
	PulledAt       string `json:"pulledAt"`
	ConfirmedUntil string `json:"confirmedUntil"`
}

// The baselines a view compares its snapshot with.
const (
	BaselineSeen     = "seen"
	BaselinePrevious = "previous"
	BaselineSnapshot = "snapshot"
)

type Baseline struct {
	SnapshotRef
	// Kind is one of the Baseline constants.
	Kind string `json:"kind"`
}

// Coverage says how well the history knows the order at a time: confirmed when
// a pull returned it at or after the time, unpulled when no pull ran between
// its last confirmation and the time, and before when the time precedes the
// list's history.
type Coverage struct {
	State          string  `json:"state"`
	ConfirmedUntil *string `json:"confirmedUntil"`
}

// ViewRequest is what a view shows: the order, the snapshot in effect at At or
// the latest one, and the baseline it is compared with.
type ViewRequest struct {
	Order Order
	At    *time.Time
	// Baseline is one of the Baseline constants, or empty for what the account
	// last displayed on the latest view and the previous snapshot on a history
	// view. BaselineSnapshot names its snapshot by SnapshotID or by BaselineAt.
	Baseline   string
	SnapshotID int64
	BaselineAt *time.Time
}

// View is the shown snapshot with its place in the history of its order.
type View struct {
	List List `json:"list"`
	// Variant is the shown order of the list.
	Variant Variant `json:"variant"`
	// At is the requested time of a history view, empty for the latest.
	At               *string      `json:"at"`
	Snapshot         *SnapshotRef `json:"snapshot"`
	Coverage         *Coverage    `json:"coverage"`
	PreviousSnapshot *SnapshotRef `json:"previousSnapshot"`
	NextSnapshot     *SnapshotRef `json:"nextSnapshot"`
	Baseline         *Baseline    `json:"baseline"`
	// FirstPulledAt is when the order's first kept snapshot was pulled.
	FirstPulledAt *string `json:"-"`
}

const snapshotColumns = "id, pulled_at, COALESCE(confirmed_until, pulled_at)"

func scanSnapshot(row interface{ Scan(...any) error }) (*SnapshotRef, error) {
	var snapshot SnapshotRef
	err := row.Scan(&snapshot.ID, &snapshot.PulledAt, &snapshot.ConfirmedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snapshot, nil
}

// LoadView reads the snapshot a request names and compares it with its
// baseline. A view without a snapshot has no contents. It returns
// ErrOrderUnknown when the list is not pulled in the order, and
// ErrSnapshotNotFound when the picked baseline is not the order's.
func (s *Store) LoadView(ctx context.Context, userID int64, list List, request ViewRequest) (View, Contents, error) {
	variant, err := list.VariantFor(request.Order)
	if err != nil {
		return View{}, Contents{}, err
	}
	view := View{List: list, Variant: variant}
	var firstPulled sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT MIN(pulled_at) FROM ranking_snapshot WHERE ranking_variant_id = ?", variant.ID).Scan(&firstPulled); err != nil {
		return view, Contents{}, err
	}
	view.FirstPulledAt = sqlutil.String(firstPulled)
	shown, err := s.snapshotAt(ctx, variant.ID, request.At)
	if err != nil {
		return view, Contents{}, err
	}
	if request.At != nil {
		at := sqlutil.Timestamp(*request.At)
		view.At = &at
		view.Coverage = CoverageAt(shown, *request.At)
	}
	if shown == nil {
		if request.At != nil && firstPulled.Valid {
			view.NextSnapshot, err = scanSnapshot(s.db.QueryRowContext(ctx, `
				SELECT `+snapshotColumns+` FROM ranking_snapshot WHERE ranking_variant_id = ? ORDER BY pulled_at, id LIMIT 1
			`, variant.ID))
		}
		return view, Contents{}, err
	}
	view.Snapshot = shown
	if view.PreviousSnapshot, err = s.neighborSnapshot(ctx, variant.ID, *shown, -1); err != nil {
		return view, Contents{}, err
	}
	if view.NextSnapshot, err = s.neighborSnapshot(ctx, variant.ID, *shown, 1); err != nil {
		return view, Contents{}, err
	}
	if view.Baseline, err = s.baselineFor(ctx, userID, variant.ID, view.PreviousSnapshot, request); err != nil {
		return view, Contents{}, err
	}
	codes, err := s.snapshotCodes(ctx, shown.ID)
	if err != nil {
		return view, Contents{}, err
	}
	var baseCodes []string
	if view.Baseline != nil {
		if baseCodes, err = s.snapshotCodes(ctx, view.Baseline.ID); err != nil {
			return view, Contents{}, err
		}
	}
	entries, err := s.loadEntries(ctx, variant.ID)
	if err != nil {
		return view, Contents{}, err
	}
	return view, Compare(codes, baseCodes, entries, view.Baseline), nil
}

// snapshotAt is the snapshot in effect at a time: the latest pulled at or
// before it. A nil time reads the latest snapshot.
func (s *Store) snapshotAt(ctx context.Context, variantID int64, at *time.Time) (*SnapshotRef, error) {
	if at == nil {
		return scanSnapshot(s.db.QueryRowContext(ctx, `
			SELECT `+snapshotColumns+` FROM ranking_snapshot WHERE ranking_variant_id = ? ORDER BY pulled_at DESC, id DESC LIMIT 1
		`, variantID))
	}
	return scanSnapshot(s.db.QueryRowContext(ctx, `
		SELECT `+snapshotColumns+` FROM ranking_snapshot WHERE ranking_variant_id = ? AND pulled_at <= ? ORDER BY pulled_at DESC, id DESC LIMIT 1
	`, variantID, sqlutil.Timestamp(*at)))
}

// neighborSnapshot is the snapshot right before (direction < 0) or after
// (direction > 0) another one.
func (s *Store) neighborSnapshot(ctx context.Context, variantID int64, snapshot SnapshotRef, direction int) (*SnapshotRef, error) {
	if direction < 0 {
		return scanSnapshot(s.db.QueryRowContext(ctx, `
			SELECT `+snapshotColumns+` FROM ranking_snapshot
			WHERE ranking_variant_id = ? AND (pulled_at < ? OR (pulled_at = ? AND id < ?))
			ORDER BY pulled_at DESC, id DESC LIMIT 1
		`, variantID, snapshot.PulledAt, snapshot.PulledAt, snapshot.ID))
	}
	return scanSnapshot(s.db.QueryRowContext(ctx, `
		SELECT `+snapshotColumns+` FROM ranking_snapshot
		WHERE ranking_variant_id = ? AND (pulled_at > ? OR (pulled_at = ? AND id > ?))
		ORDER BY pulled_at, id LIMIT 1
	`, variantID, snapshot.PulledAt, snapshot.PulledAt, snapshot.ID))
}

func (s *Store) snapshotByID(ctx context.Context, variantID, snapshotID int64) (*SnapshotRef, error) {
	return scanSnapshot(s.db.QueryRowContext(ctx, `
		SELECT `+snapshotColumns+` FROM ranking_snapshot WHERE id = ? AND ranking_variant_id = ?
	`, snapshotID, variantID))
}

// CoverageAt describes how well a snapshot covers a requested time.
func CoverageAt(snapshot *SnapshotRef, at time.Time) *Coverage {
	if snapshot == nil {
		return &Coverage{State: "before"}
	}
	confirmed := snapshot.ConfirmedUntil
	coverage := &Coverage{State: "confirmed", ConfirmedUntil: &confirmed}
	if until, ok := sqlutil.ParseTimestamp(confirmed); ok && at.After(until) {
		coverage.State = "unpulled"
	}
	return coverage
}

// baselineFor picks the snapshot to compare a shown one with. With no seen
// snapshot, such as on a first visit or after the seen one was removed, the
// seen baseline is the previous snapshot, as it is on a history view.
func (s *Store) baselineFor(ctx context.Context, userID, variantID int64, previous *SnapshotRef, request ViewRequest) (*Baseline, error) {
	var picked *SnapshotRef
	var err error
	switch {
	case request.Baseline == BaselineSnapshot && request.BaselineAt != nil:
		picked, err = s.snapshotAt(ctx, variantID, request.BaselineAt)
	case request.Baseline == BaselineSnapshot:
		picked, err = s.snapshotByID(ctx, variantID, request.SnapshotID)
	case request.Baseline != BaselinePrevious && request.At == nil:
		seen, err := s.seenSnapshot(ctx, userID, variantID)
		if err != nil {
			return nil, err
		}
		if seen != nil {
			return &Baseline{SnapshotRef: *seen, Kind: BaselineSeen}, nil
		}
		fallthrough
	default:
		if previous == nil {
			return nil, nil
		}
		return &Baseline{SnapshotRef: *previous, Kind: BaselinePrevious}, nil
	}
	if err != nil {
		return nil, err
	}
	if picked == nil {
		return nil, ErrSnapshotNotFound
	}
	return &Baseline{SnapshotRef: *picked, Kind: BaselineSnapshot}, nil
}

func (s *Store) seenSnapshot(ctx context.Context, userID, variantID int64) (*SnapshotRef, error) {
	var seenID sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT seen_snapshot_id FROM user_ranking_state WHERE user_id = ? AND ranking_variant_id = ?
	`, userID, variantID).Scan(&seenID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !seenID.Valid {
		return nil, nil
	}
	return s.snapshotByID(ctx, variantID, seenID.Int64)
}

func (s *Store) snapshotCodes(ctx context.Context, snapshotID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT primary_code FROM ranking_snapshot_item WHERE snapshot_id = ? ORDER BY rank", snapshotID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	codes := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

// SnapshotCodes lists the codes of one of a list's snapshots in rank order, or
// returns ErrOrderNotRecorded when the snapshot is not the list's.
func (s *Store) SnapshotCodes(ctx context.Context, listID, snapshotID int64) ([]string, error) {
	if _, err := s.snapshotVariant(ctx, listID, snapshotID); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOrderNotRecorded
	} else if err != nil {
		return nil, err
	}
	return s.snapshotCodes(ctx, snapshotID)
}

// snapshotVariant is the order of a list a snapshot belongs to, or
// sql.ErrNoRows when the snapshot is not the list's.
func (s *Store) snapshotVariant(ctx context.Context, listID, snapshotID int64) (int64, error) {
	return sqlutil.SelectID(ctx, s.db, `
		SELECT snapshot.ranking_variant_id FROM ranking_snapshot AS snapshot
		INNER JOIN ranking_variant AS variant ON variant.id = snapshot.ranking_variant_id
		WHERE snapshot.id = ? AND variant.ranking_list_id = ?
	`, snapshotID, listID)
}

// MarkSeen records the snapshot an account displayed, for the order it belongs
// to, or returns ErrSnapshotNotFound when it is not the list's. It never
// replaces a newer snapshot, so a page opened before a refresh does not move
// the account back.
func (s *Store) MarkSeen(ctx context.Context, userID, listID, snapshotID int64) error {
	variantID, err := s.snapshotVariant(ctx, listID, snapshotID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSnapshotNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO user_ranking_state (user_id, ranking_variant_id, seen_snapshot_id, seen_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(user_id, ranking_variant_id) DO UPDATE SET
			seen_snapshot_id = excluded.seen_snapshot_id,
			seen_at = excluded.seen_at
		WHERE user_ranking_state.seen_snapshot_id IS NULL OR user_ranking_state.seen_snapshot_id < excluded.seen_snapshot_id
	`, userID, variantID, snapshotID)
	return err
}

// Timeline is one page of an order's snapshots, oldest first, within a
// requested time range.
type Timeline struct {
	Snapshots     []SnapshotRef `json:"snapshots"`
	NextAfterID   *int64        `json:"nextAfterId"`
	FirstPulledAt *string       `json:"firstPulledAt"`
	LastPulledAt  *string       `json:"lastPulledAt"`
}

// TimelineRequest selects the snapshots pulled from From until before To, at
// most Limit of them after the snapshot AfterID.
type TimelineRequest struct {
	Order    Order
	From, To *time.Time
	AfterID  int64
	Limit    int
}

// LoadTimeline reads the timeline of a list's order.
func (s *Store) LoadTimeline(ctx context.Context, variantID int64, request TimelineRequest) (Timeline, error) {
	timeline := Timeline{Snapshots: []SnapshotRef{}}
	var first, last sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT MIN(pulled_at), MAX(pulled_at) FROM ranking_snapshot WHERE ranking_variant_id = ?", variantID).Scan(&first, &last); err != nil {
		return timeline, err
	}
	timeline.FirstPulledAt, timeline.LastPulledAt = sqlutil.String(first), sqlutil.String(last)
	where, args := "ranking_variant_id = ?", []any{variantID}
	if request.From != nil {
		where += " AND pulled_at >= ?"
		args = append(args, sqlutil.Timestamp(*request.From))
	}
	if request.To != nil {
		where += " AND pulled_at < ?"
		args = append(args, sqlutil.Timestamp(*request.To))
	}
	if request.AfterID > 0 {
		where += " AND (pulled_at, id) > (SELECT pulled_at, id FROM ranking_snapshot WHERE id = ? AND ranking_variant_id = ?)"
		args = append(args, request.AfterID, variantID)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+snapshotColumns+" FROM ranking_snapshot WHERE "+where+" ORDER BY pulled_at, id LIMIT ?", append(args, request.Limit+1)...)
	if err != nil {
		return timeline, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		snapshot, err := scanSnapshot(rows)
		if err != nil {
			return timeline, err
		}
		timeline.Snapshots = append(timeline.Snapshots, *snapshot)
	}
	if err := rows.Err(); err != nil {
		return timeline, err
	}
	if len(timeline.Snapshots) > request.Limit {
		timeline.Snapshots = timeline.Snapshots[:request.Limit]
		next := timeline.Snapshots[request.Limit-1].ID
		timeline.NextAfterID = &next
	}
	return timeline, nil
}
