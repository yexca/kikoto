-- What a DLTree mirror keeps so its listed works can be browsed and
-- recommended without becoming works.
--
-- added_at is when a sync added the code to a mirror that was complete before
-- the sync. NULL for the codes of a first snapshot, of the snapshot after an
-- address change, and of a live lookup; a later change of the entry keeps it.
--
-- voice_actors_json, sale_date, work_type, and listed_revision are the Work
-- Index API's optional fields, NULL while the server does not provide them.
-- sale_date is only ever YYYY-MM-DD. listed_revision is the server's revision
-- that first listed the code.
--
-- search_title, search_circle, and search_voices are the folded title,
-- circle, and voice actors (every folded name joined by a newline), as a code
-- card keeps them. NULL search_title means the entry is not folded yet: the
-- server folds such entries in the background after it starts, and every
-- entry a sync stores afterwards is folded.
ALTER TABLE dltree_entry ADD COLUMN added_at TEXT;
ALTER TABLE dltree_entry ADD COLUMN voice_actors_json TEXT;
ALTER TABLE dltree_entry ADD COLUMN sale_date TEXT;
ALTER TABLE dltree_entry ADD COLUMN work_type TEXT;
ALTER TABLE dltree_entry ADD COLUMN listed_revision INTEGER;
ALTER TABLE dltree_entry ADD COLUMN search_title TEXT;
ALTER TABLE dltree_entry ADD COLUMN search_circle TEXT;
ALTER TABLE dltree_entry ADD COLUMN search_voices TEXT;

CREATE INDEX dltree_entry_added ON dltree_entry(added_at) WHERE added_at IS NOT NULL;
CREATE INDEX dltree_entry_circle ON dltree_entry(search_circle);
CREATE INDEX dltree_entry_listed_revision ON dltree_entry(file_source_id, listed_revision, code, added_at) WHERE listed_revision IS NOT NULL;
CREATE INDEX dltree_entry_unfolded ON dltree_entry(file_source_id, code) WHERE search_title IS NULL;

-- The optional fields the server declared at its last complete sync, as a
-- JSON array. A sync that finds the server declaring other fields reads a
-- snapshot, so every mirrored entry carries what the server now provides.
ALTER TABLE dltree_sync_state ADD COLUMN fields_json TEXT NOT NULL DEFAULT '[]';

-- When the account last looked at the works DLTree mirrors added.
ALTER TABLE user_preference ADD COLUMN dltree_new_seen_at TEXT;

-- dltree_listed is every code an enabled DLTree source lists, once, merged
-- from the mirror rows of the enabled sources that list it, so discovery
-- reads one row per code however many sources list it. Each text column is
-- the greatest of the rows' values. added_at is the earliest addition, or
-- NULL when any of the rows has none (a source lists the code since its
-- mirror was built). A write to the mirror merges the codes it changed again
-- in its transaction; the triggers below merge the codes of a DLTree source
-- turned on or off, or deleted.
CREATE TABLE dltree_listed (
  code TEXT PRIMARY KEY,
  title TEXT,
  circle TEXT,
  added_at TEXT,
  search_title TEXT,
  search_circle TEXT,
  search_voices TEXT,
  sale_date TEXT,
  work_type TEXT
) WITHOUT ROWID;

CREATE INDEX dltree_listed_added ON dltree_listed(added_at) WHERE added_at IS NOT NULL;
CREATE INDEX dltree_listed_circle ON dltree_listed(search_circle);
CREATE INDEX dltree_listed_type ON dltree_listed(work_type);

INSERT INTO dltree_listed (code, title, circle, added_at, search_title, search_circle, search_voices, sale_date, work_type)
SELECT entry.code, MAX(entry.title), MAX(entry.circle),
  CASE WHEN COUNT(entry.added_at) = COUNT(*) THEN MIN(entry.added_at) END,
  MAX(entry.search_title), MAX(entry.search_circle), MAX(entry.search_voices), MAX(entry.sale_date), MAX(entry.work_type)
FROM dltree_entry AS entry
INNER JOIN file_source AS source ON source.id = entry.file_source_id
WHERE source.enabled = 1 AND source.source_type = 'dltree'
GROUP BY entry.code;

CREATE TRIGGER dltree_listed_source_update AFTER UPDATE OF enabled, source_type ON file_source
WHEN (OLD.enabled IS NOT NEW.enabled OR OLD.source_type IS NOT NEW.source_type)
  AND 'dltree' IN (OLD.source_type, NEW.source_type)
BEGIN
  DELETE FROM dltree_listed WHERE code IN (SELECT code FROM dltree_entry WHERE file_source_id = NEW.id);
  INSERT INTO dltree_listed (code, title, circle, added_at, search_title, search_circle, search_voices, sale_date, work_type)
  SELECT entry.code, MAX(entry.title), MAX(entry.circle),
    CASE WHEN COUNT(entry.added_at) = COUNT(*) THEN MIN(entry.added_at) END,
    MAX(entry.search_title), MAX(entry.search_circle), MAX(entry.search_voices), MAX(entry.sale_date), MAX(entry.work_type)
  FROM dltree_entry AS entry
  INNER JOIN file_source AS source ON source.id = entry.file_source_id
  WHERE entry.code IN (SELECT code FROM dltree_entry WHERE file_source_id = NEW.id)
    AND source.enabled = 1 AND source.source_type = 'dltree'
  GROUP BY entry.code;
END;

-- A source is merged out before its delete cascades to its mirror rows.
CREATE TRIGGER dltree_listed_source_delete BEFORE DELETE ON file_source
WHEN OLD.source_type = 'dltree'
BEGIN
  DELETE FROM dltree_listed WHERE code IN (SELECT code FROM dltree_entry WHERE file_source_id = OLD.id);
  INSERT INTO dltree_listed (code, title, circle, added_at, search_title, search_circle, search_voices, sale_date, work_type)
  SELECT entry.code, MAX(entry.title), MAX(entry.circle),
    CASE WHEN COUNT(entry.added_at) = COUNT(*) THEN MIN(entry.added_at) END,
    MAX(entry.search_title), MAX(entry.search_circle), MAX(entry.search_voices), MAX(entry.sale_date), MAX(entry.work_type)
  FROM dltree_entry AS entry
  INNER JOIN file_source AS source ON source.id = entry.file_source_id
  WHERE entry.file_source_id <> OLD.id
    AND entry.code IN (SELECT code FROM dltree_entry WHERE file_source_id = OLD.id)
    AND source.enabled = 1 AND source.source_type = 'dltree'
  GROUP BY entry.code;
END;
