package ranking

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	maxTitleRunes = 300
	maxMakerRunes = 200
)

func (pull Pull) contentHash() string {
	codes := make([]string, 0, len(pull.Items))
	for _, item := range pull.Items {
		codes = append(codes, item.Code)
	}
	sum := sha256.Sum256([]byte(strings.Join(codes, "\n")))
	return hex.EncodeToString(sum[:])
}

func clampText(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if runes := []rune(value); len(runes) > limit {
		value = string(runes[:limit])
	}
	return value
}

// RecordPull stores one successful pull of a variant; runID is zero outside a
// run. An order equal to the variant's latest snapshot only refreshes the
// display text and moves that snapshot's confirmation forward; any other order
// becomes a new snapshot and updates each entry's streak, best rank, and
// appearances.
func (s *Store) RecordPull(ctx context.Context, variant Variant, runID int64, pull Pull, now time.Time) (Outcome, error) {
	outcome := Outcome{
		VariantID: variant.ID, ReleaseWindow: variant.ReleaseWindow, Sort: variant.Sort,
		Status: "succeeded", Items: len(pull.Items), SkippedWithoutCode: pull.SkippedWithoutCode,
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return outcome, err
	}
	defer func() { _ = tx.Rollback() }()
	recording := pullRecording{tx: tx, variantID: variant.ID, pulledAt: sqlutil.Timestamp(now)}
	latestID, latestHash, err := recording.latestSnapshot(ctx)
	if err != nil {
		return outcome, err
	}
	hash := pull.contentHash()
	outcome.Changed = latestID == 0 || latestHash != hash
	if outcome.Changed {
		err = recording.addSnapshot(ctx, latestID, runID, hash, pull.Items, &outcome)
	} else {
		err = recording.confirmSnapshot(ctx, latestID, pull.Items)
	}
	if err != nil {
		return outcome, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE ranking_variant SET last_pulled_at = ?, last_status = 'succeeded', last_error = '' WHERE id = ?
	`, recording.pulledAt, variant.ID); err != nil {
		return outcome, err
	}
	return outcome, tx.Commit()
}

// pullRecording writes one pull of a variant.
type pullRecording struct {
	tx        *sql.Tx
	variantID int64
	pulledAt  string
}

func (recording pullRecording) latestSnapshot(ctx context.Context) (int64, string, error) {
	var id int64
	var hash string
	err := recording.tx.QueryRowContext(ctx, `
		SELECT id, content_hash FROM ranking_snapshot WHERE ranking_variant_id = ? ORDER BY pulled_at DESC, id DESC LIMIT 1
	`, recording.variantID).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return id, hash, err
}

// entryTextSQL refreshes an entry's display text and keeps what a pull left
// out.
const entryTextSQL = `title = CASE WHEN ? <> '' THEN ? ELSE title END,
	maker_name = CASE WHEN ? <> '' THEN ? ELSE maker_name END,
	remote_work_id = CASE WHEN ? > 0 THEN ? ELSE remote_work_id END,
	remote_cover_url = CASE WHEN ? <> '' THEN ? ELSE remote_cover_url END`

func entryTextArgs(item PulledItem) []any {
	title, maker := clampText(item.Title, maxTitleRunes), clampText(item.Maker, maxMakerRunes)
	return []any{title, title, maker, maker, item.RemoteWorkID, item.RemoteWorkID, item.CoverURL, item.CoverURL}
}

// confirmSnapshot notes that a pull returned the latest snapshot's order again.
func (recording pullRecording) confirmSnapshot(ctx context.Context, snapshotID int64, items []PulledItem) error {
	if _, err := recording.tx.ExecContext(ctx, `
		UPDATE ranking_snapshot SET confirmed_until = MAX(COALESCE(confirmed_until, pulled_at), ?) WHERE id = ?
	`, recording.pulledAt, snapshotID); err != nil {
		return err
	}
	for _, item := range items {
		if _, err := recording.tx.ExecContext(ctx, "UPDATE ranking_entry SET "+entryTextSQL+" WHERE ranking_variant_id = ? AND primary_code = ?",
			append(entryTextArgs(item), recording.variantID, item.Code)...); err != nil {
			return err
		}
	}
	return nil
}

// addSnapshot stores a new order and counts how it differs from the previous
// snapshot in outcome.
func (recording pullRecording) addSnapshot(ctx context.Context, previousID, runID int64, hash string, items []PulledItem, outcome *Outcome) error {
	previous := map[string]bool{}
	if previousID > 0 {
		var err error
		if previous, err = recording.snapshotCodeSet(ctx, previousID); err != nil {
			return err
		}
	}
	snapshotID, err := sqlutil.InsertID(ctx, recording.tx, `
		INSERT INTO ranking_snapshot (ranking_variant_id, pulled_at, confirmed_until, workflow_run_id, item_count, content_hash) VALUES (?, ?, ?, NULLIF(?, 0), ?, ?)
	`, recording.variantID, recording.pulledAt, recording.pulledAt, runID, len(items), hash)
	if err != nil {
		return err
	}
	current := map[string]bool{}
	for index, item := range items {
		current[item.Code] = true
		if _, err := recording.tx.ExecContext(ctx, "INSERT INTO ranking_snapshot_item (snapshot_id, rank, primary_code) VALUES (?, ?, ?)", snapshotID, index+1, item.Code); err != nil {
			return err
		}
		known, err := recording.recordEntry(ctx, item, index+1, previous[item.Code])
		if err != nil {
			return err
		}
		switch {
		case !known:
			outcome.New++
		case !previous[item.Code]:
			outcome.Reentered++
		}
	}
	for code := range previous {
		if !current[code] {
			outcome.Dropped++
		}
	}
	return nil
}

func (recording pullRecording) snapshotCodeSet(ctx context.Context, snapshotID int64) (map[string]bool, error) {
	rows, err := recording.tx.QueryContext(ctx, "SELECT primary_code FROM ranking_snapshot_item WHERE snapshot_id = ?", snapshotID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	codes := map[string]bool{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes[code] = true
	}
	return codes, rows.Err()
}

// recordEntry updates a code's statistics with its rank in a new snapshot and
// reports whether the variant held the code before. continuing tells that the
// previous snapshot held it, so its streak goes on.
func (recording pullRecording) recordEntry(ctx context.Context, item PulledItem, rank int, continuing bool) (bool, error) {
	args := append(entryTextArgs(item), continuing, recording.pulledAt, recording.pulledAt, rank, recording.variantID, item.Code)
	updated, err := recording.tx.ExecContext(ctx, `
		UPDATE ranking_entry
		SET `+entryTextSQL+`,
			streak_started_at = CASE WHEN ? THEN streak_started_at ELSE ? END,
			last_seen_at = ?,
			best_rank = MIN(best_rank, ?),
			appearances = appearances + 1
		WHERE ranking_variant_id = ? AND primary_code = ?
	`, args...)
	if err != nil {
		return false, err
	}
	if known, err := updated.RowsAffected(); err != nil || known > 0 {
		return true, err
	}
	_, err = recording.tx.ExecContext(ctx, `
		INSERT INTO ranking_entry (ranking_variant_id, primary_code, title, maker_name, remote_work_id, remote_cover_url,
			first_seen_at, streak_started_at, last_seen_at, best_rank, appearances)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
	`, recording.variantID, item.Code, clampText(item.Title, maxTitleRunes), clampText(item.Maker, maxMakerRunes), item.RemoteWorkID, item.CoverURL,
		recording.pulledAt, recording.pulledAt, recording.pulledAt, rank)
	return false, err
}

// recordVariantFailure keeps the variant's last snapshot; the detailed error
// stays in the protected last_error.
func (s *Store) recordVariantFailure(ctx context.Context, variant Variant, status, message string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE ranking_variant SET last_status = ?, last_error = ? WHERE id = ?`, status, message, variant.ID)
	return err
}

