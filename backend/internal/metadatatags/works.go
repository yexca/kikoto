package metadatatags

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// The functions in this file answer for many works at once what Presentation,
// Read, and Projected answer for one, in a number of statements that does not
// follow the number of works.

// EditionTags asks for the tags of WorkID from the genres of SourceID, or from
// the provider names Legacy when that edition has no genres.
type EditionTags struct {
	WorkID   int64
	SourceID int64
	Legacy   []string
}

// PresentEditions is Presentation for many editions. The result has one entry
// per edition.
func PresentEditions(ctx context.Context, q Querier, editions []EditionTags, priorities []string) ([][]string, error) {
	sourceIDs, workIDs := make([]int64, 0, len(editions)), make([]int64, 0, len(editions))
	for _, edition := range editions {
		sourceIDs, workIDs = append(sourceIDs, edition.SourceID), append(workIDs, edition.WorkID)
	}
	genres, err := loadGenreConcepts(ctx, q, sourceIDs)
	if err != nil {
		return nil, err
	}
	overrides, err := loadOverrides(ctx, q, workIDs)
	if err != nil {
		return nil, err
	}
	legacyNames := []string{}
	for _, edition := range editions {
		if _, hasGenres := genres[edition.SourceID]; !hasGenres {
			for _, name := range edition.Legacy {
				legacyNames = append(legacyNames, strings.TrimSpace(name))
			}
		}
	}
	legacy, err := legacyConceptIDs(ctx, q, legacyNames)
	if err != nil {
		return nil, err
	}
	base, unknown := make([][]int64, len(editions)), make([][]string, len(editions))
	conceptIDs := []int64{}
	for index, edition := range editions {
		concepts, hasGenres := genres[edition.SourceID]
		if !hasGenres {
			for _, name := range edition.Legacy {
				if name = strings.TrimSpace(name); name == "" {
					continue
				}
				if id, ok := legacy[name]; ok {
					concepts = append(concepts, id)
				} else {
					unknown[index] = append(unknown[index], name)
				}
			}
		}
		base[index] = concepts
		conceptIDs = append(conceptIDs, concepts...)
		for _, override := range overrides[edition.WorkID] {
			conceptIDs = append(conceptIDs, override.TagID)
		}
	}
	concepts, err := loadConcepts(ctx, q, conceptIDs)
	if err != nil {
		return nil, err
	}
	effective := make([][]EffectiveTag, len(editions))
	shown := []int64{}
	for index, edition := range editions {
		if effective[index], err = concepts.effective(base[index], overrides[edition.WorkID]); err != nil {
			return nil, err
		}
		for _, tag := range effective[index] {
			shown = append(shown, tag.ID)
		}
	}
	names := map[int64]string{}
	if priorities != nil {
		if names, err = LocalizedNames(ctx, q, sqlutil.UniquePositiveInt64s(shown), priorities); err != nil {
			return nil, err
		}
	}
	result := make([][]string, len(editions))
	for index := range editions {
		result[index] = make([]string, 0, len(effective[index])+len(unknown[index]))
		for _, tag := range effective[index] {
			name := tag.DisplayName
			if localized, ok := names[tag.ID]; ok {
				name = localized
			}
			result[index] = append(result[index], name)
		}
		result[index] = append(result[index], unknown[index]...)
	}
	return result, nil
}

// LinkedNames returns the names of the tags linked to each work, in the order
// Read and Localize give them. Nil priorities keep the stored names.
func LinkedNames(ctx context.Context, q Querier, workIDs []int64, priorities []string) (map[int64][]string, error) {
	linked := map[int64][]EffectiveTag{}
	ids := []int64{}
	if err := sqlutil.ReadBatches(ctx, q, `SELECT relation.work_id,tag.id,tag.display_name FROM work_tag AS relation INNER JOIN tag ON tag.id=relation.tag_id
 WHERE relation.work_id IN (%s) AND tag.namespace IN ('dlsite','metadata')
 GROUP BY relation.work_id,tag.id ORDER BY relation.work_id,LOWER(tag.display_name),tag.id`, nil, sqlutil.UniquePositiveInt64s(workIDs), func(rows *sql.Rows) error {
		var workID int64
		var tag EffectiveTag
		if err := rows.Scan(&workID, &tag.ID, &tag.DisplayName); err != nil {
			return err
		}
		linked[workID] = append(linked[workID], tag)
		ids = append(ids, tag.ID)
		return nil
	}); err != nil {
		return nil, err
	}
	names := map[int64]string{}
	if priorities != nil {
		var err error
		if names, err = LocalizedNames(ctx, q, sqlutil.UniquePositiveInt64s(ids), priorities); err != nil {
			return nil, err
		}
	}
	result := make(map[int64][]string, len(linked))
	for workID, tags := range linked {
		if priorities != nil {
			tags = localized(tags, names)
		}
		for _, tag := range tags {
			result[workID] = append(result[workID], tag.DisplayName)
		}
	}
	return result, nil
}

