package library

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

// The reads in this file and in work_cards.go take every work of a page at
// once, so a page runs the same statements however many editions it holds.

// CanonicalWork is the work a code stands for: the canonical edition of the
// family the code belongs to. Known is false when Kikoto holds no such work.
type CanonicalWork struct {
	WorkID int64
	Code   string
	Known  bool
	// ByEdition is true when a stored edition has the code, so its family
	// answered rather than a code alias or the work itself.
	ByEdition bool
	// FamilyID is the logical work of the family, or 0 for a code without one.
	FamilyID int64
}

// LoadCanonicalWorks finds the canonical work of each code: by the edition
// with the code, then by a code alias, then as a work of its own. A family
// without a stored canonical work stands for the work that has its canonical
// code. The result is keyed by the codes as given; text that is not a work
// code resolves to the zero value.
func (s *Store) LoadCanonicalWorks(ctx context.Context, codes []string) (map[string]CanonicalWork, error) {
	type family struct {
		id        int64
		workID    sql.NullInt64
		code      string
		byEdition bool
	}
	families := map[string]family{}
	readFamilies := func(query string, codes []string, byEdition bool) error {
		return sqlutil.ReadBatches(ctx, s.db, query, nil, codes, func(rows *sql.Rows) error {
			var code string
			found := family{byEdition: byEdition}
			if err := rows.Scan(&code, &found.id, &found.workID, &found.code); err != nil {
				return err
			}
			if _, seen := families[code]; !seen {
				found.code = workcode.Normalize(found.code)
				families[code] = found
			}
			return nil
		})
	}
	wanted := make([]string, 0, len(codes))
	for _, code := range codes {
		wanted = append(wanted, workcode.Normalize(code))
	}
	wanted = uniqueUpperStrings(wanted)
	if err := readFamilies(`
		SELECT UPPER(edition.primary_code), logical.id, logical.canonical_work_id, logical.canonical_code
		FROM work_edition AS edition
		INNER JOIN logical_work AS logical ON logical.id = edition.logical_work_id
		WHERE UPPER(edition.primary_code) IN (%s)
		ORDER BY edition.logical_work_id, edition.work_id
	`, wanted, true); err != nil {
		return nil, err
	}
	unresolved := slices.DeleteFunc(slices.Clone(wanted), func(code string) bool {
		_, found := families[code]
		return found
	})
	if err := readFamilies(`
		SELECT UPPER(alias.primary_code), logical.id, logical.canonical_work_id, logical.canonical_code
		FROM work_code_alias AS alias
		INNER JOIN logical_work AS logical ON logical.id = alias.logical_work_id
		WHERE UPPER(alias.primary_code) IN (%s)
		ORDER BY CASE WHEN alias.source_work_id IS NOT NULL THEN 0 ELSE 1 END, alias.id
	`, unresolved, false); err != nil {
		return nil, err
	}
	// A family without a canonical work, and a code without a family, stand
	// for the work that has the code itself.
	byCode := []string{}
	for _, code := range wanted {
		found, ok := families[code]
		if !ok {
			found = family{code: code}
			families[code] = found
		}
		if !found.workID.Valid {
			byCode = append(byCode, found.code)
		}
	}
	workIDs := map[string]int64{}
	if err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT UPPER(primary_code), id FROM work WHERE UPPER(primary_code) IN (%s) ORDER BY id
	`, nil, uniqueUpperStrings(byCode), func(rows *sql.Rows) error {
		var code string
		var id int64
		if err := rows.Scan(&code, &id); err != nil {
			return err
		}
		if _, seen := workIDs[code]; !seen {
			workIDs[code] = id
		}
		return nil
	}); err != nil {
		return nil, err
	}
	result := make(map[string]CanonicalWork, len(codes))
	for _, code := range codes {
		found, ok := families[workcode.Normalize(code)]
		if !ok {
			result[code] = CanonicalWork{}
			continue
		}
		workID, known := found.workID.Int64, found.workID.Valid
		if !known {
			workID, known = workIDs[found.code]
		}
		result[code] = CanonicalWork{WorkID: workID, Code: found.code, Known: known, ByEdition: found.byEdition, FamilyID: found.id}
	}
	return result, nil
}

// LoadDemoEligibleWorks reports, for every work that exists among workIDs,
// whether Demo may show it. The canonical work that LoadCanonicalWorks finds
// for the work's code decides; a work whose family has no stored canonical
// work decides for itself.
func (s *Store) LoadDemoEligibleWorks(ctx context.Context, workIDs []int64) (map[int64]bool, error) {
	workIDs = sqlutil.UniquePositiveInt64s(workIDs)
	codes := make(map[int64]string, len(workIDs))
	if err := sqlutil.ReadBatches(ctx, s.db, `SELECT id, primary_code FROM work WHERE id IN (%s)`, nil, workIDs, func(rows *sql.Rows) error {
		var id int64
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return err
		}
		codes[id] = code
		return nil
	}); err != nil {
		return nil, err
	}
	list := make([]string, 0, len(codes))
	for _, id := range workIDs {
		if code, ok := codes[id]; ok {
			list = append(list, code)
		}
	}
	canonical, err := s.LoadCanonicalWorks(ctx, list)
	if err != nil {
		return nil, err
	}
	judged := make(map[int64]int64, len(codes))
	judges := make([]int64, 0, len(codes))
	for id, code := range codes {
		judged[id] = id
		if ref := canonical[code]; ref.Known && ref.WorkID > 0 {
			judged[id] = ref.WorkID
		}
		judges = append(judges, judged[id])
	}
	eligible := map[int64]bool{}
	if err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT work.id FROM work WHERE work.id IN (%s) AND `+contentpolicy.DemoEligibleWorkSQL("work"),
		nil, sqlutil.UniquePositiveInt64s(judges), func(rows *sql.Rows) error {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			eligible[id] = true
			return nil
		}); err != nil {
		return nil, err
	}
	result := make(map[int64]bool, len(judged))
	for id, judge := range judged {
		result[id] = eligible[judge]
	}
	return result, nil
}

