package metadatatags

import (
	"context"
	"slices"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// SourceTag is a tag of a work the library does not link to its shared tags:
// what its provider called it and, from DLsite, its genre id, 0 when unknown.
type SourceTag struct {
	ProviderTag
	GenreID int64
}

// ResolveSourceTags returns each tag as a library work with the tag shows it:
// the shared concept with its genre id, for a tag without one the concept
// ProviderConceptsTx would reuse for its names, named by the priorities. A tag
// no concept stands for has ID 0 and is named by its own names, "" without
// any. It only reads. The result has one entry per tag.
func ResolveSourceTags(ctx context.Context, q Querier, tags []SourceTag, priorities []string) ([]EffectiveTag, error) {
	concepts, err := sourceTagConcepts(ctx, q, tags)
	if err != nil {
		return nil, err
	}
	names, err := LocalizedNames(ctx, q, sqlutil.UniquePositiveInt64s(concepts), priorities)
	if err != nil {
		return nil, err
	}
	result := make([]EffectiveTag, len(tags))
	for index, tag := range tags {
		result[index] = EffectiveTag{ID: concepts[index], DisplayName: names[concepts[index]]}
		if result[index].DisplayName == "" {
			result[index].DisplayName = tag.displayName(priorities)
		}
	}
	return result, nil
}

// displayName is the name the priorities select among the tag's own.
func (tag ProviderTag) displayName(priorities []string) string {
	names := []Name{}
	for _, language := range []string{"", "ja-jp", "zh-cn", "zh-tw", "en-us", "ko-kr"} {
		if name := strings.TrimSpace(tag.Names[language]); name != "" {
			names = append(names, Name{Language: language, Name: name, Source: "provider"})
		}
	}
	return displayName(names, priorities, strings.TrimSpace(tag.Name))
}

// sourceTagConcepts returns the concept each tag resolves to after merges, 0
// for a tag no concept stands for.
func sourceTagConcepts(ctx context.Context, q Querier, tags []SourceTag) ([]int64, error) {
	genres, candidates := []int64{}, []string{}
	for _, tag := range tags {
		if tag.GenreID > 0 {
			genres = append(genres, tag.GenreID)
		} else {
			candidates = append(candidates, providerTagCandidates(tag.ProviderTag)...)
		}
	}
	byGenre, err := resolvedConcepts(ctx, q, `SELECT concept.dlsite_genre_id,resolution.resolved_tag_id FROM metadata_tag AS concept
 INNER JOIN metadata_tag_resolution AS resolution ON resolution.source_tag_id=concept.tag_id WHERE concept.dlsite_genre_id IN (%s)`, genres)
	if err != nil {
		return nil, err
	}
	byName, err := FindByNames(ctx, q, candidates)
	if err != nil {
		return nil, err
	}
	named := make([]int64, 0, len(byName))
	for _, id := range byName {
		named = append(named, id)
	}
	resolved, err := resolvedConcepts(ctx, q, `SELECT source_tag_id,resolved_tag_id FROM metadata_tag_resolution WHERE source_tag_id IN (%s)`, named)
	if err != nil {
		return nil, err
	}
	result := make([]int64, len(tags))
	for index, tag := range tags {
		if tag.GenreID > 0 {
			result[index] = byGenre[tag.GenreID]
			continue
		}
		for _, name := range providerTagCandidates(tag.ProviderTag) {
			if id, ok := byName[name]; ok {
				result[index] = resolved[id]
				break
			}
		}
	}
	return result, nil
}

// resolvedConcepts reads a query's (id, concept id) rows for ids, which its
// one %s placeholder lists.
func resolvedConcepts(ctx context.Context, q Querier, query string, ids []int64) (map[int64]int64, error) {
	result := map[int64]int64{}
	ids = sqlutil.UniquePositiveInt64s(ids)
	for start := 0; start < len(ids); start += 300 {
		statement, args := sqlutil.Int64InQuery(query, ids[start:min(start+300, len(ids))])
		rows, err := q.QueryContext(ctx, statement, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, concept int64
			if err := rows.Scan(&id, &concept); err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[id] = concept
		}
		if err := sqlutil.CloseRows(rows); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// SearchableTag is what a search finds one shared tag, with every concept
// merged into it, by, and which source tags ResolveSourceTags resolves to it.
type SearchableTag struct {
	// Names are its names in all languages, as library search matches them.
	Names []string
	// GenreIDs are those of the source tags it stands for, and SourceNames the
	// names, compared without case, of those that have no genre id.
	GenreIDs    []int64
	SourceNames []string
}

// SearchableTags returns every shared tag, and every DLsite genre with a
// learned name that no shared tag stands for yet.
func SearchableTags(ctx context.Context, q Querier) ([]SearchableTag, error) {
	rows, err := q.QueryContext(ctx, `WITH concept(tag_id,resolved_id,genre_id) AS MATERIALIZED (
 SELECT concept.tag_id,resolution.resolved_tag_id,COALESCE(concept.dlsite_genre_id,0) FROM metadata_tag AS concept
 INNER JOIN metadata_tag_resolution AS resolution ON resolution.source_tag_id=concept.tag_id
 ) SELECT 0 AS unlinked,concept.tag_id,concept.resolved_id,concept.genre_id,tag.display_name FROM concept INNER JOIN tag ON tag.id=concept.tag_id
 UNION SELECT 0,concept.tag_id,concept.resolved_id,concept.genre_id,name.name FROM concept INNER JOIN metadata_tag_name AS name ON name.tag_id=concept.tag_id
 UNION SELECT 0,concept.tag_id,concept.resolved_id,concept.genre_id,name.name FROM concept INNER JOIN metadata_tag_provider_name AS name ON name.tag_id=concept.tag_id
 UNION SELECT 0,concept.tag_id,concept.resolved_id,concept.genre_id,name.name FROM concept INNER JOIN metadata_tag_llm_name AS name ON name.tag_id=concept.tag_id
 UNION SELECT 0,concept.tag_id,concept.resolved_id,concept.genre_id,name.name FROM concept INNER JOIN dlsite_genre_name AS name ON name.genre_id=concept.genre_id
 UNION SELECT 1,name.genre_id,name.genre_id,name.genre_id,name.name FROM dlsite_genre_name AS name
  WHERE NOT EXISTS(SELECT 1 FROM metadata_tag AS concept WHERE concept.dlsite_genre_id=name.genre_id)
 ORDER BY 1,2,5`)
	if err != nil {
		return nil, err
	}
	type key struct {
		unlinked bool
		id       int64
	}
	index := map[key]int{}
	// A name several concepts share means the lowest one, as in FindByNames.
	owners := map[string]int{}
	result := []SearchableTag{}
	for rows.Next() {
		var tag key
		var member, genre int64
		var name string
		if err := rows.Scan(&tag.unlinked, &member, &tag.id, &genre, &name); err != nil {
			_ = rows.Close()
			return nil, err
		}
		at, ok := index[tag]
		if !ok {
			at = len(result)
			index[tag], result = at, append(result, SearchableTag{})
		}
		if genre > 0 && !slices.Contains(result[at].GenreIDs, genre) {
			result[at].GenreIDs = append(result[at].GenreIDs, genre)
		}
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		result[at].Names = append(result[at].Names, name)
		if owner, ok := owners[GenreNameKey(name)]; !ok || owner == at {
			owners[GenreNameKey(name)] = at
			result[at].SourceNames = append(result[at].SourceNames, name)
		}
	}
	return result, sqlutil.CloseRows(rows)
}

// GenreNameKey is the form GenreIDsByName keys names by.
func GenreNameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// GenreIDsByName returns the DLsite genre id of every learned genre name, by
// GenreNameKey. A name two genres share belongs to the one it names in
// Japanese, then to the lower id.
func GenreIDsByName(ctx context.Context, q Querier) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT genre_id,name FROM dlsite_genre_name ORDER BY language='ja-jp' DESC,genre_id`)
	if err != nil {
		return nil, err
	}
	result := map[string]int64{}
	for rows.Next() {
		var genre int64
		var name string
		if err := rows.Scan(&genre, &name); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if _, ok := result[GenreNameKey(name)]; !ok {
			result[GenreNameKey(name)] = genre
		}
	}
	return result, sqlutil.CloseRows(rows)
}