// ProjectedWorks is Projected for many works.
func ProjectedWorks(ctx context.Context, q Querier, workIDs []int64) (map[int64]bool, error) {
	result := map[int64]bool{}
	err := sqlutil.ReadBatches(ctx, q, "SELECT work_id FROM work_metadata_tag_projection WHERE work_id IN (%s)", nil, sqlutil.UniquePositiveInt64s(workIDs), func(rows *sql.Rows) error {
		var workID int64
		if err := rows.Scan(&workID); err != nil {
			return err
		}
		result[workID] = true
		return nil
	})
	return result, err
}

// loadGenreConcepts returns the concepts of each edition's genres. An edition
// with genres that no concept stands for yet has an empty entry, and one
// without genres has none.
func loadGenreConcepts(ctx context.Context, q Querier, sourceIDs []int64) (map[int64][]int64, error) {
	result := map[int64][]int64{}
	err := sqlutil.ReadBatches(ctx, q, `SELECT genre.work_id,concept.tag_id FROM work_dlsite_genre AS genre
 LEFT JOIN metadata_tag AS concept ON concept.dlsite_genre_id=genre.genre_id
 WHERE genre.work_id IN (%s) ORDER BY genre.work_id,concept.tag_id`, nil, sqlutil.UniquePositiveInt64s(sourceIDs), func(rows *sql.Rows) error {
		var workID int64
		var concept sql.NullInt64
		if err := rows.Scan(&workID, &concept); err != nil {
			return err
		}
		concepts := result[workID]
		if concepts == nil {
			concepts = []int64{}
		}
		if concept.Valid {
			concepts = append(concepts, concept.Int64)
		}
		result[workID] = concepts
		return nil
	})
	return result, err
}

func loadOverrides(ctx context.Context, q Querier, workIDs []int64) (map[int64][]Override, error) {
	result := map[int64][]Override{}
	err := sqlutil.ReadBatches(ctx, q, "SELECT work_id,tag_id,action FROM work_tag_override WHERE work_id IN (%s) ORDER BY work_id,tag_id", nil, sqlutil.UniquePositiveInt64s(workIDs), func(rows *sql.Rows) error {
		var workID int64
		var override Override
		if err := rows.Scan(&workID, &override.TagID, &override.Action); err != nil {
			return err
		}
		result[workID] = append(result[workID], override)
		return nil
	})
	return result, err
}

