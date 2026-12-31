package library

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// PlaybackWork is what the player's information about a work is read from.
type PlaybackWork struct {
	PrimaryCode string
	// CanonicalWorkID and CanonicalCode name the canonical work of the family;
	// they are empty for a work without a stored family.
	CanonicalWorkID int64
	CanonicalCode   string
	// PartyLink is the primary circle as "name|external id", or empty.
	PartyLink string
	// CardSummary and Snapshot are the LatestSnapshotCardColumnsSQL columns of
	// the latest DLsite snapshot.
	CardSummary string
	Snapshot    string
}

// LoadPlaybackWorks reads the works that exist among workIDs.
func (s *Store) LoadPlaybackWorks(ctx context.Context, workIDs []int64) (map[int64]PlaybackWork, error) {
	result := map[int64]PlaybackWork{}
	query, args := sqlutil.UniquePositiveInt64InQuery(`
		SELECT work.id, work.primary_code, canonical.id, COALESCE(canonical.primary_code, ''),
			COALESCE((SELECT display_name || '|' || external_id FROM work_primary_circle WHERE work_id = work.id), ''),
			`+LatestSnapshotCardColumnsSQL("work.id", true)+`
		FROM work
		LEFT JOIN work_edition AS edition ON edition.work_id = work.id
		LEFT JOIN logical_work AS logical ON logical.id = edition.logical_work_id
		LEFT JOIN work AS canonical ON canonical.id = logical.canonical_work_id
		WHERE work.id IN (%s)
	`, workIDs)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var workID int64
		var work PlaybackWork
		var canonicalID sql.NullInt64
		if err := rows.Scan(&workID, &work.PrimaryCode, &canonicalID, &work.CanonicalCode, &work.PartyLink, &work.CardSummary, &work.Snapshot); err != nil {
			return nil, err
		}
		work.CanonicalWorkID = canonicalID.Int64
		result[workID] = work
	}
	return result, rows.Err()
}

// editionMedia is a work's media as the choice of a media edition reads it.
type editionMedia struct {
	workID int64
	// local reports an available local file, available any available file.
	local     bool
	available bool
}

// editionMediaColumnsSQL projects the local and available columns of
// editionMedia for a work id expression.
func editionMediaColumnsSQL(workIDExpression string) string {
	exists := func(condition string) string {
		return `EXISTS (
			SELECT 1
			FROM media_item AS edition_item
			INNER JOIN media_file_location AS edition_location ON edition_location.media_item_id = edition_item.id
			WHERE edition_item.work_id = ` + workIDExpression + condition + `
				AND edition_location.availability = 'available'
		)`
	}
	return exists(" AND edition_location.location_type = 'local'") + ", " + exists("")
}

// LoadMediaWorkIDs returns, for every work that exists among workIDs, the
// edition of its family whose media it plays. A work with available local
// files, and an edition that is not the canonical one, play their own. The
// canonical work otherwise plays the first edition with available local files,
// then its own available files, then the first edition with any.
func (s *Store) LoadMediaWorkIDs(ctx context.Context, workIDs []int64) (map[int64]int64, error) {
	works, borrowing, err := s.loadOwnMedia(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	families, err := s.loadSiblingMedia(ctx, borrowing)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]int64, len(works))
	for workID, own := range works {
		result[workID] = chooseMediaEdition(own, families[workID])
	}
	return result, nil
}

// chooseMediaEdition picks between a canonical work without local files and
// its other editions, which come in family order.
func chooseMediaEdition(own editionMedia, siblings []editionMedia) int64 {
	for _, sibling := range siblings {
		if sibling.local {
			return sibling.workID
		}
	}
	if own.available {
		return own.workID
	}
	for _, sibling := range siblings {
		if sibling.available {
			return sibling.workID
		}
	}
	return own.workID
}

