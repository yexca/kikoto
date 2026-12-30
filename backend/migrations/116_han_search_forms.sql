-- Search folds the traditional, simplified, and Japanese forms of a Han
-- character to one form, so stored search text is folded again: every work is
-- queued for the background rebuild of the search index, and the mirrored
-- code cards and DLTree entries count as not folded yet. Searches during the
-- rebuild read the existing documents, which match as before unless a search
-- contains a character whose form changed.
INSERT INTO work_search_dirty (work_id)
SELECT id FROM work WHERE id NOT IN (SELECT work_id FROM work_search_dirty);

UPDATE code_card SET search_title = NULL WHERE search_title IS NOT NULL;

UPDATE dltree_entry SET search_title = NULL WHERE search_title IS NOT NULL;