// legacyConceptIDs is legacyConceptID for many trimmed names. A name without a
// concept is absent from the result.
func legacyConceptIDs(ctx context.Context, q Querier, names []string) (map[string]int64, error) {
	result := map[string]int64{}
	names = slices.Clone(names)
	slices.Sort(names)
	names = slices.DeleteFunc(slices.Compact(names), func(name string) bool { return name == "" })
	for batch := range slices.Chunk(names, 5000) {
		args := make([]any, len(batch))
		for index, name := range batch {
			args[index] = name
		}
		rows, err := q.QueryContext(ctx, `WITH wanted(name) AS (VALUES `+strings.TrimSuffix(strings.Repeat("(?),", len(batch)), ",")+`),
 dictionary(name,tag_id) AS MATERIALIZED (
  SELECT LOWER(TRIM(name.name)),MIN(concept.tag_id) FROM metadata_tag AS concept
  INNER JOIN dlsite_genre_name AS name ON name.genre_id=concept.dlsite_genre_id GROUP BY 1
 ) SELECT wanted.name,dictionary.tag_id FROM wanted INNER JOIN dictionary ON dictionary.name=LOWER(wanted.name)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name string
			var id int64
			if err := rows.Scan(&name, &id); err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[name] = id
		}
		if err := sqlutil.CloseRows(rows); err != nil {
			return nil, err
		}
	}
	keys, named := []string{}, map[string][]string{}
	for _, name := range names {
		if _, found := result[name]; found {
			continue
		}
		hash := sha256.Sum256([]byte(strings.ToLower(name)))
		key := "dlsite-name:" + hex.EncodeToString(hash[:])
		if named[key] == nil {
			keys = append(keys, key)
		}
		named[key] = append(named[key], name)
	}
	err := sqlutil.ReadBatches(ctx, q, "SELECT normalized_name,id FROM tag WHERE namespace='metadata' AND normalized_name IN (%s) ORDER BY normalized_name,language DESC", nil, keys, func(rows *sql.Rows) error {
		var key string
		var id int64
		if err := rows.Scan(&key, &id); err != nil {
			return err
		}
		for _, name := range named[key] {
			result[name] = id
		}
		return nil
	})
	return result, err
}

// conceptSet holds concepts with everything they merge into.
type conceptSet map[int64]storedConcept

type storedConcept struct {
	name       string
	mergedInto sql.NullInt64
	hidden     bool
}

// loadConcepts reads the concepts and follows their merges, one statement for
// each step of the longest merge chain.
func loadConcepts(ctx context.Context, q Querier, ids []int64) (conceptSet, error) {
	concepts := conceptSet{}
	for ids = sqlutil.UniquePositiveInt64s(ids); len(ids) > 0; {
		targets := []int64{}
		if err := sqlutil.ReadBatches(ctx, q, `SELECT tag.id,tag.display_name,concept.merged_into_tag_id,concept.hidden
 FROM metadata_tag AS concept INNER JOIN tag ON tag.id=concept.tag_id WHERE tag.id IN (%s)`, nil, ids, func(rows *sql.Rows) error {
			var id int64
			var concept storedConcept
			if err := rows.Scan(&id, &concept.name, &concept.mergedInto, &concept.hidden); err != nil {
				return err
			}
			concepts[id] = concept
			targets = append(targets, concept.mergedInto.Int64)
			return nil
		}); err != nil {
			return nil, err
		}
		ids = slices.DeleteFunc(sqlutil.UniquePositiveInt64s(targets), func(id int64) bool {
			_, loaded := concepts[id]
			return loaded
		})
	}
	return concepts, nil
}

// resolve is the package's resolve over loaded concepts.
func (concepts conceptSet) resolve(id int64) (EffectiveTag, bool, error) {
	seen := map[int64]bool{}
	for id > 0 {
		if seen[id] {
			return EffectiveTag{}, false, fmt.Errorf("metadata tag merge cycle")
		}
		seen[id] = true
		concept, ok := concepts[id]
		if !ok {
			return EffectiveTag{}, false, sql.ErrNoRows
		}
		if !concept.mergedInto.Valid {
			return EffectiveTag{ID: id, DisplayName: concept.name}, concept.hidden, nil
		}
		id = concept.mergedInto.Int64
	}
	return EffectiveTag{}, false, ErrInvalid
}

// effective is Effective over loaded concepts: a removal wins over a genre or
// an addition even when they reach the same concept only through a merge.
func (concepts conceptSet) effective(base []int64, overrides []Override) ([]EffectiveTag, error) {
	tags := map[int64]EffectiveTag{}
	for _, id := range base {
		tag, hidden, err := concepts.resolve(id)
		if err != nil {
			return nil, err
		}
		if !hidden {
			tag.Source = "dlsite"
			tags[tag.ID] = tag
		}
	}
	removed := []int64{}
	for _, override := range overrides {
		tag, hidden, err := concepts.resolve(override.TagID)
		if err != nil {
			return nil, err
		}
		if override.Action == "remove" {
			removed = append(removed, tag.ID)
		} else if _, exists := tags[tag.ID]; !exists && !hidden {
			tag.Source = "manual"
			tags[tag.ID] = tag
		}
	}
	for _, id := range removed {
		delete(tags, id)
	}
	result := make([]EffectiveTag, 0, len(tags))
	for _, tag := range tags {
		result = append(result, tag)
	}
	slices.SortFunc(result, func(left, right EffectiveTag) int {
		return cmp.Or(strings.Compare(left.DisplayName, right.DisplayName), cmp.Compare(left.ID, right.ID))
	})
	return result, nil
}

// localized is Localize over loaded names.
func localized(tags []EffectiveTag, names map[int64]string) []EffectiveTag {
	result := slices.Clone(tags)
	for index := range result {
		if name, ok := names[result[index].ID]; ok {
			result[index].DisplayName = name
		}
	}
	slices.SortStableFunc(result, func(left, right EffectiveTag) int {
		return cmp.Or(strings.Compare(strings.ToLower(left.DisplayName), strings.ToLower(right.DisplayName)), cmp.Compare(left.ID, right.ID))
	})
	return result
}