// WorkFamily is every edition Kikoto holds of the work a code names.
type WorkFamily struct {
	WorkIDs []int64
	// Codes are uppercase and include the code itself, held or not.
	Codes []string
}

// LoadWorkFamilies returns the family of each code, keyed by its uppercase
// form. A code Kikoto holds no work for has a family without works.
func (s *Store) LoadWorkFamilies(ctx context.Context, codes []string) (map[string]WorkFamily, error) {
	families := make(map[string]WorkFamily, len(codes))
	wanted := make([]string, 0, len(codes))
	for _, code := range codes {
		code = strings.ToUpper(code)
		if _, seen := families[code]; !seen {
			families[code] = WorkFamily{Codes: []string{code}}
			wanted = append(wanted, code)
		}
	}
	err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT UPPER(current.primary_code), current.id, sibling.work_id, UPPER(sibling.primary_code)
		FROM work AS current
		LEFT JOIN work_edition AS edition ON edition.work_id = current.id
		LEFT JOIN work_edition AS sibling ON sibling.logical_work_id = edition.logical_work_id
		WHERE UPPER(current.primary_code) IN (%s)
	`, nil, wanted, func(rows *sql.Rows) error {
		var code string
		var workID int64
		var siblingID sql.NullInt64
		var siblingCode sql.NullString
		if err := rows.Scan(&code, &workID, &siblingID, &siblingCode); err != nil {
			return err
		}
		family := families[code]
		if !slices.Contains(family.WorkIDs, workID) {
			family.WorkIDs = append(family.WorkIDs, workID)
		}
		if siblingID.Valid && !slices.Contains(family.WorkIDs, siblingID.Int64) {
			family.WorkIDs = append(family.WorkIDs, siblingID.Int64)
		}
		if siblingCode.Valid && !slices.Contains(family.Codes, siblingCode.String) {
			family.Codes = append(family.Codes, siblingCode.String)
		}
		families[code] = family
		return nil
	})
	return families, err
}

// WorkSource is a file source as a work's source tags name it.
type WorkSource struct {
	ID          int64
	Code        string
	DisplayName string
	Priority    int64
	Enabled     bool
}

// SourceMedia counts a family's available files of one location type at one
// source.
type SourceMedia struct {
	WorkSource
	LocationType string
	Count        int
}

// SourcePresence counts a family's works one source gave the same answer for
// under one remote code.
type SourcePresence struct {
	WorkSource
	RemoteCode   string
	Availability string
	Count        int
}

// FamilySources is where a family's editions are available. Media is ordered
// by source id and location type, Presence by source id, availability, and
// remote code.
type FamilySources struct {
	Media    []SourceMedia
	Presence []SourcePresence
}

type familyMediaKey struct {
	sourceID     int64
	locationType string
}

type familyPresenceKey struct {
	sourceID                 int64
	availability, remoteCode string
}

// LoadFamilySources reads the available media and the source presence of every
// family, keyed as families is.
func (s *Store) LoadFamilySources(ctx context.Context, families map[string]WorkFamily) (map[string]FamilySources, error) {
	result := make(map[string]FamilySources, len(families))
	workIDs := []int64{}
	for _, family := range families {
		workIDs = append(workIDs, family.WorkIDs...)
	}
	workIDs = sqlutil.UniquePositiveInt64s(workIDs)
	if len(workIDs) == 0 {
		return result, nil
	}
	media, err := s.loadAvailableMediaCounts(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	presence, err := s.loadSourcePresenceCounts(ctx, workIDs)
	if err != nil {
		return nil, err
	}
	sources, err := s.loadWorkSources(ctx)
	if err != nil {
		return nil, err
	}
	for code, family := range families {
		familyMedia, familyPresence := map[familyMediaKey]int{}, map[familyPresenceKey]int{}
		for _, workID := range family.WorkIDs {
			for key, count := range media[workID] {
				familyMedia[key] += count
			}
			for key, count := range presence[workID] {
				familyPresence[key] += count
			}
		}
		found := FamilySources{}
		for key, count := range familyMedia {
			if source, ok := sources[key.sourceID]; ok {
				found.Media = append(found.Media, SourceMedia{WorkSource: source, LocationType: key.locationType, Count: count})
			}
		}
		for key, count := range familyPresence {
			if source, ok := sources[key.sourceID]; ok {
				found.Presence = append(found.Presence, SourcePresence{
					WorkSource: source, RemoteCode: key.remoteCode, Availability: key.availability, Count: count,
				})
			}
		}
		slices.SortFunc(found.Media, func(left, right SourceMedia) int {
			return cmp.Or(cmp.Compare(left.ID, right.ID), strings.Compare(left.LocationType, right.LocationType))
		})
		slices.SortFunc(found.Presence, func(left, right SourcePresence) int {
			return cmp.Or(
				cmp.Compare(left.ID, right.ID), strings.Compare(left.Availability, right.Availability), strings.Compare(left.RemoteCode, right.RemoteCode),
			)
		})
		result[code] = found
	}
	return result, nil
}

// loadAvailableMediaCounts starts from the works' media items (CROSS JOIN
// fixes the order), so its cost follows the page and not the library.
func (s *Store) loadAvailableMediaCounts(ctx context.Context, workIDs []int64) (map[int64]map[familyMediaKey]int, error) {
	counts := map[int64]map[familyMediaKey]int{}
	err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT item.work_id, location.file_source_id, location.location_type, COUNT(*)
		FROM media_item AS item
		CROSS JOIN media_file_location AS location ON location.media_item_id = item.id
		WHERE item.work_id IN (%s) AND location.availability = 'available'
		GROUP BY item.work_id, location.file_source_id, location.location_type
	`, nil, workIDs, func(rows *sql.Rows) error {
		var workID int64
		var key familyMediaKey
		var count int
		if err := rows.Scan(&workID, &key.sourceID, &key.locationType, &count); err != nil {
			return err
		}
		if counts[workID] == nil {
			counts[workID] = map[familyMediaKey]int{}
		}
		counts[workID][key] = count
		return nil
	})
	return counts, err
}

