package codecard

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/remotemetadata"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// CatalogCards describes codes from the catalogs Kikoto already keeps, a voice
// actor's catalog before a circle's, without asking any provider. A catalog
// carries no cover, so a card from it is never cover-cached and never stored.
func CatalogCards(ctx context.Context, db *sqlutil.DB, codes []string) (map[string]Card, error) {
	cards := map[string]Card{}
	normalized := uniqueCodes(codes)
	for start := 0; start < len(normalized); start += lookupBatch {
		chunk := normalized[start:min(start+lookupBatch, len(normalized))]
		if err := voiceCatalogCards(ctx, db, chunk, cards); err != nil {
			return nil, err
		}
		missing := make([]string, 0, len(chunk))
		for _, code := range chunk {
			if _, ok := cards[code]; !ok {
				missing = append(missing, code)
			}
		}
		if len(missing) == 0 {
			continue
		}
		if err := circleCatalogCards(ctx, db, missing, cards); err != nil {
			return nil, err
		}
	}
	return cards, nil
}

// voiceCatalogCards reads the newest voice catalog entry of each code, with
// the localized tag names of the source that saw it last.
func voiceCatalogCards(ctx context.Context, db *sqlutil.DB, codes []string, cards map[string]Card) error {
	query, args := sqlutil.StringInQuery(`
		SELECT UPPER(primary_code), title, COALESCE(release_date, ''), circle, age_rating, tags_json, voice_actors_json,
			rating_average, rating_count, sales_count, current_price,
			COALESCE((SELECT json_extract(source.raw_json, '$.tags') FROM voice_catalog_source AS source
				WHERE source.catalog_item_id = voice_catalog_item.id AND json_type(source.raw_json, '$.tags') = 'array'
				ORDER BY source.last_seen_at DESC, source.id DESC LIMIT 1), '[]')
		FROM voice_catalog_item
		WHERE UPPER(primary_code) IN (%s) AND title <> ''
		ORDER BY last_seen_at DESC, id DESC`, codes)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var card Card
		var tagsJSON, voicesJSON, sourceTagsJSON string
		var rating sql.NullFloat64
		var ratingCount, sales, price sql.NullInt64
		if err := rows.Scan(&card.Code, &card.Title, &card.ReleaseDate, &card.Circle, &card.AgeRating, &tagsJSON, &voicesJSON,
			&rating, &ratingCount, &sales, &price, &sourceTagsJSON); err != nil {
			return err
		}
		if _, ok := cards[card.Code]; ok {
			continue
		}
		card.Status = StatusFound
		card.Tags, card.VoiceActors = catalogTags(sourceTagsJSON, tagsJSON), decodeNames(voicesJSON)
		card.Rating = nullFloat(rating)
		card.RatingCount, card.Sales, card.Price = nullInt(ratingCount), nullInt(sales), nullInt(price)
		cards[card.Code] = card
	}
	return rows.Err()
}

// catalogTags are the tags of a source's answer with every name it gives
// them, or the catalog entry's stored names when the answer has none.
func catalogTags(sourceTagsJSON, tagsJSON string) []metadatatags.SourceTag {
	declared, err := remotemetadata.DecodeTags([]byte(sourceTagsJSON))
	if err != nil || len(declared) == 0 {
		return storedTags(tagsJSON, "")
	}
	tags := make([]metadatatags.SourceTag, 0, len(declared))
	for _, tag := range declared {
		tags = append(tags, metadatatags.SourceTag{ProviderTag: tag})
	}
	return tags
}

// circleCatalogCards reads the newest circle catalog entry of each code.
func circleCatalogCards(ctx context.Context, db *sqlutil.DB, codes []string, cards map[string]Card) error {
	query, args := sqlutil.StringInQuery(`
		SELECT UPPER(item.primary_code), item.title, COALESCE(item.release_date, ''), party.display_name
		FROM party_catalog_item AS item INNER JOIN party ON party.id = item.party_id
		WHERE UPPER(item.primary_code) IN (%s) AND item.title <> ''
		ORDER BY item.last_seen_at DESC, item.id DESC`, codes)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var card Card
		if err := rows.Scan(&card.Code, &card.Title, &card.ReleaseDate, &card.Circle); err != nil {
			return err
		}
		if _, ok := cards[card.Code]; ok {
			continue
		}
		card.Status = StatusFound
		card.VoiceActors = []string{}
		cards[card.Code] = card
	}
	return rows.Err()
}

// DescribedWorks returns which of the works a provider describes: those with
// a metadata snapshot. A work without one, such as a local folder never
// synchronized, shows only its folder name, so a card for it still needs a
// card of its own.
func DescribedWorks(ctx context.Context, db *sqlutil.DB, workIDs []int64) (map[int64]bool, error) {
	described := map[int64]bool{}
	ids := sqlutil.UniquePositiveInt64s(workIDs)
	for start := 0; start < len(ids); start += lookupBatch {
		query, args := sqlutil.Int64InQuery(`SELECT DISTINCT work_id FROM metadata_snapshot WHERE work_id IN (%s)`, ids[start:min(start+lookupBatch, len(ids))])
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return nil, err
			}
			described[id] = true
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return described, nil
}
