package library

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/personal"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// WorkCard is what a card of another edition takes over from the canonical
// work of its family.
type WorkCard struct {
	Title           string
	ReleaseDate     *string
	AgeRating       string
	Rating          *float64
	Sales           *int64
	RegularPrice    *int64
	CurrentPrice    *int64
	PriceCurrency   *string
	PermanentlyFree *bool
	// CardSummary and Snapshot are the columns of LatestSnapshotCardColumnsSQL
	// for the latest DLsite snapshot.
	CardSummary string
	Snapshot    string
	// Circle is nil without a primary circle.
	Circle *WorkCardCircle
}

type WorkCardCircle struct {
	DisplayName string
	ExternalID  string
}

func (s *Store) LoadWorkCards(ctx context.Context, workIDs []int64) (map[int64]WorkCard, error) {
	result := map[int64]WorkCard{}
	err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT work.id, work.title, work.release_date, work.age_rating, work.rating_average, work.sales_count,
			work.regular_price, work.current_price, work.price_currency, work.is_permanently_free,
			`+LatestSnapshotCardColumnsSQL("work.id", true)+`,
			circle.display_name, circle.external_id
		FROM work
		LEFT JOIN work_primary_circle AS circle ON circle.work_id = work.id
		WHERE work.id IN (%s)
	`, nil, sqlutil.UniquePositiveInt64s(workIDs), func(rows *sql.Rows) error {
		var workID int64
		var card WorkCard
		var release, currency, circleName, circleExternalID sql.NullString
		var rating sql.NullFloat64
		var sales, regularPrice, currentPrice sql.NullInt64
		var permanentlyFree sql.NullBool
		if err := rows.Scan(&workID, &card.Title, &release, &card.AgeRating, &rating, &sales,
			&regularPrice, &currentPrice, &currency, &permanentlyFree,
			&card.CardSummary, &card.Snapshot, &circleName, &circleExternalID); err != nil {
			return err
		}
		card.ReleaseDate, card.PriceCurrency = sqlutil.String(release), sqlutil.String(currency)
		card.Rating, card.Sales = sqlutil.Float64(rating), sqlutil.Int64(sales)
		card.RegularPrice, card.CurrentPrice = sqlutil.Int64(regularPrice), sqlutil.Int64(currentPrice)
		card.PermanentlyFree = sqlutil.Bool(permanentlyFree)
		if circleName.Valid {
			card.Circle = &WorkCardCircle{DisplayName: circleName.String, ExternalID: circleExternalID.String}
		}
		result[workID] = card
		return nil
	})
	return result, err
}

// LoadPlaybackCursors returns the user's stored position in the family of each
// work, whatever kind of file it is in. LoadProgress leaves out files without
// audio.
func (s *Store) LoadPlaybackCursors(ctx context.Context, userID int64, workIDs []int64) (map[int64]Progress, error) {
	result := map[int64]Progress{}
	err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT requested.id, playback.work_id, item.work_id, playback.media_item_id,
			playback.file_source_id, playback.location_id, playback.location_type, item.title,
			playback.position_seconds, playback.duration_seconds, playback.last_played_at, playback.completed
		FROM work AS requested
		CROSS JOIN user_work_playback_cursor AS playback
			ON playback.user_id = ? AND playback.work_id = `+personal.CanonicalWorkIDSQL("requested.id")+`
		INNER JOIN media_item AS item ON item.id = playback.media_item_id
		WHERE requested.id IN (%s)
	`, []any{userID}, sqlutil.UniquePositiveInt64s(workIDs), func(rows *sql.Rows) error {
		var requestedID int64
		var progress Progress
		var workID, mediaWorkID, mediaItemID, fileSourceID, locationID sql.NullInt64
		var duration sql.NullFloat64
		var lastPlayedAt sql.NullString
		if err := rows.Scan(&requestedID, &workID, &mediaWorkID, &mediaItemID, &fileSourceID, &locationID,
			&progress.LocationType, &progress.Title, &progress.PositionSeconds, &duration, &lastPlayedAt, &progress.Completed); err != nil {
			return err
		}
		progress.WorkID, progress.MediaWorkID = sqlutil.Int64(workID), sqlutil.Int64(mediaWorkID)
		progress.MediaItemID = sqlutil.Int64(mediaItemID)
		progress.FileSourceID, progress.LocationID = sqlutil.Int64(fileSourceID), sqlutil.Int64(locationID)
		progress.DurationSeconds, progress.LastPlayedAt = sqlutil.Float64(duration), sqlutil.String(lastPlayedAt)
		result[requestedID] = progress
		return nil
	})
	return result, err
}

// LoadManualCoverPaths returns the asset path of the manual cover of each
// work, keyed by primary code, for works that have one.
func (s *Store) LoadManualCoverPaths(ctx context.Context, codes []string) (map[string]string, error) {
	result := map[string]string{}
	err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT work.primary_code, override.asset_path
		FROM work
		INNER JOIN work_manual_override AS override ON override.work_id = work.id
		WHERE work.primary_code IN (%s) AND override.field_name = 'cover' AND override.asset_path <> ''
	`, nil, uniqueUpperStrings(codes), func(rows *sql.Rows) error {
		var code, assetPath string
		if err := rows.Scan(&code, &assetPath); err != nil {
			return err
		}
		result[code] = assetPath
		return nil
	})
	return result, err
}