// loadOwnMedia reads the works' own media and lists the canonical works
// without local files, which may play another edition.
func (s *Store) loadOwnMedia(ctx context.Context, workIDs []int64) (map[int64]editionMedia, []int64, error) {
	query, args := sqlutil.UniquePositiveInt64InQuery(`
		SELECT work.id, COALESCE(edition.is_canonical, 0), `+editionMediaColumnsSQL("work.id")+`
		FROM work
		LEFT JOIN work_edition AS edition ON edition.work_id = work.id
		WHERE work.id IN (%s)
	`, workIDs)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	works, borrowing := map[int64]editionMedia{}, []int64{}
	for rows.Next() {
		var media editionMedia
		var canonical bool
		if err := rows.Scan(&media.workID, &canonical, &media.local, &media.available); err != nil {
			return nil, nil, err
		}
		works[media.workID] = media
		if canonical && !media.local {
			borrowing = append(borrowing, media.workID)
		}
	}
	return works, borrowing, rows.Err()
}

// loadSiblingMedia reads the other editions of each work's family, the
// canonical edition first and then by code.
func (s *Store) loadSiblingMedia(ctx context.Context, workIDs []int64) (map[int64][]editionMedia, error) {
	families := map[int64][]editionMedia{}
	if len(workIDs) == 0 {
		return families, nil
	}
	query, args := sqlutil.UniquePositiveInt64InQuery(`
		SELECT current.work_id, edition.work_id, `+editionMediaColumnsSQL("edition.work_id")+`
		FROM work_edition AS current
		INNER JOIN work_edition AS edition ON edition.logical_work_id = current.logical_work_id
		WHERE current.work_id IN (%s) AND edition.work_id <> current.work_id
		ORDER BY current.work_id, edition.is_canonical DESC, edition.primary_code ASC
	`, workIDs)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var workID int64
		var media editionMedia
		if err := rows.Scan(&workID, &media.workID, &media.local, &media.available); err != nil {
			return nil, err
		}
		families[workID] = append(families[workID], media)
	}
	return families, rows.Err()
}

// WorksWithLocalFolder reports which works have an available local folder,
// their own or another edition's.
func (s *Store) WorksWithLocalFolder(ctx context.Context, workIDs []int64) (map[int64]bool, error) {
	return s.loadWorkFlags(ctx, `SELECT work.id, `+LocalPresencePredicateSQL()+` FROM work WHERE work.id IN (%s)`, workIDs)
}

// demoSubjectSQL is the canonical work a stored family or code alias names,
// by its id or else by its code.
const demoSubjectSQL = `COALESCE(logical.canonical_work_id, (
				SELECT named.id FROM work AS named WHERE UPPER(named.primary_code) = UPPER(logical.canonical_code)
			))`

// LoadDemoEligibility reports, for every work that exists among workIDs,
// whether Demo may show it. The canonical work of its family decides, found
// through the work's edition or, without one, through a code alias; a work
// whose family names no stored canonical work decides for itself.
func (s *Store) LoadDemoEligibility(ctx context.Context, workIDs []int64) (map[int64]bool, error) {
	return s.loadWorkFlags(ctx, `
		SELECT requested.id, EXISTS (
			SELECT 1 FROM work AS subject
			WHERE subject.id = COALESCE(CASE
				WHEN EXISTS (SELECT 1 FROM work_edition WHERE work_id = requested.id) THEN (
					SELECT `+demoSubjectSQL+`
					FROM work_edition AS edition
					INNER JOIN logical_work AS logical ON logical.id = edition.logical_work_id
					WHERE edition.work_id = requested.id
				)
				ELSE (
					SELECT `+demoSubjectSQL+`
					FROM work_code_alias AS alias
					INNER JOIN logical_work AS logical ON logical.id = alias.logical_work_id
					WHERE UPPER(alias.primary_code) = UPPER(requested.primary_code)
					ORDER BY CASE WHEN alias.source_work_id IS NOT NULL THEN 0 ELSE 1 END, alias.id
					LIMIT 1
				)
			END, requested.id)
			AND `+contentpolicy.DemoEligibleWorkSQL("subject")+`
		)
		FROM work AS requested
		WHERE requested.id IN (%s)
	`, workIDs)
}

// loadWorkFlags reads one boolean per existing work from a query that selects
// the work id and the flag.
func (s *Store) loadWorkFlags(ctx context.Context, format string, workIDs []int64) (map[int64]bool, error) {
	flags := map[int64]bool{}
	query, args := sqlutil.UniquePositiveInt64InQuery(format, workIDs)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var workID int64
		var flag bool
		if err := rows.Scan(&workID, &flag); err != nil {
			return nil, err
		}
		flags[workID] = flag
	}
	return flags, rows.Err()
}
