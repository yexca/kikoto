// Package codecard keeps what a card shows for a catalog code that no work
// describes, such as a work folder an OpenList source lists. A card never
// creates a work and is not a metadata snapshot: metadata sync ignores it,
// and an administrator may delete every card at any time.
package codecard

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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
	Tags        []string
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
			SELECT primary_code, status, title, circle, release_date, age_rating, tags_json, voice_actors_json,
				rating, rating_count, sales, price, cover_cached
			FROM code_card WHERE primary_code IN (%s)`, chunk)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var card Card
			var tagsJSON, voicesJSON string
			var rating sql.NullFloat64
			var ratingCount, sales, price sql.NullInt64
			if err := rows.Scan(&card.Code, &card.Status, &card.Title, &card.Circle, &card.ReleaseDate, &card.AgeRating,
				&tagsJSON, &voicesJSON, &rating, &ratingCount, &sales, &price, &card.CoverCached); err != nil {
				_ = rows.Close()
				return nil, err
			}
			card.Tags = decodeNames(tagsJSON)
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

// Save stores a card, replacing the code's earlier one.
func Save(ctx context.Context, db *sqlutil.DB, card Card, now time.Time) error {
	code := NormalizeCode(card.Code)
	if code == "" {
		return fmt.Errorf("code card without a code")
	}
	if card.Status != StatusFound && card.Status != StatusNotFound {
		return fmt.Errorf("code card status %q", card.Status)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO code_card (primary_code, status, title, circle, release_date, age_rating, tags_json, voice_actors_json,
			rating, rating_count, sales, price, cover_cached, fetched_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(primary_code) DO UPDATE SET
			status = excluded.status, title = excluded.title, circle = excluded.circle,
			release_date = excluded.release_date, age_rating = excluded.age_rating,
			tags_json = excluded.tags_json, voice_actors_json = excluded.voice_actors_json,
			rating = excluded.rating, rating_count = excluded.rating_count, sales = excluded.sales,
			price = excluded.price, cover_cached = excluded.cover_cached, fetched_at = excluded.fetched_at`,
		code, card.Status, strings.TrimSpace(card.Title), strings.TrimSpace(card.Circle), strings.TrimSpace(card.ReleaseDate),
		strings.TrimSpace(card.AgeRating), encodeNames(card.Tags), encodeNames(card.VoiceActors),
		card.Rating, card.RatingCount, card.Sales, card.Price, card.CoverCached, now.UTC().Format(time.RFC3339))
	return err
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

func encodeNames(names []string) string {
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
	data, err := json.Marshal(cleaned)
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
