package library

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// VoiceAvailability counts the logical works of a voice actor by where they
// can be played. Playable counts a work once however many places have it.
type VoiceAvailability struct {
	Local    int
	Remote   int
	Cached   int
	Playable int
}

// wholeLibraryVoiceActors is how many voice actors make one pass over every
// file cheaper than looking up the files of each of their works.
const wholeLibraryVoiceActors = 50

// LoadVoiceAvailability counts the credited and catalog works of each voice
// actor. For a few voice actors it reads the files of their works only, so its
// cost follows them and not the library.
func (s *Store) LoadVoiceAvailability(ctx context.Context, personIDs []int64, demo bool) (map[int64]VoiceAvailability, error) {
	creditDemoWhere, catalogDemoWhere := "", ""
	if demo {
		creditDemoWhere = " AND " + contentpolicy.DemoEligibleWorkSQL("work")
		catalogDemoWhere = ` AND EXISTS (
				SELECT 1
				FROM work AS demo_work
				WHERE (demo_work.id = catalog.work_id OR UPPER(demo_work.primary_code) = UPPER(catalog.primary_code))
					AND ` + contentpolicy.DemoEligibleWorkSQL("demo_work") + `
			)`
	}
	personIDs = sqlutil.UniquePositiveInt64s(personIDs)
	placedFrom := `editions
			CROSS JOIN media_item AS item ON item.work_id = editions.work_id
			CROSS JOIN media_file_location AS location ON location.media_item_id = item.id`
	if len(personIDs) >= wholeLibraryVoiceActors {
		placedFrom = `media_file_location AS location
			INNER JOIN media_item AS item ON item.id = location.media_item_id`
	}
	result := map[int64]VoiceAvailability{}
	err := sqlutil.ReadBatches(ctx, s.db, `
		WITH selected AS MATERIALIZED (
			SELECT id FROM person WHERE id IN (%s)
		), work_codes AS MATERIALIZED (
			SELECT work.id AS work_id, UPPER(COALESCE(logical.canonical_code, work.primary_code)) AS logical_code
			FROM work
			LEFT JOIN work_edition AS edition ON edition.work_id = work.id
			LEFT JOIN logical_work AS logical ON logical.id = edition.logical_work_id
		), roots AS MATERIALIZED (
			SELECT credit.person_id, work_codes.logical_code
			FROM selected
			CROSS JOIN work_credit AS credit ON credit.person_id = selected.id AND credit.role = 'voice_actor'
			INNER JOIN work ON work.id = credit.work_id
			INNER JOIN work_codes ON work_codes.work_id = work.id
			WHERE 1 = 1`+creditDemoWhere+`
			UNION
			SELECT catalog.person_id, UPPER(catalog.primary_code)
			FROM selected
			CROSS JOIN voice_catalog_item AS catalog ON catalog.person_id = selected.id
			WHERE 1 = 1`+catalogDemoWhere+`
		), editions AS MATERIALIZED (
			SELECT work_codes.work_id, work_codes.logical_code
			FROM (SELECT DISTINCT logical_code FROM roots) AS root
			INNER JOIN work_codes ON work_codes.logical_code = root.logical_code
		), placed AS MATERIALIZED (
			SELECT DISTINCT item.work_id, location.location_type
			FROM `+placedFrom+`
			WHERE location.availability = 'available'
		), files AS MATERIALIZED (
			SELECT
				editions.logical_code,
				MAX(placed.location_type = 'local') AS has_local,
				MAX(placed.location_type IN ('remote_stream', 'remote_download')) AS has_remote,
				MAX(placed.location_type = 'cache') AS has_cache
			FROM editions
			INNER JOIN placed ON placed.work_id = editions.work_id
			GROUP BY editions.logical_code
		), observed AS MATERIALIZED (
			SELECT DISTINCT editions.logical_code
			FROM editions
			CROSS JOIN work_source_presence AS presence ON presence.work_id = editions.work_id
			INNER JOIN file_source AS source ON source.id = presence.file_source_id
			WHERE presence.presence_type = 'source' AND presence.availability = 'available' AND source.enabled = 1
		), listed AS MATERIALIZED (
			SELECT DISTINCT catalog.person_id, UPPER(catalog.primary_code) AS logical_code
			FROM selected
			CROSS JOIN voice_catalog_item AS catalog ON catalog.person_id = selected.id
			INNER JOIN voice_catalog_source AS catalog_source ON catalog_source.catalog_item_id = catalog.id
			INNER JOIN metadata_provider AS provider ON provider.id = catalog_source.provider_id
			INNER JOIN file_source AS source ON provider.code = 'kikoeru_source_' || source.code
			WHERE catalog_source.availability = 'available' AND source.enabled = 1
		), work_flags AS (
			SELECT
				roots.person_id,
				COALESCE(files.has_local, 0) AS has_local,
				COALESCE(files.has_remote, 0) OR observed.logical_code IS NOT NULL OR listed.logical_code IS NOT NULL AS has_remote,
				COALESCE(files.has_cache, 0) AS has_cache
			FROM roots
			LEFT JOIN files ON files.logical_code = roots.logical_code
			LEFT JOIN observed ON observed.logical_code = roots.logical_code
			LEFT JOIN listed ON listed.person_id = roots.person_id AND listed.logical_code = roots.logical_code
		)
		SELECT person_id, SUM(has_local), SUM(has_remote), SUM(has_cache), SUM(has_local OR has_remote OR has_cache)
		FROM work_flags
		GROUP BY person_id
	`, nil, personIDs, func(rows *sql.Rows) error {
		var personID int64
		var counts VoiceAvailability
		if err := rows.Scan(&personID, &counts.Local, &counts.Remote, &counts.Cached, &counts.Playable); err != nil {
			return err
		}
		result[personID] = counts
		return nil
	})
	return result, err
}
