-- Search folds the traditional, simplified, and Japanese forms of a Han
-- character to one form, so stored search text is folded again: every work is
-- queued for the background rebuild of the search index, the mirrored code
-- cards and DLTree entries count as not folded yet, and every tag, voice actor,
-- and circle is queued for the recommendation names that external works match
-- by. Searches during the rebuild read the existing documents, which match as
-- before unless a search contains a character whose form changed.
INSERT INTO work_search_dirty (work_id)
SELECT id FROM work WHERE id NOT IN (SELECT work_id FROM work_search_dirty);

UPDATE code_card SET search_title = NULL WHERE search_title IS NOT NULL;

UPDATE dltree_entry SET search_title = NULL WHERE search_title IS NOT NULL;

INSERT INTO recommendation_name_dirty (kind, entity_id)
SELECT 'tag', id FROM tag WHERE namespace IN ('dlsite', 'metadata')
UNION ALL SELECT 'voice', id FROM person
UNION ALL SELECT 'circle', id FROM party WHERE true
ON CONFLICT (kind, entity_id) DO UPDATE SET retry_count = 0, retry_after = 0;
