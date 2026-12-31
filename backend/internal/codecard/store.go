// Package codecard keeps what a card shows for a catalog code that no work
// describes, such as a work folder an OpenList source lists. A card never
// creates a work and is not a metadata snapshot: metadata sync ignores it,
// it never reaches the library's tags, people, search, or recommendations,
// and an administrator may delete every card at any time. Only the tab of the
// source that lists the code matches and orders by it (see Browse).
package codecard

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/searchtext"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

const (
	// StatusFound is a code DLsite describes.
	StatusFound = "found"
	// StatusNotFound is a code DLsite lists no product for. Its card is kept
	// so the code is not requested again.
	StatusNotFound = "not_found"
)

// lookupBatch bounds the codes one lookup statement names.
const lookupBatch = 200

// Card is what a card shows for a code.
type Card struct {
	Code        string
	Status      string
	Title       string
	Circle      string
	ReleaseDate string
	AgeRating   string
	// Tags are named for a viewer by TagNames. A stored card keeps each tag's
	// name as DLsite gave it and its genre id.
	Tags        []metadatatags.SourceTag
	VoiceActors []string
	Rating      *float64
	RatingCount *int64
	Sales       *int64
	Price       *int64
	// CoverCached says the card fill saved the product cover into the cover
	// cache.
	CoverCached bool
}