// recordListPull schedules a list after a pull of its variants. A pull whose
// every variant succeeded plans the next one an interval later; any failed
// variant spaces out the retries. An annual list pulled completely after its
// year is finalized and, when it follows the current year, adds the list of
// the year in progress. It reports whether the pull finalized the list.
func (s *Store) recordListPull(ctx context.Context, list List, status, message string, now time.Time) (bool, error) {
	pulledAt := sqlutil.Timestamp(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	// The settings may have changed while the providers were asked.
	current, err := loadLists(ctx, tx, 0, "list.id = ?", list.ID)
	if err != nil {
		return false, err
	}
	if len(current) == 0 {
		return false, nil
	}
	list = current[0]
	if status != "succeeded" {
		failures := list.failureCount + 1
		if _, err := tx.ExecContext(ctx, `
			UPDATE ranking_list
			SET last_status = ?, last_error = ?, failure_count = ?, next_pull_at = ?,
				last_pulled_at = CASE WHEN ? THEN ? ELSE last_pulled_at END
			WHERE id = ?
		`, status, message, failures, sqlutil.OptionalTimestamp(retryPullAt(list, failures, now)), status == "partial", pulledAt, list.ID); err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	final := list.FinalAt == nil && list.Period == "year" && !now.Before(finalPullAt(list.Year))
	if final {
		list.FinalAt = &pulledAt
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE ranking_list
		SET last_pulled_at = ?, last_status = 'succeeded', last_error = '', failure_count = 0,
			next_pull_at = ?, final_at = ?
		WHERE id = ?
	`, pulledAt, sqlutil.OptionalTimestamp(nextPullAfter(list, now)), list.FinalAt, list.ID); err != nil {
		return false, err
	}
	if final && list.FollowCurrentYear {
		if err := followYearTx(ctx, tx, list, now); err != nil {
			return false, err
		}
	}
	return final, tx.Commit()
}

// followYearTx adds the list of the year in progress with the finalized list's
// settings and orders, and asks for its first pull.
func followYearTx(ctx context.Context, tx *sql.Tx, list List, now time.Time) error {
	year := dlsite.CurrentRankingYear(now)
	if year <= list.Year {
		return nil
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO ranking_list (provider, period, year, depth, enabled, auto_refresh, refresh_interval_minutes,
			follow_current_year, pull_requested_at)
		VALUES ('dlsite', 'year', ?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT DO NOTHING
	`, year, list.Depth, list.Enabled, list.AutoRefresh, list.RefreshIntervalMinutes, sqlutil.Timestamp(now))
	if err != nil {
		return err
	}
	if inserted, _ := result.RowsAffected(); inserted == 0 {
		return nil
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	return ensureVariants(ctx, tx, id, ProviderDLsite, "year")
}
