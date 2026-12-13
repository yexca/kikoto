-- When an index run added a work folder whose code the source's index held
-- nowhere before, to an index that was complete before the run. NULL for the
-- work folders the index was built with, for another folder of a code the
-- index already held, and for every folder of a source that turns its
-- automatic card fill on, which clears it: that fill asks for the cards of the
-- codes added since, so a restart that drops the fill loses none of them.
ALTER TABLE openlist_index_work ADD COLUMN added_at TEXT;

CREATE INDEX openlist_index_work_added ON openlist_index_work(file_source_id, code) WHERE added_at IS NOT NULL;