// NormalizeCode is the form cards are stored and looked up by.
func NormalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// Lookup returns the stored cards of the codes, by normalized code.
func Lookup(ctx context.Context, db *sqlutil.DB, codes []string) (map[string]Card, error) {
	cards := map[string]Card{}
	normalized := uniqueCodes(codes)
	for start := 0; start < len(normalized); start += lookupBatch {
		chunk := normalized[start:min(start+lookupBatch, len(normalized))]
		query, args := sqlutil.StringInQuery(`
			SELECT primary_code, status, title, circle, release_date, age_rating, tags_json, COALESCE(genre_ids_json, ''), voice_actors_json,
				rating, rating_count, sales, price, cover_cached
			FROM code_card WHERE primary_code IN (%s)`, chunk)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var card Card
			var tagsJSON, genresJSON, voicesJSON string
			var rating sql.NullFloat64
			var ratingCount, sales, price sql.NullInt64
			if err := rows.Scan(&card.Code, &card.Status, &card.Title, &card.Circle, &card.ReleaseDate, &card.AgeRating,
				&tagsJSON, &genresJSON, &voicesJSON, &rating, &ratingCount, &sales, &price, &card.CoverCached); err != nil {
				_ = rows.Close()
				return nil, err
			}
			card.Tags = storedTags(tagsJSON, genresJSON)
			card.VoiceActors = decodeNames(voicesJSON)
			card.Rating = nullFloat(rating)
			card.RatingCount, card.Sales, card.Price = nullInt(ratingCount), nullInt(sales), nullInt(price)
			cards[card.Code] = card
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return cards, nil
}

// TagNames names each card's tags, by the cards' keys, in the priority of
// languages, as the tags of a library work are named (see
// metadatatags.ResolveSourceTags). A name two of a card's tags share is listed
// once.
func TagNames(ctx context.Context, db *sqlutil.DB, cards map[string]Card, languages []string) (map[string][]string, error) {
	codes := make([]string, 0, len(cards))
	tags := []metadatatags.SourceTag{}
	for code, card := range cards {
		codes = append(codes, code)
		tags = append(tags, card.Tags...)
	}
	resolved, err := metadatatags.ResolveSourceTags(ctx, db, tags, languages)
	if err != nil {
		return nil, err
	}
	result := make(map[string][]string, len(cards))
	for _, code := range codes {
		names := []string{}
		for range cards[code].Tags {
			names, resolved = append(names, resolved[0].DisplayName), resolved[1:]
		}
		result[code] = uniqueNames(names)
	}
	return result, nil
}

// Save stores a card, replacing the code's earlier one, with its folded
// search text.
func Save(ctx context.Context, db *sqlutil.DB, card Card, now time.Time) error {
	code := NormalizeCode(card.Code)
	if code == "" {
		return fmt.Errorf("code card without a code")
	}
	if card.Status != StatusFound && card.Status != StatusNotFound {
		return fmt.Errorf("code card status %q", card.Status)
	}
	tagNames, genreIDs := splitTags(card.Tags)
	genresJSON, err := json.Marshal(genreIDs)
	if err != nil {
		return err
	}
	folded := foldCard(card.Title, card.Circle, tagNames, card.VoiceActors)
	_, err = db.ExecContext(ctx, `
		INSERT INTO code_card (primary_code, status, title, circle, release_date, age_rating, tags_json, genre_ids_json, voice_actors_json,
			rating, rating_count, sales, price, cover_cached, fetched_at, search_title, search_circle, search_tags, search_voices)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(primary_code) DO UPDATE SET
			status = excluded.status, title = excluded.title, circle = excluded.circle,
			release_date = excluded.release_date, age_rating = excluded.age_rating,
			tags_json = excluded.tags_json, genre_ids_json = excluded.genre_ids_json, voice_actors_json = excluded.voice_actors_json,
			rating = excluded.rating, rating_count = excluded.rating_count, sales = excluded.sales,
			price = excluded.price, cover_cached = excluded.cover_cached, fetched_at = excluded.fetched_at,
			search_title = excluded.search_title, search_circle = excluded.search_circle,
			search_tags = excluded.search_tags, search_voices = excluded.search_voices`,
		code, card.Status, strings.TrimSpace(card.Title), strings.TrimSpace(card.Circle), strings.TrimSpace(card.ReleaseDate),
		strings.TrimSpace(card.AgeRating), encodeNames(tagNames), string(genresJSON), encodeNames(card.VoiceActors),
		card.Rating, card.RatingCount, card.Sales, card.Price, card.CoverCached, formatStamp(now),
		folded.title, folded.circle, folded.tags, folded.voices)
	return err
}

// Touch marks a code's card as just fetched without changing what it says,
// such as a card a refresh found no newer answer for. It reports whether the
// code has a card.
func Touch(ctx context.Context, db *sqlutil.DB, code string, now time.Time) (bool, error) {
	result, err := db.ExecContext(ctx, `UPDATE code_card SET fetched_at = ? WHERE primary_code = ?`, formatStamp(now), NormalizeCode(code))
	if err != nil {
		return false, err
	}
	touched, err := result.RowsAffected()
	return touched > 0, err
}

// formatStamp is the form fetched_at is stored in: whole seconds in UTC, so
// stored times compare as text.
func formatStamp(at time.Time) string {
	return at.UTC().Format(time.RFC3339)
}

// foldedCard is a card's search text in the form the library's search index
// keeps a work's (see searchtext.Fold).
type foldedCard struct {
	title, circle, tags, voices string
}

func foldCard(title, circle string, tags, voices []string) foldedCard {
	return foldedCard{
		title: searchtext.Fold(title), circle: searchtext.Fold(circle),
		tags: foldNames(tags), voices: foldNames(voices),
	}
}

// foldNames folds each name and joins them by a newline, which Fold removes
// from every needle, so a needle never matches across two names.
func foldNames(names []string) string {
	folded := make([]string, 0, len(names))
	for _, name := range names {
		if value := searchtext.Fold(name); value != "" {
			folded = append(folded, value)
		}
	}
	return strings.Join(folded, "\n")
}

// foldBatch bounds the cards one FoldPending transaction folds, so the one
// database writer is never held for long.
const foldBatch = 500

// FoldPending folds the search text of every card stored before cards kept
// one, in batches, and returns how many it folded. A card not folded yet is
// one a search cannot match by its text. It also links the tags of a card
// stored before cards kept genre ids to the genres DLsite's learned names say
// they are; a name nothing has taught stays without one. It runs ahead of the
// search index worker, so a panic is an error.
func FoldPending(ctx context.Context, db *sqlutil.DB) (total int, err error) {
	defer panicguard.Recover("fold code card search text", &err)
	var genres map[string]int64
	for {
		folded, err := foldPendingBatch(ctx, db, &genres)
		total += folded
		if err != nil || folded < foldBatch {
			return total, err
		}
	}
}

// foldPendingBatch folds one batch. It reads the learned genre names into
// genres before the first card it folds.
func foldPendingBatch(ctx context.Context, db *sqlutil.DB, genres *map[string]int64) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT primary_code, title, circle, tags_json, voice_actors_json
		FROM code_card WHERE search_title IS NULL ORDER BY primary_code LIMIT ?`, foldBatch)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	type pending struct {
		code   string
		tags   []string
		folded foldedCard
	}
	batch := []pending{}
	for rows.Next() {
		var code, title, circle, tagsJSON, voicesJSON string
		if err := rows.Scan(&code, &title, &circle, &tagsJSON, &voicesJSON); err != nil {
			_ = rows.Close()
			return 0, err
		}
		tags := decodeNames(tagsJSON)
		batch = append(batch, pending{code: code, tags: tags, folded: foldCard(title, circle, tags, decodeNames(voicesJSON))})
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(batch) == 0 {
		return 0, err
	}
	if *genres == nil {
		if *genres, err = metadatatags.GenreIDsByName(ctx, db); err != nil {
			return 0, err
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, card := range batch {
		ids := make([]int64, len(card.tags))
		for index, name := range card.tags {
			ids[index] = (*genres)[metadatatags.GenreNameKey(name)]
		}
		genresJSON, err := json.Marshal(ids)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE code_card SET search_title = ?, search_circle = ?, search_tags = ?, search_voices = ?,
			genre_ids_json = COALESCE(genre_ids_json, ?) WHERE primary_code = ? AND search_title IS NULL`,
			card.folded.title, card.folded.circle, card.folded.tags, card.folded.voices, string(genresJSON), card.code); err != nil {
			return 0, err
		}
	}
	return len(batch), tx.Commit()
}