func (s *Store) loadSourcePresenceCounts(ctx context.Context, workIDs []int64) (map[int64]map[familyPresenceKey]int, error) {
	counts := map[int64]map[familyPresenceKey]int{}
	err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT work_id, file_source_id, availability, remote_code
		FROM work_source_presence
		WHERE work_id IN (%s) AND presence_type = 'source'
	`, nil, workIDs, func(rows *sql.Rows) error {
		var workID int64
		var key familyPresenceKey
		if err := rows.Scan(&workID, &key.sourceID, &key.availability, &key.remoteCode); err != nil {
			return err
		}
		if counts[workID] == nil {
			counts[workID] = map[familyPresenceKey]int{}
		}
		counts[workID][key]++
		return nil
	})
	return counts, err
}

func (s *Store) loadWorkSources(ctx context.Context) (map[int64]WorkSource, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, code, display_name, priority, enabled FROM file_source`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	sources := map[int64]WorkSource{}
	for rows.Next() {
		var source WorkSource
		if err := rows.Scan(&source.ID, &source.Code, &source.DisplayName, &source.Priority, &source.Enabled); err != nil {
			return nil, err
		}
		sources[source.ID] = source
	}
	return sources, rows.Err()
}

// CatalogSource counts the rows a source's catalog lists for one family.
type CatalogSource struct {
	ID          int64
	DisplayName string
	Count       int
}

