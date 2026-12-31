package metasync

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// SelectDLsiteTagSourceVariants is SelectDLsiteTagSourceVariant for many
// works, in two statements however many there are. A work whose family has no
// tag source is absent from the result. The variants carry only the fields a
// tag source is chosen and read by.
func SelectDLsiteTagSourceVariants(ctx context.Context, db *sqlutil.DB, workIDs []int64) (map[int64]DLsiteMetadataVariant, error) {
	families := map[int64]int64{}
	logicalIDs := []int64{}
	if err := sqlutil.ReadBatches(ctx, db, `
		SELECT work_id, logical_work_id FROM work_edition WHERE work_id IN (%s)
	`, nil, sqlutil.UniquePositiveInt64s(workIDs), func(rows *sql.Rows) error {
		var workID, logicalID int64
		if err := rows.Scan(&workID, &logicalID); err != nil {
			return err
		}
		families[workID] = logicalID
		logicalIDs = append(logicalIDs, logicalID)
		return nil
	}); err != nil {
		return nil, err
	}
	variants := map[int64][]DLsiteMetadataVariant{}
	if err := sqlutil.ReadBatches(ctx, db, `
		SELECT variant.id, variant.logical_work_id, variant.work_id, COALESCE(edition.primary_code, ''),
			variant.edition_language, variant.title, variant.tags_json, COALESCE(edition.is_canonical, 0)
		FROM dlsite_metadata_variant AS variant
		LEFT JOIN work_edition AS edition ON edition.work_id = variant.work_id
		WHERE variant.logical_work_id IN (%s)
		ORDER BY variant.fetched_at DESC, variant.id DESC
	`, nil, sqlutil.UniquePositiveInt64s(logicalIDs), func(rows *sql.Rows) error {
		var variant DLsiteMetadataVariant
		if err := rows.Scan(&variant.ID, &variant.LogicalWorkID, &variant.WorkID, &variant.PrimaryCode,
			&variant.EditionLanguage, &variant.Title, &variant.TagsJSON, &variant.IsCanonical); err != nil {
			return err
		}
		variants[variant.LogicalWorkID] = append(variants[variant.LogicalWorkID], variant)
		return nil
	}); err != nil {
		return nil, err
	}
	sources := map[int64]DLsiteMetadataVariant{}
	for logicalID, family := range variants {
		if source := chooseDLsiteTagSourceVariant(family); source.ID > 0 {
			sources[logicalID] = source
		}
	}
	result := map[int64]DLsiteMetadataVariant{}
	for workID, logicalID := range families {
		if source, ok := sources[logicalID]; ok {
			result[workID] = source
		}
	}
	return result, nil
}
