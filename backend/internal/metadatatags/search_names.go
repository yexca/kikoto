package metadatatags

import (
	"context"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// SearchNames retains exact-name matching for completion after merged sources
// have been collapsed into their final target. These names are not authored
// target names and do not participate in display-name precedence.
func SearchNames(ctx context.Context, q Querier, targetID int64) ([]Name, error) {
	names, err := SearchNamesMany(ctx, q, []int64{targetID})
	if err != nil {
		return nil, err
	}
	return names[targetID], nil
}

// SearchNamesMany is SearchNames for several targets, keyed by target id, in
// one statement. Every id gets a list, empty when no tag resolves to it.
func SearchNamesMany(ctx context.Context, q Querier, targetIDs []int64) (map[int64][]Name, error) {
	result := make(map[int64][]Name, len(targetIDs))
	for _, id := range targetIDs {
		result[id] = []Name{}
	}
	if len(targetIDs) == 0 {
		return result, nil
	}
	// Materialized so the resolution view is computed once, not once per union
	// arm.
	query, args := sqlutil.Int64InQuery(`WITH members(target_id,source_tag_id) AS MATERIALIZED (
 SELECT resolved_tag_id,source_tag_id FROM metadata_tag_resolution WHERE resolved_tag_id IN (%s)
 ) SELECT members.target_id,'',tag.display_name,'alias' FROM members JOIN tag ON tag.id=members.source_tag_id
 UNION SELECT members.target_id,name.language,name.name,'manual' FROM members JOIN metadata_tag_name AS name ON name.tag_id=members.source_tag_id
 UNION SELECT members.target_id,name.language,name.name,'dlsite' FROM members JOIN metadata_tag AS concept ON concept.tag_id=members.source_tag_id JOIN dlsite_genre_name AS name ON name.genre_id=concept.dlsite_genre_id
 UNION SELECT members.target_id,name.language,name.name,'provider' FROM members JOIN metadata_tag_provider_name AS name ON name.tag_id=members.source_tag_id
 UNION SELECT members.target_id,name.language,name.name,'llm' FROM members JOIN metadata_tag_llm_name AS name ON name.tag_id=members.source_tag_id
 ORDER BY 1,2,3,4`, targetIDs)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var target int64
		var name Name
		if err := rows.Scan(&target, &name.Language, &name.Name, &name.Source); err != nil {
			_ = rows.Close()
			return nil, err
		}
		result[target] = append(result[target], name)
	}
	return result, sqlutil.CloseRows(rows)
}
