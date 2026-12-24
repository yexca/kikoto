// Package circleseries stores the DLsite series of a circle and the works each
// one lists.
package circleseries

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// SaveTx stores the series a circle catalog pull read. A series' works become
// the ones DLsite lists plus the ones a manual override assigns to it. A series
// whose works could not be fetched keeps its stored works. With complete, the
// pull names every series of the circle, so the others are removed unless a
// manual override still assigns works to them.
func SaveTx(ctx context.Context, tx *sql.Tx, partyID, providerID int64, list []dlsite.MakerSeries, complete bool) error {
	listed := map[string]bool{}
	for _, series := range list {
		titleID := strings.ToUpper(strings.TrimSpace(series.TitleID))
		name := strings.TrimSpace(series.Name)
		listed[titleID] = true
		if titleID == "" || name == "" {
			continue
		}
		seriesID, err := upsert(ctx, tx, partyID, providerID, titleID, name, series)
		if err != nil {
			return err
		}
		if series.FetchErr != nil {
			continue
		}
		if err := replaceWorks(ctx, tx, seriesID, series.WorkCodes); err != nil {
			return err
		}
	}
	unlisted := []int64{}
	if complete {
		var err error
		if unlisted, err = unlistedSeries(ctx, tx, partyID, providerID, listed); err != nil {
			return err
		}
	}
	for _, seriesID := range unlisted {
		if err := replaceWorks(ctx, tx, seriesID, nil); err != nil {
			return err
		}
	}
	if err := addManualWorks(ctx, tx, partyID, providerID); err != nil {
		return err
	}
	for _, seriesID := range unlisted {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM party_series
			WHERE id = ? AND NOT EXISTS (SELECT 1 FROM party_series_work WHERE series_id = party_series.id)
		`, seriesID); err != nil {
			return err
		}
	}
	return nil
}

// upsert also records whether the pull read the series' works: raw_json holds
// a null work_codes until a later pull reads them.
func upsert(ctx context.Context, tx *sql.Tx, partyID, providerID int64, titleID, name string, series dlsite.MakerSeries) (int64, error) {
	if series.FetchErr != nil {
		series.WorkCodes = nil
	} else if series.WorkCodes == nil {
		series.WorkCodes = []string{}
	}
	raw, err := json.Marshal(series)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO party_series (party_id, provider_id, title_id, name, url, declared_works, raw_json, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(party_id, provider_id, title_id) DO UPDATE SET
			name = excluded.name,
			url = excluded.url,
			declared_works = excluded.declared_works,
			raw_json = excluded.raw_json,
			last_seen_at = CURRENT_TIMESTAMP
	`, partyID, providerID, titleID, name, strings.TrimSpace(series.URL), series.WorkCount, string(raw)); err != nil {
		return 0, err
	}
	return sqlutil.SelectID(ctx, tx, "SELECT id FROM party_series WHERE party_id = ? AND provider_id = ? AND title_id = ?", partyID, providerID, titleID)
}

func replaceWorks(ctx context.Context, tx *sql.Tx, seriesID int64, codes []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM party_series_work WHERE series_id = ?", seriesID); err != nil {
		return err
	}
	for position, code := range codes {
		code = strings.ToUpper(strings.TrimSpace(code))
		if code == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO party_series_work (series_id, primary_code, position, updated_at)
			VALUES (?, ?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(series_id, primary_code) DO UPDATE SET
				position = excluded.position,
				updated_at = CURRENT_TIMESTAMP
		`, seriesID, code, position+1); err != nil {
			return err
		}
	}
	return nil
}

func unlistedSeries(ctx context.Context, tx *sql.Tx, partyID, providerID int64, listed map[string]bool) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id, title_id FROM party_series WHERE party_id = ? AND provider_id = ?", partyID, providerID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []int64{}
	for rows.Next() {
		var id int64
		var titleID string
		if err := rows.Scan(&id, &titleID); err != nil {
			return nil, err
		}
		if !listed[strings.ToUpper(titleID)] {
			ids = append(ids, id)
		}
	}
	return ids, sqlutil.CloseRows(rows)
}

// addManualWorks lists each work in the circle's series its manual override
// names. An override without a circle matches the series id alone.
func addManualWorks(ctx context.Context, tx *sql.Tx, partyID, providerID int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO party_series_work (series_id, primary_code, updated_at)
		SELECT series.id, UPPER(work.primary_code), CURRENT_TIMESTAMP
		FROM work_manual_override AS manual
		INNER JOIN work ON work.id = manual.work_id
		INNER JOIN party_series AS series
			ON UPPER(series.title_id) = UPPER(json_extract(manual.value_json, '$.titleId'))
		WHERE manual.field_name = 'series'
			AND series.party_id = ? AND series.provider_id = ?
			AND (
				COALESCE(json_extract(manual.value_json, '$.circleExternalId'), '') = ''
				OR EXISTS (
					SELECT 1
					FROM party_external_id AS external
					WHERE external.party_id = series.party_id
						AND UPPER(external.external_id) = UPPER(json_extract(manual.value_json, '$.circleExternalId'))
				)
			)
		ON CONFLICT(series_id, primary_code) DO NOTHING
	`, partyID, providerID)
	return err
}

// CirclesWaitingForSubscribedSeries returns the circles with an active
// subscription to a series whose works the last pull could not read. Whether
// that series lists a new work is unknown until a pull reads it.
func CirclesWaitingForSubscribedSeries(ctx context.Context, db *sqlutil.DB) (map[int64]bool, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT series.party_id
		FROM creator_subscription AS sub
		INNER JOIN party_series AS series
			ON series.party_id = sub.party_id AND UPPER(series.title_id) = sub.series_title_id
		WHERE sub.subject_kind = 'series' AND sub.activated_at IS NOT NULL
			AND json_type(series.raw_json, '$.work_codes') = 'null'
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	waiting := map[int64]bool{}
	for rows.Next() {
		var partyID int64
		if err := rows.Scan(&partyID); err != nil {
			return nil, err
		}
		waiting[partyID] = true
	}
	return waiting, sqlutil.CloseRows(rows)
}