// LoadCircleCatalogSources returns, for each family, the enabled
// Kikoeru-compatible sources whose catalog lists it under the circle, in
// source id order.
func (s *Store) LoadCircleCatalogSources(ctx context.Context, partyID int64, families map[string]WorkFamily) (map[string][]CatalogSource, error) {
	codes := []string{}
	for _, family := range families {
		codes = append(codes, family.Codes...)
	}
	slices.Sort(codes)
	listed := map[string][]CatalogSource{}
	if err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT UPPER(catalog.primary_code), source.id, source.display_name, COUNT(*)
		FROM party_catalog_item AS catalog
		INNER JOIN metadata_provider AS provider ON provider.id = catalog.provider_id
		INNER JOIN file_source AS source ON provider.code = 'kikoeru_source_' || source.code
		WHERE catalog.owner_party_id = ?
			AND UPPER(catalog.primary_code) IN (%s)
			AND source.source_type IN ('kikoeru_compatible', 'kikoeru_compatible_number178')
			AND source.enabled = 1
		GROUP BY UPPER(catalog.primary_code), source.id, source.display_name
	`, []any{partyID}, slices.Compact(codes), func(rows *sql.Rows) error {
		var code string
		var source CatalogSource
		if err := rows.Scan(&code, &source.ID, &source.DisplayName, &source.Count); err != nil {
			return err
		}
		listed[code] = append(listed[code], source)
		return nil
	}); err != nil {
		return nil, err
	}
	result := make(map[string][]CatalogSource, len(families))
	for key, family := range families {
		merged := []CatalogSource{}
		for _, code := range family.Codes {
			for _, source := range listed[code] {
				index := slices.IndexFunc(merged, func(known CatalogSource) bool { return known.ID == source.ID })
				if index < 0 {
					merged = append(merged, source)
				} else {
					merged[index].Count += source.Count
				}
			}
		}
		slices.SortFunc(merged, func(left, right CatalogSource) int { return cmp.Compare(left.ID, right.ID) })
		result[key] = merged
	}
	return result, nil
}
