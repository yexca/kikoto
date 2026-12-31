// Package worksource reads, for several works in one statement each, what the
// database records about them on file sources: the canonical work behind an
// edition code, a source's recorded answer about a code, and the works' files
// and presences that are available.
package worksource

import (
	"context"
	"database/sql"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Querier is satisfied by *sql.DB, *sql.Tx, *sql.Conn, and *sqlutil.DB.
type Querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// CanonicalWork is the canonical work of a logical work.
type CanonicalWork struct {
	WorkID int64
	Code   string
}

// CanonicalByEdition returns, by requested code, the canonical work of the
// logical work whose edition carries that code, compared without case. A code
// no edition carries, or whose logical work has no canonical work row, is
// absent.
func CanonicalByEdition(ctx context.Context, q Querier, codes []string) (map[string]CanonicalWork, error) {
	result := map[string]CanonicalWork{}
	if len(codes) == 0 {
		return result, nil
	}
	args := make([]any, len(codes))
	for index, code := range codes {
		args[index] = code
	}
	// The join order keeps the edition lookup on its UPPER(primary_code) index.
	rows, err := q.QueryContext(ctx, `WITH requested(code) AS (VALUES `+strings.TrimSuffix(strings.Repeat("(?),", len(codes)), ",")+`)
		SELECT requested.code, logical.canonical_work_id, logical.canonical_code
		FROM requested
		CROSS JOIN work_edition AS edition ON UPPER(edition.primary_code) = UPPER(requested.code)
		INNER JOIN logical_work AS logical ON logical.id = edition.logical_work_id
	`, args...)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for rows.Next() {
		var requested, canonicalCode string
		var workID sql.NullInt64
		if err := rows.Scan(&requested, &workID, &canonicalCode); err != nil {
			_ = rows.Close()
			return nil, err
		}
		// The first edition row of a code decides, as a single-row lookup does.
		if seen[requested] {
			continue
		}
		seen[requested] = true
		if workID.Valid {
			result[requested] = CanonicalWork{WorkID: workID.Int64, Code: canonicalCode}
		}
	}
	return result, sqlutil.CloseRows(rows)
}

// CodeSource names one source's presence of the work with a primary code.
type CodeSource struct {
	Code     string
	SourceID int64
}

// Presence is a stored presence row.
type Presence struct {
	Availability string
	RemoteID     string
	RemoteCode   string
	RawJSON      string
}

// RecordedPresences returns every source's presence of presenceType for the
// works whose primary code is exactly one of codes.
func RecordedPresences(ctx context.Context, q Querier, codes []string, presenceType string) (map[CodeSource]Presence, error) {
	result := map[CodeSource]Presence{}
	if len(codes) == 0 {
		return result, nil
	}
	query, args := sqlutil.StringInQuery(`
		SELECT work.primary_code, presence.file_source_id, presence.availability,
			presence.remote_id, presence.remote_code, presence.raw_json
		FROM work
		INNER JOIN work_source_presence AS presence ON presence.work_id = work.id
		WHERE work.primary_code IN (%s) AND presence.presence_type = ?
	`, codes)
	rows, err := q.QueryContext(ctx, query, append(args, presenceType)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key CodeSource
		var availability, remoteID, remoteCode, rawJSON sql.NullString
		if err := rows.Scan(&key.Code, &key.SourceID, &availability, &remoteID, &remoteCode, &rawJSON); err != nil {
			_ = rows.Close()
			return nil, err
		}
		result[key] = Presence{Availability: availability.String, RemoteID: remoteID.String, RemoteCode: remoteCode.String, RawJSON: rawJSON.String}
	}
	return result, sqlutil.CloseRows(rows)
}

// AnySource makes HasFile and HasPresence accept every source.
const AnySource int64 = 0

// Holdings is which of some works have an available file or presence, on which
// source and of which type.
type Holdings struct {
	files     map[holding]bool
	presences map[holding]bool
}

type holding struct {
	workID   int64
	sourceID int64
	kind     string
}

// HasFile reports whether a work has an available media file location of
// locationType on the source.
func (holdings Holdings) HasFile(workID, sourceID int64, locationType string) bool {
	return holdings.files[holding{workID, sourceID, locationType}]
}

// HasPresence reports whether a work has an available presence of presenceType
// on the source.
func (holdings Holdings) HasPresence(workID, sourceID int64, presenceType string) bool {
	return holdings.presences[holding{workID, sourceID, presenceType}]
}

// LoadHoldings reads what is available of the works.
func LoadHoldings(ctx context.Context, q Querier, workIDs []int64) (Holdings, error) {
	holdings := Holdings{files: map[holding]bool{}, presences: map[holding]bool{}}
	if len(workIDs) == 0 {
		return holdings, nil
	}
	// The join order reads only these works' items, however many locations of
	// a type the library holds.
	query, args := sqlutil.Int64InQuery(`
		SELECT DISTINCT item.work_id, location.file_source_id, location.location_type
		FROM media_item AS item
		CROSS JOIN media_file_location AS location ON location.media_item_id = item.id
		WHERE item.work_id IN (%s) AND location.availability = 'available'
	`, workIDs)
	if err := addHoldings(ctx, q, holdings.files, query, args); err != nil {
		return Holdings{}, err
	}
	query, args = sqlutil.Int64InQuery(`
		SELECT work_id, file_source_id, presence_type
		FROM work_source_presence
		WHERE work_id IN (%s) AND availability = 'available'
	`, workIDs)
	if err := addHoldings(ctx, q, holdings.presences, query, args); err != nil {
		return Holdings{}, err
	}
	return holdings, nil
}

// addHoldings records each row of query under its source and under AnySource.
func addHoldings(ctx context.Context, q Querier, into map[holding]bool, query string, args []any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var item holding
		if err := rows.Scan(&item.workID, &item.sourceID, &item.kind); err != nil {
			_ = rows.Close()
			return err
		}
		into[item] = true
		item.sourceID = AnySource
		into[item] = true
	}
	return sqlutil.CloseRows(rows)
}