// Count returns how many cards are stored.
func Count(ctx context.Context, db *sqlutil.DB) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM code_card`).Scan(&count)
	return count, err
}

// Clear deletes every card. It returns how many it deleted and the codes whose
// cover the card fill cached while no work has the code, whose cached cover
// nothing else shows.
func Clear(ctx context.Context, db *sqlutil.DB) (int, []string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `
		SELECT card.primary_code FROM code_card AS card
		WHERE card.cover_cached = 1
			AND NOT EXISTS (SELECT 1 FROM work WHERE UPPER(work.primary_code) = card.primary_code)
		ORDER BY card.primary_code`)
	if err != nil {
		return 0, nil, err
	}
	covers := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			_ = rows.Close()
			return 0, nil, err
		}
		covers = append(covers, code)
	}
	if err := rows.Close(); err != nil {
		return 0, nil, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM code_card`)
	if err != nil {
		return 0, nil, err
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return int(removed), covers, nil
}

func uniqueCodes(codes []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(codes))
	for _, code := range codes {
		code = NormalizeCode(code)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		result = append(result, code)
	}
	return result
}

// splitTags returns the distinct names of tags and, at the same index, the
// genre id of each.
func splitTags(tags []metadatatags.SourceTag) ([]string, []int64) {
	names, ids := []string{}, []int64{}
	seen := map[string]bool{}
	for _, tag := range tags {
		name := strings.TrimSpace(tag.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names, ids = append(names, name), append(ids, tag.GenreID)
	}
	return names, ids
}

// storedTags reads stored tag names with their genre ids. Ids that do not
// pair with the names are ignored.
func storedTags(namesJSON, idsJSON string) []metadatatags.SourceTag {
	names := decodeNames(namesJSON)
	var ids []int64
	if json.Unmarshal([]byte(idsJSON), &ids) != nil || len(ids) != len(names) {
		ids = make([]int64, len(names))
	}
	tags := make([]metadatatags.SourceTag, len(names))
	for index, name := range names {
		tags[index] = metadatatags.SourceTag{ProviderTag: metadatatags.ProviderTag{Name: name}, GenreID: ids[index]}
	}
	return tags
}

func uniqueNames(names []string) []string {
	cleaned := []string{}
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		cleaned = append(cleaned, name)
	}
	return cleaned
}

func encodeNames(names []string) string {
	data, err := json.Marshal(uniqueNames(names))
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeNames(raw string) []string {
	names := []string{}
	if err := json.Unmarshal([]byte(raw), &names); err != nil || names == nil {
		return []string{}
	}
	return names
}

func nullFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	result := value.Float64
	return &result
}

func nullInt(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	result := value.Int64
	return &result
}
